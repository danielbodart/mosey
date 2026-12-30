package main

import (
	"image"
	"image/color"
	"strconv"
	"unicode"
	"unicode/utf8"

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
		uilogf("surface checkbox id=%d source=%s: no path to write", seq, a2ui.LogID(n.ID))
		return
	}
	v, _ := a2ui.Lookup(d.drawnSurface(seq).Data, n.Path)
	checked := !(v.Kind == a2ui.Bool && v.B)
	st.SetBool(n.Path, checked)
	keylogf("surface checkbox id=%d source=%s checked=%t", seq, a2ui.LogID(n.ID), checked)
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
		vd := r.plainLabel(g, sliderText(n, value), "caption", th.TextColour("caption", r.on))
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

// sliderText is the value v of the Slider n as it shows: at most six
// significant digits, so that a long fraction or a huge number fits
// beside the track, or a ColorPicker's channel as CSS writes it
// (view.ChannelText).
func sliderText(n *uiview.Node, v float64) string {
	if n.Part != uiview.NoPart {
		return uiview.ChannelText(n.Part, v)
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

// setNumber writes v, a value that the Slider n can make
// (uiview.SliderAt, SliderStep), to the window's copy at its path. A
// Slider with no path, whose value is a literal or a call, does not
// change: the user cannot edit it (ui.md §7). A slider of a
// ColorPicker writes the picker's colour (setChannel).
func (d *uiWidgets) setNumber(seq uint64, n *uiview.Node, v float64) {
	if n.Part != uiview.NoPart {
		d.setChannel(seq, n, v)
		return
	}
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface slider id=%d source=%s: no path to write", seq, a2ui.LogID(n.ID))
		return
	}
	if err := st.SetNumber(n.Path, v); err != nil {
		uilogf("surface slider id=%d source=%s: %v", seq, a2ui.LogID(n.ID), err)
		return
	}
	keylogf("surface slider id=%d source=%s value=%s", seq, a2ui.LogID(n.ID), strconv.FormatFloat(v, 'g', -1, 64))
}

// MaxFilter bounds the text of a ChoicePicker's filter, in bytes: more
// is no use to match a label, and the filter is the renderer's own state
// that the user types [choice].
const MaxFilter = 256

// choiceKey is one option of a ChoicePicker: the picker's node and the
// option's index.
type choiceKey struct {
	node nodeKey
	item int
}

// choiceClick is the Clickable of the option k, made at its first frame.
func (d *uiWidgets) choiceClick(k choiceKey) *widget.Clickable {
	d.used[k.node] = true
	c, ok := d.choiceClicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.choiceClicks[k] = c
	}
	return c
}

// shownIn is the renderer's own state of the surface seq for view.Parts:
// each ChoicePicker shows the options that its filter keeps, each Tabs
// its active tab, and each Modal its content only while it is open.
type shownIn struct {
	d   *uiWidgets
	seq uint64
}

// Shows says whether the option i of a ChoicePicker shows, and whether
// the child i of a Tabs is its active tab's; every child of any other
// node shows.
func (s shownIn) Shows(n *uiview.Node, i int) bool {
	switch n.Type {
	case "ChoicePicker":
		return uiview.FilterShows(n, i, s.d.filters[nodeKey{s.seq, n.Key}])
	case "Tabs":
		return i == s.d.activeTab(s.seq, n)
	case "Modal":
		return i == 0 || s.d.modalOpen(s.seq, n)
	}
	return true
}

