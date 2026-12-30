package main

import (
	"image"
	"image/color"
	"strconv"
	"time"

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
	"github.com/danielbodart/mosey/internal/ui/datetime"
)

// A DateTimeInput (stage 3 step 12 of docs/plans/base-catalog-and-themes.md):
// "a strict typed field (YYYY-MM-DD, HH:MM), and a day grid inside the
// surface, not a popover". internal/gui/view holds its arithmetic
// (datetime.go there); this file draws it and acts on it. The draft that
// the user enters lives in the window's copy of the data model
// (fieldedit.EditDate), so the owner's write drops it as it drops a
// TextField's text. It draws from the theme's control.date.* tokens
// (theme.Date), so a native look is a theme.

// The items of a DateTimeInput's Clickables and placedAt (choiceKey,
// placedAt.item): a day of the grid is its own number, 1 to 31.
const (
	datePrev    = -1
	dateNext    = -2
	dateSegment = 100 // and up: a segment of the field, by its index
)

// today is now in the window's time zone (userenv.Host.Zone), for a
// DateTimeInput's grid and its empty segments. A nil zone is UTC.
func (d *uiWidgets) today() uiview.Today {
	zone := d.zone
	if zone == nil {
		zone = time.UTC
	}
	t := time.Now().In(zone)
	return uiview.Today{Year: t.Year(), Month: int(t.Month()), Day: t.Day(), Hour: t.Hour(), Minute: t.Minute()}
}

// dateDraft is the draft of the DateTimeInput n of the surface seq, and
// whether it is the user's: what the window's copy keeps, else the
// parts of its value.
func (d *uiWidgets) dateDraft(seq uint64, n *uiview.Node) (uiview.Draft, bool) {
	if st, ok := d.edits[seq]; ok && n.Path != nil {
		if b, ok := st.Text(n.Path); ok {
			return uiview.DraftOf(n, b, true), true
		}
	}
	return uiview.DraftOf(n, nil, false), false
}

// dateShown is the text that the DateTimeInput n shows, and whether it
// has the error edge (view.DateShown).
func (d *uiWidgets) dateShown(seq uint64, n *uiview.Node) (string, bool) {
	dr, drafted := d.dateDraft(seq, n)
	return uiview.DateShown(n, dr, drafted)
}

// setDate makes dr the draft of the DateTimeInput n of the surface seq,
// writes its value to the window's copy when it is whole and in range,
// or "" when it is empty (view.DateWrite), and puts the cursor at the
// segment at when n is selected. A DateTimeInput with no path, whose
// value is a literal or a call, does not change: the user cannot edit it
// (ui.md §7). The key log says what the field shows, and whether it
// wrote.
func (d *uiWidgets) setDate(seq uint64, n *uiview.Node, dr uiview.Draft, at int) {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface date id=%d source=%s: no path to write", seq, a2ui.LogID(n.ID))
		return
	}
	value, write := uiview.DateWrite(n, dr)
	if err := st.EditDate(n.Path, dr.Bytes(n), value, write); err != nil {
		uilogf("surface date id=%d source=%s: %v", seq, a2ui.LogID(n.ID), err)
		return
	}
	if s := d.sel[seq]; s.Set && s.Key == n.Key && s.Item != at {
		s.Item = at
		d.setSelection(seq, d.parts(seq), s)
	}
	shown, _ := uiview.DateShown(n, dr, true)
	keylogf("surface date id=%d source=%s shown=%q written=%t", seq, a2ui.LogID(n.ID), shown, write)
}

// cursor is the segment under the cursor of the DateTimeInput n of the
// surface seq: the selection's item when the selection is on n, else 0.
func (d *uiWidgets) cursor(seq uint64, n *uiview.Node) int {
	if s := d.sel[seq]; s.Set && s.Key == n.Key {
		return min(max(s.Item, 0), max(len(uiview.Segments(n))-1, 0))
	}
	return 0
}

// dateText types text into the selected DateTimeInput n of the surface
// seq, a character at a time from the cursor (view.DateType). A
// character that the field refuses is dropped, and the log says so, as a
// TextField's refused text.
func (d *uiWidgets) dateText(seq uint64, n *uiview.Node, text string) {
	dr, _ := d.dateDraft(seq, n)
	at := d.cursor(seq, n)
	refused := false
	for i := 0; i < len(text); i++ {
		var ok bool
		if dr, at, ok = uiview.DateType(n, dr, at, text[i]); !ok {
			refused = true
		}
	}
	if refused {
		uilogf("surface date id=%d: text refused", seq)
	}
	d.setDate(seq, n, dr, at)
}

