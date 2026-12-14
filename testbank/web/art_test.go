package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// GlimStone 5.1.2 ships no rules for the picture roles, so an SVG role
// without a rule in the page's own CSS paints black.
func TestEveryPictureRoleHasAColour(t *testing.T) {
	css := read(t, "src/glimstone-art.css")
	if !strings.Contains(read(t, "src/main.tsx"), "import './glimstone-art.css'") {
		t.Fatal("main.tsx does not load glimstone-art.css")
	}
	svgs, err := filepath.Glob("src/art/*.svg")
	if err != nil || len(svgs) == 0 {
		t.Fatalf("no pictures found: %v", err)
	}
	role := regexp.MustCompile(`glim-art-fill-[a-z-]+`)
	for _, svg := range svgs {
		for _, r := range role.FindAllString(read(t, svg), -1) {
			if !regexp.MustCompile(`\.` + r + `\s*[{,]`).MatchString(css) {
				t.Errorf("%s uses %s, which has no rule", filepath.Base(svg), r)
			}
		}
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