// choicePicker draws a ChoicePicker: its label, its filter field when it
// is filterable, then the options that the filter keeps, as marks beside
// their labels or as chips, by its displayStyle [A2UI's guide]. A click
// on an option chooses it (choose) and keeps the focus where it was, as a
// press on a Button does. A click on the filter field selects the
// picker, so that the keys type into the filter. The selection draws the
// focus ring round the option that the keys act on.
func (r *renderer) choicePicker(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	filter := d.filters[k]
	selected := seq != 0 && d.selected(seq, n.Key)
	// The ring is round the filter while the keys type into it, else
	// round the option that they act on.
	inFilter := selected && n.Filterable && d.sel[seq].Item == uiview.FilterItem
	cursor := -1
	if selected && !inFilter {
		cursor = uiview.ChoiceCursor(n, d.sel[seq].Item, filter)
	}
	th := r.f.th
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		width := gtx.Constraints.Max.X
		g := gtx
		g.Constraints.Min = image.Point{}
		y := 0
		gap := gtx.Dp(unit.Dp(float32(th.ChoiceGap)))
		first := len(r.placed)
		if n.Text != "" {
			y = r.plainLabel(g, n.Text, "body", th.TextColour("body", r.on)).Size.Y + gap
		}
		if n.Filterable {
			fs := len(r.placed)
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			fd := r.filterField(gtx, seq, n, filter, inFilter)
			t.Pop()
			r.moved(fs, image.Pt(0, y))
			y += fd.Size.Y + gap
		}
		view := r.choiceOptions(gtx, seq, n, filter, cursor, y)
		// The focus is the filter while the keys type into it, else the
		// option that they act on, where it shows (B33).
		for _, at := range r.placed[first:] {
			if selected && at.key == k && (inFilter && at.kind == placedField || !inFilter && at.kind == placedChoice && at.item == cursor) {
				r.focusPart(seq, n, at.rect)
				break
			}
		}
		size := gtx.Constraints.Constrain(image.Pt(width, y+view))
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedPicker, key: k, source: n.ID, rect: image.Rectangle{Max: size}})
		}
		return layout.Dimensions{Size: size}
	})
}

// choiceScroll is the scroll of a ChoicePicker's options, when they are
// taller than the room that its place gives: off is how far down the
// options show, in pixels. cursor and filter are the option that the
// keys acted on and the filter in the last frame, so that the options
// scroll to the option only when it changes, as a List scrolls to its
// selection only when a key moved it (selection.go). step is the height
// of an option, the driver's wheel notch.
type choiceScroll struct {
	scroll gesture.Scroll
	off    int
	cursor int
	filter string
	step   int
}

// choiceScrollOf is the scroll of the ChoicePicker k, made at its first
// frame.
func (d *uiWidgets) choiceScrollOf(k nodeKey) *choiceScroll {
	d.used[k] = true
	sc, ok := d.choiceScrolls[k]
	if !ok {
		sc = &choiceScroll{cursor: -1}
		d.choiceScrolls[k] = sc
	}
	return sc
}

// choiceOptions draws the options of the ChoicePicker n at y in its
// place, as rows or as chips, and says how high they show. When they are
// taller than the room below y, they show in that room and scroll: with
// the wheel, and to the option that the keys act on (cursor) when it
// changes, so that the focused option stays in view. A picker can hold
// MaxOptions options, far more than a window shows (§7 of
// docs/plans/base-catalog-and-themes.md). An option that is out of view
// places nothing, so neither a click nor the driver reaches it, as a row
// that a List scrolled away.
func (r *renderer) choiceOptions(gtx layout.Context, seq uint64, n *uiview.Node, filter string, cursor, y int) int {
	k := nodeKey{seq, n.Key}
	sc := r.wd.choiceScrollOf(k)
	width := gtx.Constraints.Max.X
	room := max(gtx.Constraints.Max.Y-y, 0)
	og := gtx
	og.Constraints.Max.Y = unbounded
	start := len(r.placed)
	m := op.Record(gtx.Ops)
	var od layout.Dimensions
	if n.Style == "chips" {
		od = r.choiceChips(og, seq, n, filter, cursor)
	} else {
		od = r.choiceRows(og, seq, n, filter, cursor)
	}
	call := m.Stop()
	total := od.Size.Y
	moved := cursor != sc.cursor || filter != sc.filter
	sc.cursor, sc.filter = cursor, filter
	sc.step = 0
	for _, at := range r.placed[start:] {
		if at.kind == placedChoice {
			sc.step = at.rect.Dy()
			break
		}
	}
	if total <= room {
		sc.off = 0
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
		r.moved(start, image.Pt(0, y))
		return total
	}
	// The focus ring draws outside its option (selectionRing), so the
	// options that scroll have room for it above the first and below
	// the last, and the scroll to an option keeps its ring in view.
	pad := 3 * gtx.Dp(unit.Dp(float32(r.f.th.Ring)))
	total += 2 * pad
	r.moved(start, image.Pt(0, pad))
	sc.off += sc.scroll.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical,
		pointer.ScrollRange{}, pointer.ScrollRange{Min: -sc.off, Max: max(total-room-sc.off, 0)})
	if moved && cursor >= 0 {
		for _, at := range r.placed[start:] {
			if at.kind != placedChoice || at.item != cursor {
				continue
			}
			if at.rect.Min.Y-pad < sc.off {
				sc.off = at.rect.Min.Y - pad
			} else if at.rect.Max.Y+pad > sc.off+room {
				sc.off = at.rect.Max.Y + pad - room
			}
			break
		}
	}
	sc.off = min(max(sc.off, 0), total-room)
	t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	area := clip.Rect{Max: image.Pt(width, room)}.Push(gtx.Ops)
	sc.scroll.Add(gtx.Ops)
	o := op.Offset(image.Pt(0, pad-sc.off)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	o.Pop()
	area.Pop()
	t.Pop()
	shown := image.Rect(0, y, width, y+room)
	kept := r.placed[:start]
	for _, at := range r.placed[start:] {
		at.rect = at.rect.Add(image.Pt(0, y-sc.off)).Intersect(shown)
		if !at.rect.Empty() {
			kept = append(kept, at)
		}
	}
	r.placed = kept
	return room
}

