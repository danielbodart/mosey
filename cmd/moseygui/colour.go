package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The ColorPicker (§4.1 of docs/plans/base-catalog-and-themes.md): a
// swatch, then its parts, which view.Build makes: three Sliders for the
// colour's OKLCH and a TextField for its hex. The parts draw, take keys
// and show in the driver's tree as their kinds do. Only their writes
// differ: each part writes the picker's colour as "#rrggbb" in lower
// case, with fieldedit's SetColour.
//
// Two states are the renderer's own, as a ChoicePicker's filter is, and
// go to no one:
//   - colours is the OKLCH value that the user made last with a slider,
//     by the picker's node. The sliders show it while the colour is the
//     one that it draws as (view.Keep), so that a step that keeps the
//     8-bit colour still moves its slider.
//   - hexDrafts is the text of each hex field while the user types it,
//     by the field's node. It writes only a text that oklch.ParseHex
//     takes [§4.1 of the plan: "an invalid value gets an error edge and
//     no write"], so a draft that is no colour yet shows with the error
//     edge and the path keeps its colour.

// hexDraft is the text of a hex field as the user types it, and base,
// the value at its path when the draft last wrote or began. When the
// value at the path is no longer base, a slider or the owner changed the
// colour, and the field shows the new value: the draft goes.
type hexDraft struct {
	text *secret.Entry
	base string
}

// colorPicker draws a ColorPicker: its label and its swatch, inset as a
// control is, then its parts, each inset as its own kind is, so that the
// label, the swatch and the parts line up. The swatch is the colour; a
// value that is no colour draws no fill and the error edge.
func (r *renderer) colorPicker(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	d := r.wd
	d.used[nodeKey{seq, n.Key}] = true
	th := r.f.th
	st := th.Colour()
	c, valid := oklch.ParseHex(n.Value)
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	width := gtx.Constraints.Max.X
	head := r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		g := gtx
		g.Constraints.Min = image.Point{}
		y := 0
		gap := gtx.Dp(unit.Dp(float32(st.Gap)))
		if n.Text != "" {
			y = r.plainLabel(g, n.Text, "body", th.TextColour("body", r.on)).Size.Y + gap
		}
		h := gtx.Dp(unit.Dp(float32(st.Swatch)))
		rect := image.Rect(0, y, gtx.Constraints.Max.X, y+h)
		rr := min(gtx.Dp(unit.Dp(float32(st.Radius))), h/2)
		if valid {
			paint.FillShape(gtx.Ops, c, clip.UniformRRect(rect, rr).Op(gtx.Ops))
		}
		edge, w := r.flat(st.Edge), st.Width
		if !valid && n.Value != "" {
			edge, w = st.Error, st.ErrorWidth
		}
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(w))), edge)
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(gtx.Constraints.Max.X, y+h))}
	})
	y := head.Size.Y
	g := gtx
	g.Constraints.Min = image.Pt(width, 0)
	g.Constraints.Max.Y = max(gtx.Constraints.Max.Y-y, 0)
	start := len(r.placed)
	t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	pd := r.flex(g, seq, layout.Vertical, "start", "stretch", n.Children)
	t.Pop()
	r.moved(start, image.Pt(0, y))
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, y+pd.Size.Y))}
}

// keepColours shows on each ColorPicker in the tree from root of the
// surface seq the OKLCH value that the user made last, while it is still
// the picker's colour (view.Keep).
func (d *uiWidgets) keepColours(seq uint64, root *uiview.Node) {
	if root == nil || len(d.colours) == 0 {
		return
	}
	if root.Type == "ColorPicker" {
		if o, ok := d.colours[nodeKey{seq, root.Key}]; ok {
			uiview.Keep(root, o)
		}
		return
	}
	for _, c := range root.Children {
		d.keepColours(seq, c)
	}
}

