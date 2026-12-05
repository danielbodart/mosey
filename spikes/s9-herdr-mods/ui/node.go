// Package ui is S9's element tree, its flexbox layout and its Gio painter:
// the part of herdr's gpui-kit that the tabs and agents mods need, written
// fresh on Gio. A mod's render() builds a tree of Nodes through package
// host; Layout gives each Node a box; Paint draws the boxes with Gio ops.
//
// Lengths are logical pixels (Gio dp), as gpui-kit's are. Layout follows
// CSS flexbox closely enough for these two mods, and says where it does
// not (layout.go).
package ui

import (
	"image/color"
)

// Kind is what a Node draws besides its box.
type Kind uint8

const (
	Box   Kind = iota // div(), h_flex(), v_flex()
	Text              // a string child
	SVG               // svg(path): tinted with the text colour
	Image             // image(path): its own colours
)

// LenKind says how a Len resolves.
type LenKind uint8

const (
	Auto LenKind = iota
	Px
	Pct // of the parent's content box
)

// Len is a CSS-like length.
type Len struct {
	K LenKind
	V float32
}

// PxLen and PctLen are the two definite lengths.
func PxLen(v float32) Len  { return Len{Px, v} }
func PctLen(v float32) Len { return Len{Pct, v} }

func (l Len) resolve(base float32) (float32, bool) {
	switch l.K {
	case Px:
		return l.V, true
	case Pct:
		if base < 0 {
			return 0, false
		}
		return base * l.V / 100, true
	}
	return 0, false
}

// Align is align-items, align-self and justify-content.
type Align uint8

const (
	AlignAuto Align = iota // align-self only: the parent's align-items
	Start
	Center
	End
	Stretch
	Between // justify only
	Around
	Evenly
)

// Overflow is per axis.
type Overflow uint8

const (
	Visible Overflow = iota
	Hidden
	Scroll
)

// Style is one element's style. Text fields (TextColor, TextSize, Weight,
// NoWrap, Ellipsis, TextAlign) are inherited by text below, as GPUI's text
// style is.
type Style struct {
	Flex   bool // display: flex; otherwise block (children in a column, stretched)
	Column bool // flex-direction: column

	W, H, MinW, MinH, MaxW, MaxH Len
	Grow, Shrink                 float32
	Basis                        Len
	Items, Self, Justify         Align
	Gap                          [2]float32 // column gap (x), row gap (y)
	Pad, Margin, Border          [4]float32 // top, right, bottom, left
	Radius                       [4]float32 // top-left, top-right, bottom-right, bottom-left
	BorderColor, Bg              *color.NRGBA
	OverflowX, OverflowY         Overflow
	Absolute                     bool
	Inset                        [4]Len // top, right, bottom, left, for Absolute
	Opacity                      float32

	TextColor *color.NRGBA
	TextSize  float32
	Weight    int // 0 inherit, else 100..900
	NoWrap    bool
	Ellipsis  bool
	TextAlign Align // Start, Center, End

	// SpinMS turns the element once every SpinMS milliseconds.
	SpinMS float32
	Cursor string
}

// DefaultStyle is GPUI's default: block, auto sizes, shrink 1.
func DefaultStyle() Style {
	return Style{Shrink: 1, Opacity: 1, Items: Stretch}
}

// Handler is an event handler. It answers whether the event stops here.
type Handler func(ev map[string]any) (stop bool)

// Node is one element of a render.
type Node struct {
	Kind Kind
	ID   string
	S    Style
	// Ops are the style setters, in order: a hover style is Ops applied
	// over S while the pointer is over the element.
	Hover   []func(*Style)
	Kids    []*Node
	Text    string
	Path    string
	Tooltip string
	On      map[string]Handler
	Scroll  *ScrollState
	// Frames, if set, are shown one after another, FramesMS apart.
	Frames   []string
	FramesMS float32
	// OnSize is called after layout when the box's size changed.
	OnSize func(w, h float32)

	// Layout results: the border box, in window dp.
	X, Y, W, H float32
	// ContentW and ContentH are the children's extent, for scroll areas.
	ContentW, ContentH float32
}

// ScrollState is a ScrollHandle's: what layout found and what code asked.
type ScrollState struct {
	OffX, OffY         float32
	ViewW, ViewH       float32
	ContentW, ContentH float32
	WantItem           int // -1 when nothing is asked
	lastW, lastH       float32
}

// NewScroll is an empty ScrollState.
func NewScroll() *ScrollState { return &ScrollState{WantItem: -1} }

// Walk calls fn on n and every node below it, parents first.
func (n *Node) Walk(fn func(*Node)) {
	fn(n)
	for _, k := range n.Kids {
		k.Walk(fn)
	}
}

// Find is the first node with this id.
func (n *Node) Find(id string) *Node {
	var found *Node
	n.Walk(func(m *Node) {
		if found == nil && m.ID == id {
			found = m
		}
	})
	return found
}
