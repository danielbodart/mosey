package view

import (
	"strconv"

	"github.com/danielbodart/mosey/internal/gui/oklch"
)

// A ColorPicker (mosey's own, B3) is built from parts that exist (§4.1
// of docs/plans/base-catalog-and-themes.md): a swatch that the renderer
// draws, three Sliders for the colour's OKLCH lightness, chroma and hue,
// and a one-line TextField for its "#rrggbb". Build gives the picker
// these parts as its Children, so that each one is a stop of its own
// and takes the keys, the drawing, the driver's tree and AT-SPI of its
// kind. Each part has the picker's Path, and its Part says which part it
// is: the renderer writes a part's change as the picker's colour, not as
// a number or a text.
//
// The value is a string. A value that is a colour (oklch.ParseHex) gives
// the sliders its OKLCH; one that is not gives them 0, and the hex part
// shows it as it is, with the error edge. Nothing is written until the
// user makes a colour: a slider always makes one, and the hex part only
// a text that ParseHex takes.
//
// A colour of 8 bits has fewer values than the sliders: many positions
// of the hue slider give one grey, for example. So the renderer keeps
// the OKLCH value that the user made last (Keep), and the sliders show
// it while the colour is still the one that it makes. Without it, a
// slider would jump back to the colour's own OKLCH at each step, and a
// key step that does not change the 8-bit colour would never move it.

// ColourPart says which part of a ColorPicker a node is.
type ColourPart uint8

const (
	// NoPart is every node that is no part of a ColorPicker.
	NoPart ColourPart = iota
	// PartL, PartC and PartH are the Sliders of the lightness (0 to 1),
	// the chroma (0 to oklch.MaxChroma) and the hue (0 to 360 degrees).
	PartL
	PartC
	PartH
	// PartHex is the TextField of the "#rrggbb".
	PartHex
)

// partOf is each part: its label, its key's id and, for a Slider, its
// max. A label is the part's name for a screen reader too (ui.md §7)
// [D: Claude, 2026-12-29: English, as the DateTimeInput's month names,
// until there is a locale].
var partOf = [...]struct {
	label, id string
	max       float64
}{
	PartL:   {"Lightness", "#L", 1},
	PartC:   {"Chroma", "#C", oklch.MaxChroma},
	PartH:   {"Hue", "#h", 360},
	PartHex: {"Hex", "#hex", 0},
}

// colourParts are the parts of the ColorPicker n, from its Value, Key
// and Path. A part's key comes from the picker's key and an id with "#".
// A component id may hold "#" too (B36), but no component is a child of
// the picker, so no other node has the picker's key as its parent, and
// a part's key is no other node's key.
func colourParts(n *Node) []*Node {
	o, _ := ColourOf(n)
	n.Colour = o
	kids := make([]*Node, 0, 4)
	for p := PartL; p <= PartHex; p++ {
		k := &Node{ID: n.ID, Key: key(n.Key, partOf[p].id, -1), Text: partOf[p].label, Path: n.Path, Part: p, Picker: n.Key, Colour: o}
		if p == PartHex {
			k.Type, k.Variant, k.Value = "TextField", "shortText", n.Value
		} else {
			k.Type, k.Max, k.Number = "Slider", partOf[p].max, channel(o, p)
		}
		kids = append(kids, k)
	}
	return kids
}

// ColourOf is the OKLCH value of the ColorPicker n's colour, and whether
// its value is a colour: the zero value when it is not.
func ColourOf(n *Node) (oklch.OKLCH, bool) {
	c, ok := oklch.ParseHex(n.Value)
	if !ok {
		return oklch.OKLCH{}, false
	}
	return oklch.FromSRGB(c), true
}

// channel is the part p of o, held to its Slider's range.
func channel(o oklch.OKLCH, p ColourPart) float64 {
	var v float64
	switch p {
	case PartL:
		v = o.L
	case PartC:
		v = o.C
	case PartH:
		v = o.H
	}
	return min(max(v, 0), partOf[p].max)
}

// SetChannel is o with its part p at v, held to the sRGB gamut
// (oklch.Gamut): the OKLCH value that a move of the part's Slider makes.
func SetChannel(o oklch.OKLCH, p ColourPart, v float64) oklch.OKLCH {
	switch p {
	case PartL:
		o.L = v
	case PartC:
		o.C = v
	case PartH:
		o.H = v
	}
	return oklch.Gamut(o)
}

// ColourHex is the "#rrggbb" that o draws as.
func ColourHex(o oklch.OKLCH) string { return oklch.FormatHex(oklch.SRGB(o)) }

// Keep shows the OKLCH value o on the ColorPicker n and its sliders,
// when o draws as n's colour: the value that the user made last, of
// which the 8-bit colour is one rounding (doc above). Else n keeps the
// OKLCH of its own colour. It says whether o shows.
func Keep(n *Node, o oklch.OKLCH) bool {
	c, ok := oklch.ParseHex(n.Value)
	if !ok || oklch.SRGB(o) != c {
		return false
	}
	o = oklch.Gamut(o)
	n.Colour = o
	for _, k := range n.Children {
		k.Colour = o
		if k.Type == "Slider" {
			k.Number = channel(o, k.Part)
		}
	}
	return true
}

// ChannelText is the value v of the part p as its Slider shows it: the
// lightness as a percentage, the chroma to three places and the hue in
// degrees, as CSS Color 4 writes oklch() (§9.4).
func ChannelText(p ColourPart, v float64) string {
	switch p {
	case PartL:
		return strconv.FormatFloat(v*100, 'f', 1, 64) + "%"
	case PartC:
		return strconv.FormatFloat(v, 'f', 3, 64)
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + "°"
}
