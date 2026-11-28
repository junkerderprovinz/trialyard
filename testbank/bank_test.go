package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestValidName(t *testing.T) {
	for _, ok := range []string{"a", "bv-test", "kl2", "x123-y"} {
		if err := validName(ok); err != nil {
			t.Errorf("validName(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-a", "a-", "A", "a_b", "a.b", "testbank",
		"a234567890123456789012345678901234567890123456789012345678901234"} {
		if validName(bad) == nil {
			t.Errorf("validName(%q) accepted it", bad)
		}
	}
}

func TestPreviewLinksRoutedContainersAndCountsDownTheRest(t *testing.T) {
	b := newBank(config{Domain: "test.example", Scheme: "https", MaxAge: 48 * time.Hour, State: t.TempDir()})
	routed := ctr("demo", "whoami", 1, map[string]string{labelName: "demo", "traefik.enable": "true"})
	plain := ctr("helper", "redis", 1, nil)

	p := b.preview(routed, nil)
	if p.URL != "https://demo.test.example/" {
		t.Errorf("URL = %q", p.URL)
	}
	if p.Expires == nil || !p.Expires.Equal(routed.Created.Add(48*time.Hour)) {
		t.Errorf("Expires = %v, want 48h after creation", p.Expires)
	}
	if q := b.preview(plain, nil); q.URL != "" {
		t.Errorf("a container without the gate labels got the link %q", q.URL)
	}
	if q := b.preview(plain, map[string]bool{"helper": true}); !q.Kept || q.Pinned || q.Expires != nil {
		t.Errorf("kept by list = %+v", q)
	}
}

func TestKeepListRoundTrip(t *testing.T) {
	k := keepList{path: filepath.Join(t.TempDir(), "state", "keep")}
	for _, step := range []struct {
		name string
		on   bool
	}{{"b", true}, {"a", true}, {"b", false}, {"a", true}} {
		if err := k.set(step.name, step.on); err != nil {
			t.Fatal(err)
		}
	}
	got := k.load()
	if len(got) != 1 || !got["a"] {
		t.Errorf("keep list = %v, want only a", got)
	}
}

func TestParseRun(t *testing.T) {
	spec, err := parseRun([]string{"--keep", "demo", "traefik/whoami", "8080", "--", "-e", "A=1"})
	if err != nil {
		t.Fatal(err)
	}
	if !spec.Keep || spec.Name != "demo" || spec.Image != "traefik/whoami" || spec.Port != 8080 || len(spec.Extra) != 2 {
		t.Errorf("spec = %+v", spec)
	}
	for _, bad := range [][]string{{"demo"}, {"demo", "img", "http"}, {"demo", "img", "80", "extra"}} {
		if _, err := parseRun(bad); err == nil {
			t.Errorf("parseRun(%v) accepted it", bad)
		}
	}
}