// datePaste puts a pasted value b in the DateTimeInput n of the surface
// seq: a date, a time or a date-time that datetime.Parse reads, whose
// parts the field has. Any other text is refused whole.
func (d *uiWidgets) datePaste(seq uint64, n *uiview.Node, b []byte) {
	v := *n
	v.Value = string(b)
	if !datetime.Valid(v.Value) {
		uilogf("surface date id=%d: paste refused", seq)
		return
	}
	d.setDate(seq, n, uiview.DraftOf(&v, nil, false), d.cursor(seq, n))
}

// dateErase is Backspace in the selected DateTimeInput n (view.DateErase).
func (d *uiWidgets) dateErase(seq uint64, n *uiview.Node) {
	dr, _ := d.dateDraft(seq, n)
	dr, at := uiview.DateErase(n, dr, d.cursor(seq, n))
	d.setDate(seq, n, dr, at)
}

// spinDate moves the segment i of the DateTimeInput n up or down by one:
// ArrowUp and ArrowDown (view.DateSpin). A held key moves it at each
// repeat, as a held arrow moves a Slider.
func (d *uiWidgets) spinDate(seq uint64, n *uiview.Node, i, by int) {
	dr, _ := d.dateDraft(seq, n)
	d.setDate(seq, n, uiview.DateSpin(n, dr, i, by, d.today()), i)
}

// shiftMonth moves the month that the grid of the DateTimeInput n shows
// by months, with the date (view.DateShift): a press of an arrow.
func (d *uiWidgets) shiftMonth(seq uint64, n *uiview.Node, months int) {
	dr, _ := d.dateDraft(seq, n)
	d.setDate(seq, n, uiview.DateShift(n, dr, months, d.today()), d.cursor(seq, n))
}

// pickDay makes the day of the month that the grid of the DateTimeInput
// n shows its date (view.DatePick): a press of a day. A day out of the
// range takes no press.
func (d *uiWidgets) pickDay(seq uint64, n *uiview.Node, day int) {
	dr, _ := d.dateDraft(seq, n)
	y, m := uiview.DateMonth(dr, d.today())
	if day < 1 || day > datetime.DaysIn(y, m) || !uiview.DateAllowed(n, y, m, day) {
		return
	}
	d.setDate(seq, n, uiview.DatePick(n, dr, y, m, day), d.cursor(seq, n))
}

// dateClick is the Clickable of the item i of the DateTimeInput k, made
// at its first frame.
func (d *uiWidgets) dateClick(k nodeKey, i int) *widget.Clickable {
	d.used[k] = true
	ck := choiceKey{k, i}
	c, ok := d.dateClicks[ck]
	if !ok {
		c = new(widget.Clickable)
		d.dateClicks[ck] = c
	}
	return c
}

// dateTime draws a DateTimeInput: its label, then its field of segments,
// then, when it has a date, the row of its month with an arrow at each
// side, the names of the days and the grid of the month's days. A click
// on a segment selects the field there; a click on a day or an arrow is
// a press for the focus, as on a Button (ui.md §12).
func (r *renderer) dateTime(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	segs := uiview.Segments(n)
	for i := range segs {
		for c := d.dateClick(k, dateSegment+i); c.Clicked(gtx); {
			// A click on a segment selects the field with the cursor
			// there, as a click on a TextField selects it, and goes
			// into it in a List's row (B35).
			d.setSelection(seq, d.parts(seq), uiview.Into(n, i))
		}
	}
	for _, it := range []int{datePrev, dateNext} {
		c := d.dateClick(k, it)
		for c.Clicked(gtx) {
			r.hit = true
			d.shiftMonth(seq, n, monthStep(it))
		}
		if c.Pressed() {
			r.hit = true
		}
	}
	for day := 1; day <= 31; day++ {
		c := d.dateClick(k, day)
		for c.Clicked(gtx) {
			r.hit = true
			d.pickDay(seq, n, day)
		}
		if c.Pressed() {
			r.hit = true
		}
	}
	th := r.f.th
	st := th.Date()
	dr, drafted := d.dateDraft(seq, n)
	shown, invalid := uiview.DateShown(n, dr, drafted)
	invalid = invalid || n.Invalid // a failed check has the error edge too
	raw := !drafted && n.Value != "" && !datetime.Valid(n.Value)
	// selected says that the field has the keys; onRow that it is
	// selected on its List's row only, with the row's tint (B35).
	selected := seq != 0 && d.typing(seq, n.Key)
	onRow := seq != 0 && d.selected(seq, n.Key) && !selected
	cur := d.cursor(seq, n)
	today := d.today()
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		// The field takes the width of its place, as a TextField does.
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		width := gtx.Constraints.Max.X
		gap := gtx.Dp(unit.Dp(float32(st.Gap)))
		y := 0
		g := gtx
		g.Constraints.Min = image.Point{}
		if n.Text != "" {
			y = r.plainLabel(g, n.Text, "body", th.TextColour("body", r.on)).Size.Y + gap
		}
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		from := len(r.placed)
		fd := r.dateField(gtx, seq, n, segs, dr, shown, raw, invalid, selected, onRow, cur)
		t.Pop()
		r.moved(from, image.Pt(0, y))
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedField, key: k, source: n.ID, rect: image.Rect(0, y, fd.X, y+fd.Y)})
		}
		y += fd.Y
		if n.HasDate {
			y += gap
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			from := len(r.placed)
			gd := r.dateGrid(gtx, seq, n, dr, today, st)
			t.Pop()
			r.moved(from, image.Pt(0, y))
			y += gd.Y
		}
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, y))}
	})
}

