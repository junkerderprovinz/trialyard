# syntax=docker/dockerfile:1.29@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
#
# TrialYard: a permanent GPU-accelerated desktop on Selkies for the testing a
# cloud sandbox cannot do, such as cross-browser checks and GPU work.
#
# It follows the krusader and jdownloader images: LinuxServer's Selkies base,
# s6-overlay init, the HTTPS WebUI on 3001 and no login by default. The GPU
# wiring (Runtime=nvidia, NVIDIA_VISIBLE_DEVICES=all,
# NVIDIA_DRIVER_CAPABILITIES=compute,video,utility) comes from the working
# handbrake container and is supplied at `docker run` or by the Unraid
# template, which keeps the image vendor-neutral.
#
# The flavor is pinned to ubunturesolute, the one krusader, jdownloader and
# handbrake ship, and to a digest, because a builder that already holds an older
# ubunturesolute would otherwise keep using it.
ARG BASE_TAG=ubunturesolute@sha256:bf73ae8efcf5c6810523875b7cd81903951beb474ee8b6c19bf48b0b95a17353
# The test bank's page and CLI are built apart and only the binary reaches the
# image, so neither Node's build tree nor Go's module cache ends up in it.
FROM --platform=$BUILDPLATFORM node:24.24.0-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS testbank-web
WORKDIR /src/web
COPY testbank/web/package.json testbank/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY testbank/web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS testbank
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY testbank/ ./
COPY --from=testbank-web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/testbank .

FROM ghcr.io/linuxserver/baseimage-selkies:${BASE_TAG}

LABEL maintainer="junkerderprovinz"
LABEL org.opencontainers.image.title="trialyard"
LABEL org.opencontainers.image.description="TrialYard: internal permanent GPU-accelerated test/dev sandbox on Selkies (Firefox + Chrome, git/build-essential, Python/Node/Go). Not a public image."
LABEL org.opencontainers.image.vendor="junkerderprovinz"

# TITLE feeds the PWA manifest and SELKIES_UI_TITLE the web client's tab and
# sidebar; this base needs both.
#
# The Selkies server enables basic auth by default and will not start without a
# password. With SELKIES_ENABLE_BASIC_AUTH=false there is no login until
# PASSWORD is set, and Selkies then asks for it.
#
# The desktop is the right-click menu over the wallpaper, so the switch to the
# Selkies desktop shell leaves the window manager's menus. SELKIES_APP_LOGS
# keeps the autostart's output in the container log, where the base would
# discard it.
ENV TITLE="TrialYard" \
    SELKIES_UI_TITLE="TrialYard" \
    SELKIES_ENABLE_BASIC_AUTH="false" \
    SELKIES_SESSION_SWITCH="false" \
    SELKIES_APP_LOGS="true"

RUN set -eux; \
    apt-get update; \
    # The upgrade takes the security fixes published since the base image was built.
    DEBIAN_FRONTEND=noninteractive apt-get upgrade -y; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        git curl wget ca-certificates gnupg jq unzip xz-utils \
        build-essential pkg-config \
        python3 python3-pip python3-venv python3-dev \
        # Without fonts, browsers and xterm render text as empty boxes.
        fontconfig \
        fonts-noto fonts-noto-color-emoji \
        fonts-dejavu fonts-dejavu-core fonts-dejavu-extra \
        fonts-liberation fonts-liberation2 \
        fonts-hack \
        # Sets the wallpaper with the right-click hint, see rootfs/defaults/autostart.
        feh \
        locales; \
    fc-cache -f -v >/dev/null 2>&1 || true; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*

# Firefox comes from Mozilla's apt repo: Ubuntu's own package is a Snap stub,
# and Snaps do not run inside containers.
RUN set -eux; \
    install -d -m 0755 /etc/apt/keyrings; \
    wget -qO /etc/apt/keyrings/packages.mozilla.org.asc \
        https://packages.mozilla.org/apt/repo-signing-key.gpg; \
    echo "deb [signed-by=/etc/apt/keyrings/packages.mozilla.org.asc] https://packages.mozilla.org/apt mozilla main" \
        > /etc/apt/sources.list.d/mozilla.list; \
    printf 'Package: *\nPin: origin packages.mozilla.org\nPin-Priority: 1000\n' \
        > /etc/apt/preferences.d/mozilla; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        firefox xdg-utils; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*
