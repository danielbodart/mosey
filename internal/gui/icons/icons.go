package icons

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/danielbodart/mosey/internal/ui/svgpath"
)

// Box is a view box: the part of a path's coordinates that an icon's
// square shows, from (X, Y), W wide and H high [SVG 1.1 §7.7].
type Box struct{ X, Y, W, H float64 }

// SVGPathBox is the box of an Icon's svgPath: 24 by 24 from the origin,
// as A2UI's renderers draw it [A2UI web_core Icon.ts, viewBox "0 0 24
// 24"; a2ui_flutter icon.dart, "a 24 by 24 view box"].
var SVGPathBox = Box{0, 0, 24, 24}

// Set is one icon set: an icon for each name, in the set's own box.
type Set struct {
	// Name is the set's name in the theme's icon.set.
	Name string
	// Box is the view box of every icon of the set.
	Box Box
	// paths parses the set's data once, the first time a name is
	// looked up.
	paths func() map[string]svgpath.Path
}

// MaterialSymbols is the name of the built-in set (B11).
const MaterialSymbols = "material-symbols"

// sets is the registry, by name. A native look adds its set here, and
// the theme's list of icon.set's names with it.
var sets = map[string]*Set{
	MaterialSymbols: {
		Name: MaterialSymbols,
		// Google's 24 px files draw in a box of 960 units with y going
		// up from -960 to 0, a font's em square turned into SVG.
		Box:   Box{0, -960, 960, 960},
		paths: sync.OnceValue(func() map[string]svgpath.Path { return parseAll(materialData) }),
	},
}

// Lookup is the set of that name.
func Lookup(name string) (*Set, bool) {
	s, ok := sets[name]
	return s, ok
}

// Names are the names of the registry's sets, sorted.
func Names() []string { return slices.Sorted(maps.Keys(sets)) }

// Icon is the icon of that name in s, or false when s has none.
func (s *Set) Icon(name string) (svgpath.Path, bool) {
	p, ok := s.paths()[name]
	return p, ok
}

// parseAll parses a set's built-in data. It is our own data, which a
// test parses in full, so a path that fails is a bug of this package.
func parseAll(data map[string]string) map[string]svgpath.Path {
	out := make(map[string]svgpath.Path, len(data))
	for name, d := range data {
		p, err := svgpath.Parse(d)
		if err != nil {
			panic(fmt.Sprintf("icons: the built-in icon %s: %v", name, err))
		}
		out[name] = p
	}
	return out
}