// scrollChoices turns the wheel steps notches on the options of the
// ChoicePicker k, an option for each notch: the driver's scroll. It says
// whether the picker's options scroll at all.
func (d *uiWidgets) scrollChoices(k nodeKey, steps int) bool {
	sc, ok := d.choiceScrolls[k]
	if !ok || sc.step <= 0 {
		return false
	}
	// The next frame holds off to the options' height.
	sc.off = max(sc.off+steps*sc.step, 0)
	return true
}

// filterField draws a ChoicePicker's filter: a box as a TextField's,
// with the theme's search icon and the text that the user typed. It
// shows the picker's label nowhere: the label is above it.
func (r *renderer) filterField(gtx layout.Context, seq uint64, n *uiview.Node, filter string, selected bool) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	c := d.clickable(k)
	for c.Clicked(gtx) {
		d.selectField(seq, n)
	}
	th := r.f.th
	side, top := padding(th.Pad, th.FieldPad)
	sx, ty := gtx.Dp(side), gtx.Dp(top)
	dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		ts := th.Text("body")
		line := int(float64(gtx.Sp(unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp)))) * th.LineHeight)
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max.X = max(gtx.Constraints.Max.X-3*sx-line, 0)
		m := op.Record(gtx.Ops)
		ld := r.plainLabel(g, filter, "body", th.TextColour("body", nil))
		label := m.Stop()
		sz := image.Pt(gtx.Constraints.Max.X, max(ld.Size.Y, line)+2*ty)
		rect := image.Rectangle{Max: sz}
		rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(th.Outline))
		if selected {
			edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Ring))), th.Focus)
		}
		if path, box, ok := r.iconPath("search", nil); ok {
			t := op.Offset(image.Pt(sx, (sz.Y-line)/2)).Push(gtx.Ops)
			drawIcon(gtx, path, box, line, th.TextColour("caption", nil))
			t.Pop()
		}
		t := op.Offset(image.Pt(2*sx+line, (sz.Y-ld.Size.Y)/2)).Push(gtx.Ops)
		label.Add(gtx.Ops)
		t.Pop()
		return layout.Dimensions{Size: sz}
	})
	if seq != 0 {
		r.placed = append(r.placed, placedAt{kind: placedField, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
	}
	return dims
}

// choiceRows draws the options that the filter keeps as rows, each a
// check box or a radio button beside its label (choice.list.shape
// "marks").
func (r *renderer) choiceRows(gtx layout.Context, seq uint64, n *uiview.Node, filter string, cursor int) layout.Dimensions {
	th := r.f.th
	many := n.Variant == "multipleSelection"
	y := 0
	for i, o := range n.Options {
		if !uiview.FilterShows(n, i, filter) {
			continue
		}
		st := th.ChoiceMark(many, o.Chosen)
		if y > 0 {
			y += gtx.Dp(unit.Dp(float32(st.Between)))
		}
		ck := choiceKey{nodeKey{seq, n.Key}, i}
		c := r.choiceClicked(gtx, seq, n, ck)
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		var mark image.Rectangle
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			side := gtx.Dp(unit.Dp(float32(st.Size)))
			gap := gtx.Dp(unit.Dp(float32(st.Gap)))
			g := gtx
			g.Constraints.Min = image.Point{}
			g.Constraints.Max.X = max(gtx.Constraints.Max.X-side-gap, 0)
			m := op.Record(gtx.Ops)
			ld := r.plainLabel(g, o.Label, "body", th.TextColour("body", r.on))
			label := m.Stop()
			high := max(side, ld.Size.Y)
			mark = image.Rect(0, (high-side)/2, side, (high-side)/2+side)
			r.drawChoiceMark(gtx, st, mark, o.Chosen)
			lt := op.Offset(image.Pt(side+gap, (high-ld.Size.Y)/2)).Push(gtx.Ops)
			label.Add(gtx.Ops)
			lt.Pop()
			return layout.Dimensions{Size: image.Pt(side+gap+ld.Size.X, high)}
		})
		// The ring draws after the Clickable, which clips what it draws
		// to its own area.
		if i == cursor {
			r.selectionRing(gtx, mark, st.Radius)
		}
		t.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedChoice, key: ck.node, source: n.ID, item: i,
				rect: image.Rectangle{Min: image.Pt(0, y), Max: image.Pt(dims.Size.X, y+dims.Size.Y)}})
		}
		y += dims.Size.Y
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, y)}
}