// dateField draws a DateTimeInput's field: its segments, each in the
// body's colour, or as its letters in the caption's when it is empty,
// with the selection's tint behind the segment under the cursor while
// the field has the keys, or the row's tint behind the whole field while
// it is selected on its List's row only (onRow, B35). A value from the owner that is no date shows
// as it is (raw). The edge, the focus ring and the error edge are a
// TextField's (ui.md §7.2).
func (r *renderer) dateField(gtx layout.Context, seq uint64, n *uiview.Node, segs []uiview.Segment, dr uiview.Draft,
	shown string, raw, invalid, selected, onRow bool, cur int) image.Point {
	k := nodeKey{seq, n.Key}
	th := r.f.th
	st := th.Date()
	side, top := padding(th.Pad, th.FieldPad)
	sx, ty := gtx.Dp(side), gtx.Dp(top)
	ts := th.Text("body")
	f := r.face(roleUI)
	f.Weight = font.Weight(ts.Weight - 400)
	size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
	line := int(float64(gtx.Sp(size)) * th.LineHeight)
	width := gtx.Constraints.Max.X
	sz := image.Pt(width, line+2*ty)
	rect := image.Rectangle{Max: sz}
	rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
	label := func(s string, c color.NRGBA) layout.Dimensions {
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(max(width-2*sx, 0), line)}
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: c}.Add(gtx.Ops)
		material := m.Stop()
		return widget.Label{MaxLines: 1}.Layout(g, r.shaper, f, size, s, material)
	}
	if onRow {
		paint.FillShape(gtx.Ops, r.flat(th.Tint()), clip.UniformRRect(rect, rr).Op(gtx.Ops))
	}
	edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(th.Outline))
	x := sx
	if raw {
		t := op.Offset(image.Pt(x, ty)).Push(gtx.Ops)
		label(shown, th.TextColour("body", nil))
		t.Pop()
		if selected {
			// A value that is no date has no parts: the focus is the
			// field.
			r.focusPart(seq, n, rect)
		}
	}
	for i, s := range segs {
		if raw {
			break
		}
		if i > 0 {
			m := op.Record(gtx.Ops)
			ld := label(uiview.DateSep(s), th.TextColour("body", nil))
			call := m.Stop()
			t := op.Offset(image.Pt(x, ty)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			t.Pop()
			x += ld.Size.X
		}
		colour := th.TextColour("body", nil)
		if uiview.DateHolder(dr, s) {
			colour = th.TextColour("caption", nil)
		}
		m := op.Record(gtx.Ops)
		ld := label(uiview.SegmentText(dr, s), colour)
		call := m.Stop()
		at := image.Rect(x, ty, x+ld.Size.X, ty+line)
		if selected && i == cur {
			paint.FillShape(gtx.Ops, st.Segment, clip.Rect(at).Op())
			// The focus is the part under the cursor, in the height of
			// the field, whose edge has the ring (B33).
			r.focusPart(seq, n, image.Rect(at.Min.X, 0, at.Max.X, sz.Y))
		}
		c := r.wd.dateClick(k, dateSegment+i)
		t := op.Offset(at.Min).Push(gtx.Ops)
		g := gtx
		g.Constraints = layout.Exact(at.Size())
		c.Layout(g, func(gtx layout.Context) layout.Dimensions {
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: at.Size()}
		})
		t.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedSegment, key: k, source: n.ID, item: i, rect: at})
		}
		x += ld.Size.X
	}
	ring := 0
	if selected {
		ring = gtx.Dp(unit.Dp(float32(th.Ring)))
		edgeLine(gtx, rect, rr, ring, th.Focus)
	}
	if invalid {
		// A value that the field does not write: an edge of the error
		// colour inside the focus ring, as a number TextField's.
		edgeLine(gtx, rect.Inset(ring), max(rr-ring, 0), gtx.Dp(unit.Dp(float32(th.FieldErrorEdge))), th.Error)
	}
	return sz
}

