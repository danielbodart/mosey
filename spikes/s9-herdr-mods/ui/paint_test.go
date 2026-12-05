package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func defaults(t *testing.T) string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, "Projects/herdrdev/herdr-app/defaults")
	if _, err := os.Stat(d); err != nil {
		t.Skip("herdr-app's defaults are not here")
	}
	return d
}

// Every program icon and every icon the tabs and agents mods name draws
// something: an SVG oksvg cannot read is an empty box on screen.
func TestEveryShippedIconRasterises(t *testing.T) {
	d := defaults(t)
	p := NewPainter(d, 2)
	files, _ := filepath.Glob(filepath.Join(d, "icons/*.svg"))
	more, _ := filepath.Glob(filepath.Join(d, "mods/*/*.svg"))
	var bad []string
	for _, f := range append(files, more...) {
		rel, _ := filepath.Rel(d, f)
		if _, ok := p.load(rel, "", 28, 28); !ok {
			bad = append(bad, rel)
			continue
		}
		if n := p.inked[rel+"|28"]; n == 0 {
			bad = append(bad, rel+" (blank)")
		}
	}
	if len(bad) > 0 {
		t.Errorf("%d of %d icons do not rasterise: %v", len(bad), len(files)+len(more), bad)
	}
}
