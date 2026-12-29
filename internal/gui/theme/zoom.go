package theme

// FontSize is the text size in sp at zoom 0: JetBrains Mono at 14 (G6,
// no font choice in v1).
const FontSize = 14

// scales are the steps of font zoom (terminal.md §8.1), as fractions of FontSize
// [D]: 10% steps near the normal size, larger ones further away, from
// half size to three times, as browsers and GNOME Console step.
var scales = [...]float32{0.5, 0.6, 0.7, 0.8, 0.9, 1, 1.1, 1.2, 1.35, 1.5, 1.7, 2, 2.4, 3}

// one is the index of scale 1 in scales.
const one = 5

// Zoom is a font zoom level: 0 is the normal size, and each step in or
// out is one more or one fewer. The zero value is the normal size.
type Zoom int

// In is one step larger, or z at the largest step.
func (z Zoom) In() Zoom { return min(z+1, Zoom(len(scales)-1-one)) }

// Out is one step smaller, or z at the smallest step.
func (z Zoom) Out() Zoom { return max(z-1, Zoom(-one)) }

// Scale is z as a fraction of FontSize. A z outside the steps is held to
// the nearest end.
func (z Zoom) Scale() float32 {
	return scales[min(max(int(z)+one, 0), len(scales)-1)]
}

// Size is z's text size in sp.
func (z Zoom) Size() float32 { return FontSize * z.Scale() }
