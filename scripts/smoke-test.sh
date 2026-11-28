#!/usr/bin/env bash
# Smoke test for the test bank. On a Docker host, with the image to test:
#
#   bash scripts/smoke-test.sh trialyard:smoke [out-dir]
#
# It starts the image privileged on the default bridge and runs itself again
# inside, where it checks the inner engine, the gate, the page and the reaper.
# The container and everything the bank pulled go away with --rm. Screenshots
# of the page in light and dark land in out-dir.
set -euo pipefail

if [[ "${1:-}" != "--inside" ]]; then
    image="${1:?usage: smoke-test.sh <image> [out-dir]}"
    out="${2:-$(mktemp -d)}"
    mkdir -p "${out}"
    echo "screenshots go to ${out}"
    exec docker run --rm --privileged --name trialyard-smoke \
        --cpus 4 --memory 6g \
        -v /config \
        -v "$(realpath "$0"):/smoke-test.sh:ro" \
        -v "${out}:/out" \
        -e TESTBANK_DOMAIN=test.example \
        -e TESTBANK_SCHEME=http \
        "${image}" with-contenv bash /smoke-test.sh --inside
fi

pass() { echo "ok    $*"; }
fail() {
    echo "FAIL  $*"
    echo "--- testbank.log"
    tail -n 30 /config/testbank.log 2>/dev/null || true
    exit 1
}

for _ in $(seq 90); do docker info >/dev/null 2>&1 && break; sleep 1; done
docker info >/dev/null 2>&1 || fail "dockerd did not answer within 90 s"
driver=$(docker info --format '{{.Driver}}')
[[ "${driver}" == overlay* ]] || fail "the inner engine stores layers with ${driver}, not overlay"
pass "dockerd answers, storage driver ${driver}"
[[ "$(pgrep -xc dockerd)" == 1 ]] || fail "more than one dockerd runs, the base's own engine is on"

ip=$(hostname -I | awk '{print $1}')

url=$(testbank run whoami traefik/whoami) || fail "testbank run whoami"
[[ "${url}" == "http://whoami.test.example/" ]] || fail "run printed ${url}"
body=""
for _ in $(seq 30); do
    body=$(curl -fsS -H 'Host: whoami.test.example' -H 'X-Forwarded-Proto: https' "http://${ip}/" 2>/dev/null) && break
    sleep 1
done
grep -q '^Hostname: whoami' <<<"${body}" || fail "the gate did not reach whoami: ${body}"
pass "the gate on ${ip}:80 sends whoami.test.example to the preview"
grep -qi '^X-Forwarded-Proto: https' <<<"${body}" || fail "the gate dropped X-Forwarded-Proto: ${body}"
pass "X-Forwarded-Proto from the proxy reaches the preview"
code=$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: nobody.test.example' "http://${ip}/")
[[ "${code}" == 404 ]] || fail "an unknown name got ${code}"
pass "an unknown name gets 404"

curl -fsS "http://127.0.0.1:${TESTBANK_UI_PORT}/" | grep -q '<div id="app">' || fail "the page is not served on ${TESTBANK_UI_PORT}"
curl -fsS -H 'Host: testbank.test.example' "http://${ip}/api/bank" \
    | jq -e '.previews[] | select(.name == "whoami" and .url == "http://whoami.test.example/")' >/dev/null \
    || fail "testbank.test.example does not list whoami"
pass "the page answers on port ${TESTBANK_UI_PORT} and as testbank.test.example"

curl -fsS -X POST "http://127.0.0.1:${TESTBANK_UI_PORT}/api/previews/whoami/keep" || fail "keep through the page"
testbank ls --json | jq -e '.[] | select(.name == "whoami") | .kept' >/dev/null || fail "whoami is not kept"
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Sec-Fetch-Site: cross-site' -H 'Origin: http://elsewhere.example' \
    "http://127.0.0.1:${TESTBANK_UI_PORT}/api/previews/whoami/unkeep")
[[ "${code}" == 403 ]] || fail "a cross-site request got ${code}"
pass "keep works through the page, a cross-site request is refused"

docker pull -q busybox:1.37 >/dev/null
docker volume create old-vol >/dev/null
testbank run old traefik/whoami >/dev/null
testbank run --keep pinned traefik/whoami >/dev/null
testbank run listed traefik/whoami >/dev/null
testbank keep listed
TESTBANK_MAX_AGE=5s testbank reap
sleep 7
testbank run fresh traefik/whoami >/dev/null
TESTBANK_MAX_AGE=5s testbank reap

exists() { docker container inspect "$1" >/dev/null 2>&1; }
exists old && fail "the reaper left old, older than 5 s and not kept"
for name in whoami pinned listed fresh; do
    exists "${name}" || fail "the reaper removed ${name}"
done
docker image inspect busybox:1.37 >/dev/null 2>&1 && fail "the reaper left the unused busybox image"
docker image inspect traefik/whoami >/dev/null 2>&1 || fail "the reaper removed an image in use"
docker volume inspect old-vol >/dev/null 2>&1 && fail "the reaper left old-vol"
grep -q 'reaper removed container old ' /config/testbank.log || fail "the removal of old is not in testbank.log"
pass "the reaper removed old, busybox and old-vol, and spared the kept, the labelled and the fresh"

testbank unkeep pinned 2>/dev/null && fail "unkeep let go of a preview kept by its label"
testbank rm fresh
exists fresh && fail "rm left fresh"
pass "unkeep refuses a labelled preview, rm removes one"

code=$(curl -ks -o /dev/null -w '%{http_code}' "https://127.0.0.1:3001/")
[[ "${code}" != 000 ]] || fail "the desktop on 3001 does not answer"
pass "the desktop still answers on 3001 (${code})"

echo
testbank ls
echo
echo "--- testbank.log"
cat /config/testbank.log

for scheme in light dark; do
    # Chrome's preferredColorScheme is 0 for dark and 1 for light.
    pref=1; [[ "${scheme}" == dark ]] && pref=0
    google-chrome --headless=new --no-sandbox --disable-gpu --hide-scrollbars \
        --window-size=1280,1000 --virtual-time-budget=6000 \
        --blink-settings=preferredColorScheme=${pref} \
        --screenshot="/out/testbank-${scheme}.png" "http://127.0.0.1:${TESTBANK_UI_PORT}/" >/dev/null 2>&1 \
        || echo "note  no ${scheme} screenshot"
done
chmod a+r /out/*.png 2>/dev/null || true
echo
echo "smoke test passed"