// drawChoiceMark draws an option's mark in rect: a box with the theme's
// check icon, or a circle with a dot, when chosen.
func (r *renderer) drawChoiceMark(gtx layout.Context, st theme.ChoiceMarkStyle, rect image.Rectangle, chosen bool) {
	rr := min(gtx.Dp(unit.Dp(float32(st.Radius))), rect.Dy()/2)
	if st.Fill.A != 0 {
		paint.FillShape(gtx.Ops, r.flat(st.Fill), clip.UniformRRect(rect, rr).Op(gtx.Ops))
	}
	if st.Edge.A != 0 {
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(st.Width))), r.flat(st.Edge))
	}
	if !chosen {
		return
	}
	if st.Round {
		dot := gtx.Dp(unit.Dp(float32(st.Dot)))
		c := rect.Min.Add(rect.Size().Div(2))
		in := image.Rect(c.X-dot/2, c.Y-dot/2, c.X-dot/2+dot, c.Y-dot/2+dot)
		paint.FillShape(gtx.Ops, r.flat(st.Mark), clip.Ellipse(in).Op(gtx.Ops))
		return
	}
	if path, box, ok := r.iconPath("check", nil); ok {
		t := op.Offset(rect.Min).Push(gtx.Ops)
		drawIcon(gtx, path, box, rect.Dx(), st.Mark)
		t.Pop()
	}
}

// choiceChips draws the options that the filter keeps as chips in rows
// that wrap at the width (choice.chips.shape "outlined") [A2UI's guide:
// "a horizontal wrapping row of chips"]. A chosen chip has the theme's
// check icon before its label.
func (r *renderer) choiceChips(gtx layout.Context, seq uint64, n *uiview.Node, filter string, cursor int) layout.Dimensions {
	th := r.f.th
	width := gtx.Constraints.Max.X
	x, y, rowH := 0, 0, 0
	for i, o := range n.Options {
		if !uiview.FilterShows(n, i, filter) {
			continue
		}
		st := th.Chip(o.Chosen)
		gap := gtx.Dp(unit.Dp(float32(st.Gap)))
		pad := gtx.Dp(unit.Dp(float32(st.Pad)))
		h := gtx.Dp(unit.Dp(float32(st.H)))
		icon := 0
		if o.Chosen {
			icon = gtx.Dp(unit.Dp(float32(st.Icon)))
		}
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max.X = max(width-2*pad-icon, 0)
		m := op.Record(gtx.Ops)
		ld := r.plainLabel(g, o.Label, "body", st.Text)
		label := m.Stop()
		inner := icon + ld.Size.X
		if icon > 0 && ld.Size.X > 0 {
			inner += pad / 2
		}
		w := min(2*pad+inner, width)
		ch := max(h, ld.Size.Y)
		if x > 0 && x+w > width {
			x, y, rowH = 0, y+rowH+gap, 0
		}
		ck := choiceKey{nodeKey{seq, n.Key}, i}
		c := r.choiceClicked(gtx, seq, n, ck)
		t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rect := image.Rectangle{Max: image.Pt(w, ch)}
			rr := min(gtx.Dp(unit.Dp(float32(st.Radius))), ch/2)
			if st.Fill.A != 0 {
				paint.FillShape(gtx.Ops, r.flat(st.Fill), clip.UniformRRect(rect, rr).Op(gtx.Ops))
			}
			if st.Edge.A != 0 {
				edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(st.Width))), r.flat(st.Edge))
			}
			if icon > 0 {
				if path, box, ok := r.iconPath("check", nil); ok {
					it := op.Offset(image.Pt(pad, (ch-icon)/2)).Push(gtx.Ops)
					drawIcon(gtx, path, box, icon, st.Text)
					it.Pop()
				}
			}
			lt := op.Offset(image.Pt(pad+inner-ld.Size.X, (ch-ld.Size.Y)/2)).Push(gtx.Ops)
			label.Add(gtx.Ops)
			lt.Pop()
			return layout.Dimensions{Size: rect.Max}
		})
		if i == cursor {
			r.selectionRing(gtx, image.Rectangle{Max: image.Pt(w, ch)}, st.Radius)
		}
		t.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedChoice, key: ck.node, source: n.ID, item: i,
				rect: image.Rect(x, y, x+w, y+ch)})
		}
		x += w + gap
		rowH = max(rowH, ch)
	}
	return layout.Dimensions{Size: image.Pt(width, y+rowH)}
}

