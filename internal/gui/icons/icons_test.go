package icons

import (
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/svgpath"
)

// The built-in set has an icon for each of A2UI's 59 names, and each
// one parses within svgpath's bounds and draws inside the set's box.
func TestEveryBuiltInIconParsesInsideItsBox(t *testing.T) {
	s, ok := Lookup(MaterialSymbols)
	if !ok {
		t.Fatal("no built-in set")
	}
	if len(materialData) != 59 {
		t.Errorf("%d icons, want A2UI's 59", len(materialData))
	}
	for name, d := range materialData {
		if len(d) > svgpath.MaxBytes {
			t.Errorf("%s: %d bytes", name, len(d))
		}
		p, ok := s.Icon(name)
		if !ok {
			t.Fatalf("%s: no icon", name)
		}
		for _, seg := range p {
			for _, pt := range seg.P[:points(seg.Op)] {
				if pt.X < s.Box.X || pt.X > s.Box.X+s.Box.W || pt.Y < s.Box.Y || pt.Y > s.Box.Y+s.Box.H {
					t.Errorf("%s: the point %v is outside the box %v", name, pt, s.Box)
				}
			}
		}
	}
	if _, ok := s.Icon("nonsense"); ok {
		t.Error("an icon that the set does not have")
	}
}

// points is the number of points that a segment of op uses.
func points(op svgpath.Op) int {
	switch op {
	case svgpath.MoveTo, svgpath.LineTo:
		return 1
	case svgpath.QuadTo:
		return 2
	case svgpath.CubeTo:
		return 3
	}
	return 0
}

// The registry has the one set of v1, by the name that icon.set takes.
func TestTheRegistryHasOneSet(t *testing.T) {
	if n := Names(); len(n) != 1 || n[0] != MaterialSymbols {
		t.Errorf("the sets are %v", n)
	}
	if _, ok := Lookup("sf-symbols"); ok {
		t.Error("a set that v1 does not have")
	}
}

// The built-in set draws exactly the names of A2UI's list, which the
// catalog takes (a2ui.IconNames), so each name that a surface can send
// has an icon, and the set has none that no surface can name.
func TestTheBuiltInSetHasEachNameOfTheCatalog(t *testing.T) {
	s, _ := Lookup(MaterialSymbols)
	for _, n := range a2ui.IconNames {
		if _, ok := s.Icon(n); !ok {
			t.Errorf("no icon for %s", n)
		}
	}
	if len(materialData) != len(a2ui.IconNames) {
		t.Errorf("%d icons for %d names", len(materialData), len(a2ui.IconNames))
	}
}