ENV MOZ_CRASHREPORTER_DISABLE=1

RUN set -eux; \
    install -d -m 0755 /etc/apt/keyrings; \
    wget -qO- https://dl.google.com/linux/linux_signing_key.pub \
        | gpg --dearmor -o /etc/apt/keyrings/google-chrome.gpg; \
    echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/google-chrome.gpg] https://dl.google.com/linux/chrome/deb/ stable main" \
        > /etc/apt/sources.list.d/google-chrome.list; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        google-chrome-stable; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*

# Node.js and Go are pinned to the versions the projects tested here run in CI.
RUN set -eux; \
    curl -fsSL https://deb.nodesource.com/setup_24.x | bash -; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends nodejs; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*
# Global npm installs go to the persistent /config volume so they survive a
# container recreate.
ENV NPM_CONFIG_PREFIX=/config/npm-global
ENV PATH="${NPM_CONFIG_PREFIX}/bin:${PATH}"

# The tarball is checked against the checksum go.dev's dl API publishes, so a
# GO_VERSION bump needs no hash edit.
# renovate: datasource=golang-version depName=go
ARG GO_VERSION=1.27.5
RUN set -eux; \
    arch="$(dpkg --print-architecture)"; \
    case "${arch}" in \
        amd64) goarch=amd64 ;; \
        arm64) goarch=arm64 ;; \
        *) echo "unsupported arch for Go: ${arch}"; exit 1 ;; \
    esac; \
    tarball="go${GO_VERSION}.linux-${goarch}.tar.gz"; \
    curl -fsSL -o "/tmp/${tarball}" "https://go.dev/dl/${tarball}"; \
    expected_sha="$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all' \
        | python3 -c "import json,sys; data=json.load(sys.stdin); \
            files=[f for r in data for f in r.get('files',[]) if f.get('filename')=='${tarball}']; \
            print(files[0]['sha256'] if files else '')")"; \
    if [ -z "${expected_sha}" ]; then echo "could not resolve go.dev checksum for ${tarball}"; exit 1; fi; \
    echo "${expected_sha}  /tmp/${tarball}" | sha256sum -c -; \
    tar -C /usr/local -xzf "/tmp/${tarball}"; \
    rm -f "/tmp/${tarball}"
ENV PATH="/usr/local/go/bin:${PATH}"
ENV GOPATH=/config/go
ENV PATH="${GOPATH}/bin:${PATH}"

# Only the shared libraries Playwright's browsers need, not the browsers
# themselves: Firefox and Chrome are installed above, and a project can still
# download its own. install-deps runs through npx, hence after Node.
RUN set -eux; \
    npx --yes playwright@latest install-deps; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*

# The test bank: a Docker engine of its own for the previews sessions start,
# Traefik as the gate in front of them, and the testbank CLI with the reaper
# and the page. It only starts with --privileged. The engine comes from
# Docker's apt repo, since the base downloads one only at start and only for
# its own Docker-in-Docker mode.
RUN set -eux; \
    install -d -m 0755 /etc/apt/keyrings; \
    curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc; \
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "${VERSION_CODENAME}") stable" \
        > /etc/apt/sources.list.d/docker.list; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*; \
    dockerd --version; \
    docker buildx version; \
    docker compose version

