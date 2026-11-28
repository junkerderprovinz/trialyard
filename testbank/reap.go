package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const sweepEvery = 15 * time.Minute

// sweep is what one pass of the reaper removes.
type sweep struct {
	Containers []containerInfo
	Images     []imageInfo
	Volumes    []volumeInfo
}

// plan picks everything older than maxAge that nothing kept still needs.
// An image counts from when the bank first saw it or last tagged it, not from
// its build date, so a pulled release from last year is not removed on arrival.
func plan(now time.Time, maxAge time.Duration, cs []containerInfo, imgs []imageInfo, seen map[string]time.Time, vols []volumeInfo, keep map[string]bool) sweep {
	var s sweep
	usedImages := map[string]bool{}
	usedVolumes := map[string]bool{}
	for _, c := range cs {
		kept := c.Config.Labels[labelKeep] == "true" || keep[c.name()]
		if !kept && now.Sub(c.Created) > maxAge {
			s.Containers = append(s.Containers, c)
			continue
		}
		usedImages[c.Image] = true
		for _, m := range c.Mounts {
			if m.Type == "volume" {
				usedVolumes[m.Name] = true
			}
		}
	}
	for _, img := range imgs {
		if usedImages[img.ID] || img.Config.Labels[labelKeep] == "true" {
			continue
		}
		since, ok := seen[img.ID]
		if !ok {
			continue
		}
		if img.Metadata.LastTagTime.After(since) {
			since = img.Metadata.LastTagTime
		}
		if now.Sub(since) > maxAge {
			s.Images = append(s.Images, img)
		}
	}
	for _, v := range vols {
		if usedVolumes[v.Name] || v.Labels[labelKeep] == "true" {
			continue
		}
		if now.Sub(v.CreatedAt) > maxAge {
			s.Volumes = append(s.Volumes, v)
		}
	}
	return s
}

// remember records when each image was first seen and forgets the ones gone.
func remember(seen map[string]time.Time, imgs []imageInfo, now time.Time) map[string]time.Time {
	next := make(map[string]time.Time, len(imgs))
	for _, img := range imgs {
		if t, ok := seen[img.ID]; ok {
			next[img.ID] = t
		} else {
			next[img.ID] = now
		}
	}
	return next
}

func (b *Bank) seenPath() string { return filepath.Join(b.cfg.State, "images.json") }

func (b *Bank) loadSeen() map[string]time.Time {
	seen := map[string]time.Time{}
	if data, err := os.ReadFile(b.seenPath()); err == nil {
		json.Unmarshal(data, &seen)
	}
	return seen
}

func age(d time.Duration) string {
	d = d.Round(time.Minute)
	h := int(d.Hours())
	return fmt.Sprintf("%dh%02dm", h, int(d.Minutes())-h*60)
}

var reclaimed = regexp.MustCompile(`(?m)^Total:\s*(\S+)`)

// Reap runs one pass of the reaper.
func (b *Bank) Reap() error {
	now := time.Now()
	cs, err := containers()
	if err != nil {
		return err
	}
	imgs, err := images()
	if err != nil {
		return err
	}
	vols, err := volumes()
	if err != nil {
		return err
	}
	seen := remember(b.loadSeen(), imgs, now)
	s := plan(now, b.cfg.MaxAge, cs, imgs, seen, vols, b.keep.load())

	for _, c := range s.Containers {
		if _, err := docker("rm", "-f", "-v", c.ID); err != nil {
			b.logf("reaper could not remove container %s: %v", c.name(), err)
			continue
		}
		b.logf("reaper removed container %s (%s, %s old)", c.name(), c.Config.Image, age(now.Sub(c.Created)))
	}
	for _, img := range s.Images {
		// Removing every tag removes the image; its ID alone would be refused
		// for an image with more than one tag.
		refs := img.RepoTags
		if len(refs) == 0 {
			refs = []string{img.ID}
		}
		if _, err := docker(append([]string{"rmi"}, refs...)...); err != nil {
			b.logf("reaper could not remove image %s: %v", strings.Join(refs, " "), err)
			continue
		}
		delete(seen, img.ID)
		b.logf("reaper removed image %s", strings.Join(refs, " "))
	}
	for _, v := range s.Volumes {
		if _, err := docker("volume", "rm", v.Name); err != nil {
			b.logf("reaper could not remove volume %s: %v", v.Name, err)
			continue
		}
		b.logf("reaper removed volume %s (%s old)", v.Name, age(now.Sub(v.CreatedAt)))
	}
	// Build cache is no image, so the image sweep above never sees it.
	out, err := docker("builder", "prune", "-f", "--filter", "until="+b.cfg.MaxAge.String())
	if err != nil {
		b.logf("reaper could not clear the build cache: %v", err)
	} else if m := reclaimed.FindSubmatch(out); m != nil && string(m[1]) != "0B" {
		b.logf("reaper cleared %s of build cache", m[1])
	}

	data, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	return writeFile(b.seenPath(), data)
}

// Reaper sweeps once the engine answers and then every sweepEvery.
func (b *Bank) Reaper() {
	for {
		if _, err := docker("info", "--format", "{{.ID}}"); err == nil {
			break
		}
		time.Sleep(2 * time.Second)
	}
	b.logf("reaper started: removes what is older than %s unless it is kept", span(b.cfg.MaxAge))
	for {
		if err := b.Reap(); err != nil {
			b.logf("reaper pass failed: %v", err)
		}
		time.Sleep(sweepEvery)
	}
}

// span writes a lifetime the way a person sets it, 48h rather than 48h0m0s.
func span(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = s[:len(s)-2]
	}
	if strings.HasSuffix(s, "h0m") {
		s = s[:len(s)-2]
	}
	return s
}