// choiceClicked is the Clickable of the option k of the picker n, after
// it chose the option for each click.
func (r *renderer) choiceClicked(gtx layout.Context, seq uint64, n *uiview.Node, k choiceKey) *widget.Clickable {
	c := r.wd.choiceClick(k)
	for c.Clicked(gtx) {
		r.hit = true
		r.wd.choose(seq, n, k.item)
	}
	if c.Pressed() {
		r.hit = true
	}
	return c
}

// choose chooses the option i of the ChoicePicker n of the surface seq,
// from the values that the window's copy holds now (view.Choose), so
// that two presses in one frame give two changes. A picker with no path,
// whose value is a literal or a call, does not change: the user cannot
// edit it (ui.md §7).
func (d *uiWidgets) choose(seq uint64, n *uiview.Node, i int) {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface choice id=%d source=%s: no path to write", seq, a2ui.LogID(n.ID))
		return
	}
	var now []string
	if v, ok := a2ui.Lookup(d.drawnSurface(seq).Data, n.Path); ok && v.Kind == a2ui.Array {
		for _, e := range v.A {
			if e.Kind == a2ui.String {
				now = append(now, e.S)
			}
		}
	}
	chosen := uiview.Choose(n, now, i)
	if err := st.SetChoices(n.Path, chosen, uiview.OptionValues(n)); err != nil {
		uilogf("surface choice id=%d source=%s: %v", seq, a2ui.LogID(n.ID), err)
		return
	}
	keylogf("surface choice id=%d source=%s item=%d chosen=%d", seq, a2ui.LogID(n.ID), i, len(chosen))
}

// filterText adds text to the filter of the selected ChoicePicker n of
// the surface seq, and puts the selection in the filter, as the APG
// combobox's list gives the focus back to its text box when the user
// types [WAI-ARIA APG, Combobox pattern: "returns the focus to the
// combobox ... and types the character"]. key says that the text comes
// from a key: then a lone space, the text of the Space key, is dropped
// while the selection is on an option, because Space chose the option
// there (view.Select); in the filter it is a character. A paste keeps
// its spaces. Text past MaxFilter, and control characters, are
// dropped.
func (d *uiWidgets) filterText(seq uint64, n *uiview.Node, text string, key bool) {
	if key && text == " " && d.sel[seq].Item != uiview.FilterItem {
		return
	}
	d.toFilter(seq, n)
	k := nodeKey{seq, n.Key}
	f := d.filters[k]
	for _, c := range text {
		if unicode.IsControl(c) || len(f)+utf8.RuneLen(c) > MaxFilter {
			continue
		}
		f += string(c)
	}
	d.filters[k] = f
}

// filterBackspace takes the last character out of the filter of the
// ChoicePicker n of the surface seq, and puts the selection in the
// filter [WAI-ARIA APG, Combobox pattern: Backspace "returns focus to
// the combobox and deletes the character"].
func (d *uiWidgets) filterBackspace(seq uint64, n *uiview.Node) {
	d.toFilter(seq, n)
	k := nodeKey{seq, n.Key}
	f := d.filters[k]
	_, size := utf8.DecodeLastRuneInString(f)
	d.filters[k] = f[:len(f)-size]
}

// toFilter puts the selection of the surface seq in the filter of the
// ChoicePicker n (view.FilterItem).
func (d *uiWidgets) toFilter(seq uint64, n *uiview.Node) {
	d.setSelection(seq, d.parts(seq), uiview.On(n))
}
