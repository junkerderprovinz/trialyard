package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	labelName = "trialyard.name"
	labelKeep = "trialyard.keep"
	network   = "testbank"
	// uiName is the host the bank's own page answers to, so no preview may take it.
	uiName = "testbank"
)

var errNotFound = errors.New("no such preview")

type config struct {
	Domain string
	Scheme string
	MaxAge time.Duration
	State  string
	Log    string
	UIPort string
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadConfig() (config, error) {
	c := config{
		Domain: strings.Trim(env("TESTBANK_DOMAIN", "test.localhost"), "."),
		Scheme: env("TESTBANK_SCHEME", "https"),
		State:  env("TESTBANK_STATE", "/config/testbank"),
		Log:    env("TESTBANK_LOG", "/config/testbank.log"),
		UIPort: env("TESTBANK_UI_PORT", "8080"),
	}
	age, err := time.ParseDuration(env("TESTBANK_MAX_AGE", "48h"))
	if err != nil || age <= 0 {
		return c, fmt.Errorf("TESTBANK_MAX_AGE %q is not a duration such as 48h", os.Getenv("TESTBANK_MAX_AGE"))
	}
	c.MaxAge = age
	return c, nil
}

// Preview is one inner container as the CLI and the web page show it.
type Preview struct {
	Name    string     `json:"name"`
	Image   string     `json:"image"`
	State   string     `json:"state"`
	Created time.Time  `json:"created"`
	Expires *time.Time `json:"expires,omitempty"`
	Kept    bool       `json:"kept"`
	// Pinned means kept by the trialyard.keep label, which only a new run can drop.
	Pinned bool   `json:"pinned"`
	URL    string `json:"url,omitempty"`
}

type Bank struct {
	cfg  config
	keep keepList
}

func newBank(cfg config) *Bank {
	return &Bank{cfg: cfg, keep: keepList{path: filepath.Join(cfg.State, "keep")}}
}

var nameRule = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validName(name string) error {
	if !nameRule.MatchString(name) {
		return fmt.Errorf("%q is not a usable name: lower-case letters, digits and inner hyphens, at most 63", name)
	}
	if name == uiName {
		return fmt.Errorf("%q is the address of the bank's own page", name)
	}
	return nil
}

func (b *Bank) preview(c containerInfo, keep map[string]bool) Preview {
	name := c.name()
	p := Preview{
		Name:    name,
		Image:   c.Config.Image,
		State:   c.State.Status,
		Created: c.Created,
		Pinned:  c.Config.Labels[labelKeep] == "true",
	}
	p.Kept = p.Pinned || keep[name]
	if !p.Kept {
		exp := c.Created.Add(b.cfg.MaxAge)
		p.Expires = &exp
	}
	if host := c.Config.Labels[labelName]; host != "" && c.Config.Labels["traefik.enable"] == "true" {
		p.URL = fmt.Sprintf("%s://%s.%s/", b.cfg.Scheme, host, b.cfg.Domain)
	}
	return p
}

func (b *Bank) List() ([]Preview, error) {
	cs, err := containers()
	if err != nil {
		return nil, err
	}
	keep := b.keep.load()
	list := make([]Preview, 0, len(cs))
	for _, c := range cs {
		list = append(list, b.preview(c, keep))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	return list, nil
}

func (b *Bank) find(name string) (containerInfo, error) {
	found, err := inspect[containerInfo]("container", []string{name})
	if err != nil || len(found) == 0 {
		return containerInfo{}, errNotFound
	}
	return found[0], nil
}

type runSpec struct {
	Name  string
	Image string
	Port  int
	Keep  bool
	Extra []string
}

// Run starts a preview behind the gate and replaces one of the same name, so
// a session can deploy a new build under the address it already handed out.
func (b *Bank) Run(r runSpec) (Preview, error) {
	if err := validName(r.Name); err != nil {
		return Preview{}, err
	}
	if _, err := docker("network", "inspect", network); err != nil {
		if _, err := docker("network", "create", network); err != nil {
			return Preview{}, fmt.Errorf("create network %s: %w", network, err)
		}
	}
	img, err := inspect[imageInfo]("image", []string{r.Image})
	if err != nil || len(img) == 0 {
		if err := dockerLoud("pull", r.Image); err != nil {
			return Preview{}, fmt.Errorf("pull %s: %w", r.Image, err)
		}
		if img, err = inspect[imageInfo]("image", []string{r.Image}); err != nil || len(img) == 0 {
			return Preview{}, fmt.Errorf("image %s is still missing after the pull", r.Image)
		}
	}
	if r.Port == 0 {
		r.Port = exposedPort(img[0])
	}
	if _, err := b.find(r.Name); err == nil {
		if _, err := docker("rm", "-f", "-v", r.Name); err != nil {
			return Preview{}, fmt.Errorf("replace %s: %w", r.Name, err)
		}
	}

	args := []string{"run", "-d",
		"--name", r.Name,
		"--hostname", r.Name,
		"--network", network,
		"--restart", "unless-stopped",
		"--label", labelName + "=" + r.Name,
		"--label", "traefik.enable=true",
		"--label", fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port=%d", r.Name, r.Port),
	}
	if r.Keep {
		args = append(args, "--label", labelKeep+"=true")
	}
	args = append(args, r.Extra...)
	args = append(args, r.Image)
	if _, err := docker(args...); err != nil {
		return Preview{}, err
	}
	if r.Keep {
		b.logf("run %s: %s on port %d, kept", r.Name, r.Image, r.Port)
	} else {
		b.logf("run %s: %s on port %d", r.Name, r.Image, r.Port)
	}

	c, err := b.find(r.Name)
	if err != nil {
		return Preview{}, err
	}
	return b.preview(c, b.keep.load()), nil
}

// exposedPort takes the lowest TCP port the image declares, which is the web
// port for nearly every image that declares more than one.
func exposedPort(img imageInfo) int {
	best := 0
	for spec := range img.Config.ExposedPorts {
		num, proto, _ := strings.Cut(spec, "/")
		if proto != "" && proto != "tcp" {
			continue
		}
		if n, err := strconv.Atoi(num); err == nil && (best == 0 || n < best) {
			best = n
		}
	}
	if best == 0 {
		return 80
	}
	return best
}

func (b *Bank) Remove(name, by string) error {
	if _, err := b.find(name); err != nil {
		return err
	}
	if _, err := docker("rm", "-f", "-v", name); err != nil {
		return err
	}
	if err := b.keep.set(name, false); err != nil {
		return err
	}
	b.logf("remove %s (%s)", name, by)
	return nil
}

func (b *Bank) Restart(name, by string) error {
	if _, err := b.find(name); err != nil {
		return err
	}
	if _, err := docker("restart", name); err != nil {
		return err
	}
	b.logf("restart %s (%s)", name, by)
	return nil
}

func (b *Bank) Keep(name string, on bool, by string) error {
	c, err := b.find(name)
	if err != nil {
		return err
	}
	if !on && c.Config.Labels[labelKeep] == "true" {
		return fmt.Errorf("%s carries the %s label, run it again without --keep to let it go", name, labelKeep)
	}
	if err := b.keep.set(c.name(), on); err != nil {
		return err
	}
	if on {
		b.logf("keep %s (%s)", name, by)
	} else {
		b.logf("unkeep %s (%s)", name, by)
	}
	return nil
}

// keepList holds the names kept by hand. Labels cannot change on a container
// that exists, so a file is the only way to keep one after its start.
type keepList struct{ path string }

func (k keepList) load() map[string]bool {
	set := map[string]bool{}
	data, err := os.ReadFile(k.path)
	if err != nil {
		return set
	}
	for _, line := range strings.Fields(string(data)) {
		set[line] = true
	}
	return set
}

func (k keepList) set(name string, on bool) error {
	set := k.load()
	if set[name] == on {
		return nil
	}
	if on {
		set[name] = true
	} else {
		delete(set, name)
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return writeFile(k.path, []byte(strings.Join(names, "\n")+"\n"))
}

// writeFile replaces a file in one step, since the CLI, the reaper and the
// web page all write the same state.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