# renovate: datasource=github-releases depName=traefik/traefik
ARG TRAEFIK_VERSION=3.8.3
# GitHub's release downloads sometimes answer 618, which curl retries only
# with --retry-all-errors.
RUN set -eux; \
    arch="$(dpkg --print-architecture)"; \
    tarball="traefik_v${TRAEFIK_VERSION}_linux_${arch}.tar.gz"; \
    url="https://github.com/traefik/traefik/releases/download/v${TRAEFIK_VERSION}"; \
    curl -fsSL --retry 3 --retry-all-errors --retry-delay 10 -o "/tmp/${tarball}" "${url}/${tarball}"; \
    curl -fsSL --retry 3 --retry-all-errors --retry-delay 10 "${url}/traefik_v${TRAEFIK_VERSION}_checksums.txt" | grep " ${tarball}\$" > /tmp/traefik.sha256; \
    (cd /tmp && sha256sum -c traefik.sha256); \
    tar -C /usr/local/bin -xzf "/tmp/${tarball}" traefik; \
    rm -f "/tmp/${tarball}" /tmp/traefik.sha256; \
    traefik version

COPY --from=testbank /out/testbank /usr/local/bin/testbank

# Previews answer at <name>.${TESTBANK_DOMAIN}. A local run reaches
# *.localhost without any DNS, the Unraid template sets the real domain.
# START_DOCKER=false keeps the base's Docker-in-Docker service off: it would
# fetch an engine of its own, keep its data outside /config and fight the
# bank's engine for the socket. s6 gets the time dockerd needs to stop the
# previews before it is killed.
ENV START_DOCKER="false" \
    TESTBANK_DOMAIN="test.localhost" \
    TESTBANK_MAX_AGE="48h" \
    TESTBANK_UI_PORT="8080" \
    S6_SERVICES_GRACETIME="8000"

COPY rootfs/ /

# Empties the base image's "linuxserver.io" logo and drops its donate lines so
# the log shows only this container's banner.
RUN set -eux; \
    : > /etc/s6-overlay/s6-rc.d/init-adduser/branding 2>/dev/null || true; \
    run=/etc/s6-overlay/s6-rc.d/init-adduser/run; \
    if [ -f "$run" ]; then \
        sed -i -e '/To support LSIO projects visit:/d' -e '\#linuxserver\.io/donate#d' "$run"; \
    fi

RUN chmod +x \
    /usr/local/bin/print-banner.sh \
    /usr/local/bin/chrome-launch \
    /etc/s6-overlay/s6-rc.d/init-trialyard/run \
    /etc/s6-overlay/s6-rc.d/svc-trialyard-ready/run     /etc/s6-overlay/s6-rc.d/init-testbank/run     /etc/s6-overlay/s6-rc.d/svc-dockerd/run     /etc/s6-overlay/s6-rc.d/svc-testbank-gate/run     /etc/s6-overlay/s6-rc.d/svc-testbank-reaper/run     /etc/s6-overlay/s6-rc.d/svc-testbank-ui/run \
    /defaults/autostart

# init-selkies-config hands /usr/share/selkies/www/icon.png to Selkies as the
# web client's icon on every start and builds the PWA manifest around ${TITLE}.
# The build fails if the base moves that path.
COPY assets/icon.png /usr/local/share/trialyard-icon.png
RUN set -eux; \
    dst=/usr/share/selkies/www/icon.png; \
    [ -f "$dst" ] || { echo "ERROR: $dst missing, the selkies base layout changed; update the branding override"; exit 1; }; \
    cp /usr/local/share/trialyard-icon.png "$dst"; \
    echo "trialyard: branded selkies icon at $dst"

# The wallpaper carries a small "right-click the desktop" hint. Without it a
# fresh session, with no taskbar and no app started, looks broken.
COPY assets/wallpaper.png /usr/local/share/trialyard-wallpaper.png

ENV KEYBOARD_LAYOUT=us \
    GTK_THEME=Adwaita:dark \
    LANG=en_US.UTF-8 \
    LANGUAGE=en_US:en \
    LC_ALL=en_US.UTF-8

# The base image serves 3000 (HTTP) and 3001 (HTTPS). Any HTTP status counts
# as healthy, a 401 from basic auth included.
HEALTHCHECK --interval=30s --timeout=10s --start-period=120s --retries=3 \
    CMD ["/bin/sh", "-c", "c=$(curl -ks -o /dev/null -w '%{http_code}' --max-time 5 https://127.0.0.1:${CUSTOM_HTTPS_PORT:-3001}/); [ \"$c\" != \"000\" ] || exit 1"]
