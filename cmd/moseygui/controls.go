package main

import (
	"image"
	"image/color"
	"strconv"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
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

// slideState is a Slider's drag: its gesture, and while a pointer holds
// it, the value that it shows and where the last frame placed it when
// the press came. The value goes to the window's copy only at the
// release, and only if the Slider is in the same place then: a drag
// counts only where the user saw it (§4.2 of
// plans/base-catalog-and-themes.md, ui.md §7).
type slideState struct {
	drag  gesture.Drag
	held  bool
	value float64
	at    image.Rectangle
}

// slide is the drag state of the Slider k, made at its first frame.
func (d *uiWidgets) slide(k nodeKey) *slideState {
	d.used[k] = true
	s, ok := d.slides[k]
	if !ok {
		s = new(slideState)
		d.slides[k] = s
	}
	return s
}

// placedRect is where the last frame placed the node k as kind, in the
// window's pixels, or the empty rectangle.
func (d *uiWidgets) placedRect(k nodeKey, kind placedKind) image.Rectangle {
	for _, at := range d.lastPlaced {
		if at.kind == kind && at.key == k {
			return at.rect
		}
	}
	return image.Rectangle{}
}

// slideFrac is where x is along a Slider's track of width w, from 0 to
// 1: the thumb's centre stops ends from each side, so that the thumb
// stays inside the track's area.
func slideFrac(x float32, w, ends int) float64 {
	span := w - 2*ends
	if span <= 0 {
		return 0
	}
	return min(max(float64(x-float32(ends))/float64(span), 0), 1)
}

// slider draws a Slider: its label with its value at the line's end,
// then its track with the thumb at its value. A drag or a click on the track moves the
// thumb; the release writes the value to the window's copy (setNumber).
// A press keeps the focus where it was, as a press on a Button does
// (ui.md §12). The selection draws the focus ring round the thumb.
func (r *renderer) slider(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	s := d.slide(k)
	th := r.f.th
	st := th.Slider()
	thumb := gtx.Dp(unit.Dp(float32(st.Thumb)))
	ends := thumb / 2
	for {
		e, ok := s.drag.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			break
		}
		r.hit = true
		w := d.trackWidth[k]
		switch e.Kind {
		case pointer.Press:
			s.held, s.at = true, d.placedRect(k, placedSlider)
			s.value = uiview.SliderAt(n, slideFrac(e.Position.X, w, ends))
		case pointer.Drag:
			if s.held {
				s.value = uiview.SliderAt(n, slideFrac(e.Position.X, w, ends))
			}
		case pointer.Release:
			if s.held && d.placedRect(k, placedSlider) == s.at {
				d.setNumber(seq, n, s.value)
			}
			s.held = false
		case pointer.Cancel:
			s.held = false
		}
	}
	value := n.Number
	if s.held {
		value = s.value
	}
	selected := seq != 0 && d.selected(seq, n.Key)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		// The Slider takes the width of its place, as a TextField does.
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		width := gtx.Constraints.Max.X
		g := gtx
		g.Constraints.Min = image.Point{}
		// The value shows at the end of the label's line, in the
		// caption's style, as A2UI's guide allows ("Optionally display
		// the current numeric value next to the slider track"). It is
		// not beside the track, so that the track keeps its place while
		// the value's width changes in a drag.
		m := op.Record(gtx.Ops)
		vd := r.plainLabel(g, sliderText(value), "caption", th.TextColour("caption", r.on))
		shown := m.Stop()
		gap := gtx.Dp(unit.Dp(float32(st.Gap)))
		y := vd.Size.Y
		if n.Text != "" {
			lg := g
			lg.Constraints.Max.X = max(width-vd.Size.X-gap, 0)
			y = max(y, r.plainLabel(lg, n.Text, "body", th.TextColour("body", r.on)).Size.Y)
		}
		t := op.Offset(image.Pt(width-vd.Size.X, y-vd.Size.Y)).Push(gtx.Ops)
		shown.Add(gtx.Ops)
		t.Pop()
		trackW := width
		high := thumb
		area := image.Rectangle{Min: image.Pt(0, y), Max: image.Pt(trackW, y+high)}
		d.trackWidth[k] = trackW

		t = op.Offset(area.Min).Push(gtx.Ops)
		a := clip.Rect{Max: area.Size()}.Push(gtx.Ops)
		s.drag.Add(gtx.Ops)
		pointer.CursorPointer.Add(gtx.Ops)
		a.Pop()
		line := max(gtx.Dp(unit.Dp(float32(st.Track))), 1)
		cy := high / 2
		x := ends + int(uiview.SliderFrac(n, value)*float64(max(trackW-2*ends, 0)))
		done := image.Rect(ends, cy-line/2, x, cy-line/2+line)
		rest := image.Rect(x, cy-line/2, max(trackW-ends, x), cy-line/2+line)
		paint.FillShape(gtx.Ops, r.flat(st.Rest), clip.UniformRRect(rest, line/2).Op(gtx.Ops))
		paint.FillShape(gtx.Ops, r.flat(st.Done), clip.UniformRRect(done, line/2).Op(gtx.Ops))
		knob := image.Rect(x-thumb/2, cy-thumb/2, x-thumb/2+thumb, cy-thumb/2+thumb)
		paint.FillShape(gtx.Ops, r.flat(st.Handle), clip.Ellipse(knob).Op(gtx.Ops))
		if selected {
			r.selectionRing(gtx, knob, st.Thumb/2)
		}
		t.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedSlider, key: k, source: n.ID, rect: area, ends: ends})
		}
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, y+high))}
	})
}

// sliderText is a Slider's value as it shows: at most six significant
// digits, so that a long fraction or a huge number fits beside the track.
func sliderText(v float64) string {
	return strconv.FormatFloat(v, 'g', 6, 64)
}

// setNumber writes v, a value that the Slider n can make
// (uiview.SliderAt, SliderStep), to the window's copy at its path. A
// Slider with no path, whose value is a literal or a call, does not
// change: the user cannot edit it (ui.md §7).
func (d *uiWidgets) setNumber(seq uint64, n *uiview.Node, v float64) {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface slider id=%d source=%s: no path to write", seq, n.ID)
		return
	}
	if err := st.SetNumber(n.Path, v); err != nil {
		uilogf("surface slider id=%d source=%s: %v", seq, n.ID, err)
		return
	}
	keylogf("surface slider id=%d source=%s value=%s", seq, n.ID, strconv.FormatFloat(v, 'g', -1, 64))
}
