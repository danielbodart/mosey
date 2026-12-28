package main

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The input controls of the base catalog (§4.1 of
// docs/plans/base-catalog-and-themes.md): each draws from the theme's
// style for its component (internal/gui/theme, styles.go), so no colour,
// size or shape here is a constant, and a native look is a theme. Each
// writes only to the window's copy of the data model (fieldedit), as a
// TextField does (ui.md §7).

// clickable is the Clickable of the node k, made at its first frame.
func (d *uiWidgets) clickable(k nodeKey) *widget.Clickable {
	d.used[k] = true
	c, ok := d.clicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.clicks[k] = c
	}
	return c
}

// checkBox draws a CheckBox: its box or switch (control.checkbox.shape),
// then its label, and toggles it when it is clicked. A click is a press
// on a Button for the focus: it keeps the focus where it was (ui.md §12).
// The selection draws the focus ring round the box or the switch.
func (r *renderer) checkBox(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	c := d.clickable(k)
	for c.Clicked(gtx) {
		r.hit = true
		d.toggle(seq, n)
	}
	if c.Pressed() {
		r.hit = true
	}
	th := r.f.th
	st := th.CheckBox(n.Checked)
	selected := seq != 0 && d.selected(seq, n.Key)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		// ring is the selection's ring, which draws after the Clickable,
		// as the Clickable clips what it draws to its own area.
		var ring op.CallOp
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			w, h := gtx.Dp(unit.Dp(float32(st.W))), gtx.Dp(unit.Dp(float32(st.H)))
			gap := gtx.Dp(unit.Dp(float32(st.Gap)))
			g := gtx
			g.Constraints.Min = image.Point{}
			g.Constraints.Max.X = max(gtx.Constraints.Max.X-w-gap, 0)
			m := op.Record(gtx.Ops)
			ld := r.plainLabel(g, n.Text, "body", th.TextColour("body", r.on))
			label := m.Stop()
			high := max(h, ld.Size.Y)
			size := gtx.Constraints.Constrain(image.Pt(w+gap+ld.Size.X, high))
			t := op.Offset(image.Pt(0, (high-h)/2)).Push(gtx.Ops)
			r.drawCheck(gtx, st, image.Pt(w, h), n.Checked)
			t.Pop()
			if selected {
				m := op.Record(gtx.Ops)
				t := op.Offset(image.Pt(0, (high-h)/2)).Push(gtx.Ops)
				r.selectionRing(gtx, image.Rectangle{Max: image.Pt(w, h)}, st.Radius)
				t.Pop()
				ring = m.Stop()
			}
			t = op.Offset(image.Pt(w+gap, (high-ld.Size.Y)/2)).Push(gtx.Ops)
			label.Add(gtx.Ops)
			t.Pop()
			return layout.Dimensions{Size: size}
		})
		ring.Add(gtx.Ops)
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedCheck, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
		}
		return dims
	})
}

// drawCheck draws a CheckBox's control of size in the style st from the
// top left: a box with the theme's check icon when checked, or a track
// with a round thumb at its end when checked and at its start when
// clear.
func (r *renderer) drawCheck(gtx layout.Context, st theme.CheckBoxStyle, size image.Point, checked bool) {
	rect := image.Rectangle{Max: size}
	rr := min(gtx.Dp(unit.Dp(float32(st.Radius))), size.Y/2)
	if st.Fill.A != 0 {
		paint.FillShape(gtx.Ops, r.flat(st.Fill), clip.UniformRRect(rect, rr).Op(gtx.Ops))
	}
	if st.Edge.A != 0 {
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(st.Width))), r.flat(st.Edge))
	}
	switch st.Shape {
	case "switch":
		in := gtx.Dp(unit.Dp(float32(st.Inset)))
		side := max(size.Y-2*in, 0)
		x := in
		if checked {
			x = size.X - in - side
		}
		thumb := image.Rectangle{Min: image.Pt(x, in), Max: image.Pt(x+side, in+side)}
		paint.FillShape(gtx.Ops, st.Mark, clip.Ellipse(thumb).Op(gtx.Ops))
	default:
		if checked {
			if path, box, ok := r.iconPath("check", nil); ok {
				drawIcon(gtx, path, box, min(size.X, size.Y), st.Mark)
			}
		}
	}
}

// selectionRing draws the keyboard selection's ring round the control
// rect, whose corner is radius dp: a line of border.focus in color.focus,
// one ring's width off the edge, so that it shows also round a fill of
// the focus colour (ui.md §12).
func (r *renderer) selectionRing(gtx layout.Context, rect image.Rectangle, radius float64) {
	th := r.f.th
	ring := gtx.Dp(unit.Dp(float32(th.Ring)))
	rr := min(gtx.Dp(unit.Dp(float32(radius))), rect.Dy()/2)
	edgeLine(gtx, rect.Inset(-2*ring), rr+2*ring, ring, th.Focus)
}

// plainLabel draws s as one label, with no marks, in the size and the
// weight of the Text variant v, wrapped to the width, with no inset: the
// label of a control.
func (r *renderer) plainLabel(gtx layout.Context, s, v string, c color.NRGBA) layout.Dimensions {
	ts := r.f.th.Text(v)
	size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	f := r.face(roleUI)
	f.Weight = font.Weight(ts.Weight - 400)
	return widget.Label{}.Layout(gtx, r.shaper, f, size, s, material)
}

// toggle checks or clears the CheckBox n of the surface seq, from the
// state that the window's copy holds now, so that two presses in one
// frame give two changes. A CheckBox with no path, whose value is a
// literal or a call, does not change: the user cannot edit it (ui.md
// §7).
func (d *uiWidgets) toggle(seq uint64, n *uiview.Node) {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface checkbox id=%d source=%s: no path to write", seq, n.ID)
		return
	}
	v, _ := a2ui.Lookup(d.drawnSurface(seq).Data, n.Path)
	checked := !(v.Kind == a2ui.Bool && v.B)
	st.SetBool(n.Path, checked)
	keylogf("surface checkbox id=%d source=%s checked=%t", seq, n.ID, checked)
}
