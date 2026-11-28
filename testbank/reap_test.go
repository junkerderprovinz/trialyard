package main

import (
	"slices"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func ctr(name, image string, ageHours float64, labels map[string]string, volumes ...string) containerInfo {
	var c containerInfo
	c.ID = "id-" + name
	c.Name = "/" + name
	c.Image = image
	c.Created = now.Add(-time.Duration(ageHours * float64(time.Hour)))
	c.Config.Image = image
	c.Config.Labels = labels
	for _, v := range volumes {
		c.Mounts = append(c.Mounts, struct {
			Type string `json:"Type"`
			Name string `json:"Name"`
		}{"volume", v})
	}
	return c
}

func img(id string, labels map[string]string, tags ...string) imageInfo {
	var i imageInfo
	i.ID = id
	i.RepoTags = tags
	i.Config.Labels = labels
	return i
}

func names[T any](list []T, name func(T) string) []string {
	out := []string{}
	for _, v := range list {
		out = append(out, name(v))
	}
	slices.Sort(out)
	return out
}

func TestPlanRemovesOnlyWhatIsOldAndNotKept(t *testing.T) {
	keepLabel := map[string]string{labelKeep: "true"}
	cs := []containerInfo{
		ctr("fresh", "img-a", 47, nil),
		ctr("stale", "img-b", 49, nil, "data-stale"),
		ctr("labelled", "img-c", 200, keepLabel, "data-labelled"),
		ctr("listed", "img-d", 200, nil),
	}
	imgs := []imageInfo{
		img("img-a", nil, "a:1"),
		img("img-b", nil, "b:1"),
		img("img-c", nil, "c:1"),
		img("img-d", nil, "d:1"),
		img("img-old", nil, "old:1"),
		img("img-new", nil, "new:1"),
		img("img-pinned", keepLabel, "pinned:1"),
	}
	seen := map[string]time.Time{}
	for _, i := range imgs {
		seen[i.ID] = now.Add(-72 * time.Hour)
	}
	seen["img-new"] = now.Add(-time.Hour)
	vols := []volumeInfo{
		{Name: "data-stale", CreatedAt: now.Add(-49 * time.Hour)},
		{Name: "data-labelled", CreatedAt: now.Add(-200 * time.Hour)},
		{Name: "orphan-old", CreatedAt: now.Add(-49 * time.Hour)},
		{Name: "orphan-new", CreatedAt: now.Add(-time.Hour)},
		{Name: "orphan-pinned", CreatedAt: now.Add(-200 * time.Hour), Labels: keepLabel},
	}

	s := plan(now, 48*time.Hour, cs, imgs, seen, vols, map[string]bool{"listed": true})

	if got, want := names(s.Containers, containerInfo.name), []string{"stale"}; !slices.Equal(got, want) {
		t.Errorf("containers = %v, want %v", got, want)
	}
	// img-b belonged to the stale container and goes with it.
	if got, want := names(s.Images, func(i imageInfo) string { return i.ID }), []string{"img-b", "img-old"}; !slices.Equal(got, want) {
		t.Errorf("images = %v, want %v", got, want)
	}
	if got, want := names(s.Volumes, func(v volumeInfo) string { return v.Name }), []string{"data-stale", "orphan-old"}; !slices.Equal(got, want) {
		t.Errorf("volumes = %v, want %v", got, want)
	}
}

func TestPlanCountsAnImageFromItsLastTag(t *testing.T) {
	retagged := img("img-r", nil, "r:latest")
	retagged.Metadata.LastTagTime = now.Add(-time.Hour)
	seen := map[string]time.Time{"img-r": now.Add(-100 * time.Hour)}

	s := plan(now, 48*time.Hour, nil, []imageInfo{retagged}, seen, nil, nil)
	if len(s.Images) != 0 {
		t.Errorf("an image tagged an hour ago was planned for removal")
	}
}

func TestPlanSparesAnImageItHasNotSeenBefore(t *testing.T) {
	built := img("img-x", nil, "x:1")
	built.Created = now.Add(-365 * 24 * time.Hour)

	s := plan(now, 48*time.Hour, nil, []imageInfo{built}, map[string]time.Time{}, nil, nil)
	if len(s.Images) != 0 {
		t.Errorf("an image built a year ago but pulled just now was planned for removal")
	}
}

func TestRememberKeepsFirstSightingAndForgetsGoneImages(t *testing.T) {
	first := now.Add(-10 * time.Hour)
	seen := map[string]time.Time{"kept": first, "gone": first}

	next := remember(seen, []imageInfo{img("kept", nil), img("new", nil)}, now)

	if !next["kept"].Equal(first) {
		t.Errorf("kept = %v, want %v", next["kept"], first)
	}
	if !next["new"].Equal(now) {
		t.Errorf("new = %v, want %v", next["new"], now)
	}
	if _, ok := next["gone"]; ok {
		t.Errorf("an image that no longer exists is still remembered")
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                               "0h00m",
		49*time.Hour + 5*time.Minute:    "49h05m",
		90*time.Second + 29*time.Second: "0h02m",
	} {
		if got := age(d); got != want {
			t.Errorf("age(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{
		48 * time.Hour:            "48h",
		90 * time.Minute:          "1h30m",
		30 * time.Minute:          "30m",
		5 * time.Second:           "5s",
		time.Hour + 2*time.Second: "1h0m2s",
	} {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, want %q", d, got, want)
		}
	}
}