// colourValue is the value at path in the window's copy of the surface
// seq as text, as the tree reads it: "" when it is no string.
func (d *uiWidgets) colourValue(seq uint64, path a2ui.Pointer) string {
	s := d.drawnSurface(seq)
	if s == nil {
		return ""
	}
	if v, ok := a2ui.Lookup(s.Data, path); ok && v.Kind == a2ui.String {
		return v.S
	}
	return ""
}

// setChannel moves the part p, a slider of a ColorPicker of the surface
// seq, to v, and writes the colour that it makes to the window's copy:
// the picker's colour as the copy holds it now, so that two moves in one
// frame give two changes, with the part's channel at v, held to the sRGB
// gamut. A picker with no path, whose value is a literal or a call, does
// not change: the user cannot edit it (ui.md §7).
func (d *uiWidgets) setChannel(seq uint64, p *uiview.Node, v float64) {
	st, ok := d.copyOf(seq)
	if !ok || p.Path == nil {
		uilogf("surface colour id=%d source=%s: no path to write", seq, p.ID)
		return
	}
	pk := nodeKey{seq, p.Picker}
	o := p.Colour
	if c, ok := oklch.ParseHex(d.colourValue(seq, p.Path)); ok {
		o = oklch.FromSRGB(c)
		if kept, ok := d.colours[pk]; ok && oklch.SRGB(kept) == c {
			o = kept
		}
	}
	o = uiview.SetChannel(o, p.Part, v)
	hex := uiview.ColourHex(o)
	if err := st.SetColour(p.Path, hex); err != nil {
		uilogf("surface colour id=%d source=%s: %v", seq, p.ID, err)
		return
	}
	d.colours[pk] = o
	// The tree that the last frame drew shows it at once, so that a
	// second key in this frame steps from it (view.Select).
	d.keepColours(seq, d.drawn[seq].root)
	keylogf("surface colour id=%d source=%s value=%s", seq, p.ID, hex)
}

// editHex runs f with the text of the hex field n of a ColorPicker of
// the surface seq, and writes it when it is a colour, in lower case
// (oklch.NormalHex). The text starts as the value at the path. It says
// whether the field has a path to write.
func (d *uiWidgets) editHex(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		return false
	}
	k := nodeKey{seq, n.Key}
	now := d.colourValue(seq, n.Path)
	dr, ok := d.hexDrafts[k]
	if !ok || dr.base != now {
		if ok {
			dr.text.Wipe()
		}
		dr = &hexDraft{text: secret.New(), base: now}
		dr.text.Insert(now)
		d.hexDrafts[k] = dr
	}
	f(dr.text)
	hex, ok := oklch.NormalHex(string(dr.text.Bytes()))
	if !ok {
		return true
	}
	if err := st.SetColour(n.Path, hex); err != nil {
		uilogf("surface colour id=%d source=%s: %v", seq, n.ID, err)
		return true
	}
	dr.base = hex
	// A typed colour is exact: the sliders show its own OKLCH.
	delete(d.colours, nodeKey{seq, n.Picker})
	keylogf("surface colour id=%d source=%s value=%s", seq, n.ID, hex)
	return true
}

// hexShown is the text that the hex field n of the surface seq shows,
// and whether it gets the error edge: its draft while the value at its
// path is the one that the draft began from or wrote, else the value.
// A text that is no colour gets the edge; an empty one shows the label,
// as an empty field does.
func (d *uiWidgets) hexShown(seq uint64, n *uiview.Node) (string, bool) {
	shown := n.Value
	if dr, ok := d.hexDrafts[nodeKey{seq, n.Key}]; ok && dr.base == n.Value {
		shown = string(dr.text.Bytes())
	}
	_, ok := oklch.ParseHex(shown)
	return shown, shown != "" && !ok
}

// dropHexDrafts zeroes and drops the draft of each hex field that this
// frame did not draw.
func (d *uiWidgets) dropHexDrafts() {
	for k, dr := range d.hexDrafts {
		if !d.used[k] {
			dr.text.Wipe()
			delete(d.hexDrafts, k)
		}
	}
}