// dateGrid draws the grid of a DateTimeInput with a date: the row of the
// month that it shows, with an arrow at each side, the names of the days
// from Monday, and the days in rows of a week. The chosen day has a
// circle of the chosen colour, today a ring, and a day out of the range
// is dim and takes no press. The grid is 7 cells wide, each
// control.date.cell, or less when the place is narrower.
func (r *renderer) dateGrid(gtx layout.Context, seq uint64, n *uiview.Node, dr uiview.Draft, today uiview.Today, st theme.DateStyle) image.Point {
	k := nodeKey{seq, n.Key}
	th := r.f.th
	cell := min(gtx.Dp(unit.Dp(float32(st.Cell))), gtx.Constraints.Max.X/7)
	if cell <= 0 {
		return image.Point{}
	}
	w := 7 * cell
	y0, m0 := uiview.DateMonth(dr, today)
	centred := func(at image.Rectangle, s, v string, c color.NRGBA) {
		g := gtx
		g.Constraints = layout.Constraints{Max: at.Size()}
		m := op.Record(gtx.Ops)
		ld := r.plainLabel(g, s, v, c)
		call := m.Stop()
		t := op.Offset(at.Min.Add(image.Pt((at.Dx()-ld.Size.X)/2, (at.Dy()-ld.Size.Y)/2))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
	}
	press := func(it int, at image.Rectangle, kind placedKind, draw func(gtx layout.Context)) {
		c := r.wd.dateClick(k, it)
		t := op.Offset(at.Min).Push(gtx.Ops)
		g := gtx
		g.Constraints = layout.Exact(at.Size())
		c.Layout(g, func(gtx layout.Context) layout.Dimensions {
			draw(gtx)
			return layout.Dimensions{Size: at.Size()}
		})
		t.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: kind, key: k, source: n.ID, item: it, rect: at})
		}
	}
	// The row of the month.
	icon := cell / 2
	for _, a := range []struct {
		it   int
		name string
		x    int
	}{{datePrev, "arrowBack", 0}, {dateNext, "arrowForward", w - cell}} {
		press(a.it, image.Rect(a.x, 0, a.x+cell, cell), placedMonth, func(gtx layout.Context) {
			if path, box, ok := r.iconPath(a.name, nil); ok {
				t := op.Offset(image.Pt((cell-icon)/2, (cell-icon)/2)).Push(gtx.Ops)
				drawIcon(gtx, path, box, icon, th.TextColour("body", nil))
				t.Pop()
			}
		})
	}
	centred(image.Rect(cell, 0, w-cell, cell), uiview.MonthNames[m0-1]+" "+strconv.Itoa(y0), "body", th.TextColour("body", nil))
	for i, s := range uiview.DayNames {
		centred(image.Rect(i*cell, cell, (i+1)*cell, 2*cell), s, "caption", th.TextColour("caption", nil))
	}
	first := datetime.Weekday(y0, m0, 1)
	days := datetime.DaysIn(y0, m0)
	top := 2 * cell
	for day := 1; day <= days; day++ {
		i := first + day - 1
		at := image.Rect(i%7*cell, top+i/7*cell, i%7*cell+cell, top+i/7*cell+cell)
		allowed := uiview.DateAllowed(n, y0, m0, day)
		chosen := uiview.DateChosen(dr, y0, m0, day)
		isToday := today.Year == y0 && today.Month == m0 && today.Day == day
		draw := func(gtx layout.Context) {
			circle := image.Rectangle{Max: at.Size()}
			text := st.Text
			switch {
			case !allowed:
				text = st.Disabled
			case chosen:
				paint.FillShape(gtx.Ops, r.flat(st.Chosen), clip.Ellipse(circle).Op(gtx.Ops))
				text = st.OnChosen
			}
			if isToday && !chosen {
				edgeLine(gtx, circle, cell/2, max(gtx.Dp(unit.Dp(float32(st.Width))), 1), r.flat(st.Today))
			}
			centred(circle, strconv.Itoa(day), "body", text)
		}
		if !allowed {
			// A day out of the range takes no press: it draws, and no
			// Clickable is under it.
			t := op.Offset(at.Min).Push(gtx.Ops)
			draw(gtx)
			t.Pop()
			continue
		}
		press(day, at, placedDay, draw)
	}
	rows := (first + days + 6) / 7
	return image.Pt(w, top+rows*cell)
}

// monthStep is the months that the arrow it moves the grid by.
func monthStep(it int) int {
	if it == datePrev {
		return -1
	}
	return 1
}
