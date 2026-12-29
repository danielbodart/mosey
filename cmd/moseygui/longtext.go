package main

import (
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	uiview "github.com/danielbodart/mosey/internal/gui/view"
)

// A TextField's variant longText (ui.md §7, §4.1 of
// docs/plans/base-catalog-and-themes.md): a box of several lines, whose
// text wraps at the box's width with the shaper. Its text is the
// window's copy's, in a secret.Entry of up to secret.MaxLongText bytes
// beside fieldedit, as a one-line field's is, so that the driver's keys,
// the key log and the wipe take the same path as for every field. The
// user types at the end of the text, as in a one-line field: Enter adds a
// line (fieldKey), Ctrl+Enter goes on to mosey_keys, and Tab moves to the
// next stop (view.Select). There is no IME composition in it in v1.

// longScroll is the scroll of a longText field whose text is higher than
// the room that its place gives: off is how far down the text shows, in
// pixels. The text scrolls to its end, where the user types, when the
// user typed in it (typed, which fields.go sets) and when the selection
// comes to it (selected is whether it had the selection in the last
// frame), and else stays, as a ChoicePicker's options scroll to the
// option only when the keys move it (choiceScroll). step is a line's
// height, the driver's wheel notch.
type longScroll struct {
	scroll   gesture.Scroll
	off      int
	typed    bool
	selected bool
	step     int
}

// longScrollOf is the scroll of the longText field k, made at its first
// frame.
func (d *uiWidgets) longScrollOf(k nodeKey) *longScroll {
	d.used[k] = true
	sc, ok := d.longScrolls[k]
	if !ok {
		sc = &longScroll{}
		d.longScrolls[k] = sc
	}
	return sc
}

// scrollLong turns the wheel steps notches on the longText field k, a
// line for each notch: the driver's scroll. It says whether the field's
// text scrolls at all.
func (d *uiWidgets) scrollLong(k nodeKey, steps int) bool {
	sc, ok := d.longScrolls[k]
	if !ok || sc.step <= 0 {
		return false
	}
	// The next frame holds off to the text's height.
	sc.off = max(sc.off+steps*sc.step, 0)
	return true
}

// longTextField draws a longText TextField: a box the width of its place
// with its text in lines that wrap, or its label while it is empty. The
// box is at least control.field.long.lines lines high, and grows with its
// text up to the room that its place gives. A text higher than that
// shows in the room and scrolls: with the wheel, and to its end, where
// the user types, when the user types and when the selection comes to
// it, so that what the user types stays in view. A click selects it, as
// on a one-line field (textField).
func (r *renderer) longTextField(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	c, ok := d.clicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.clicks[k] = c
	}
	for c.Clicked(gtx) {
		d.selectField(seq, n)
	}
	sc := d.longScrollOf(k)
	th := r.f.th
	shown, colour := n.Value, th.TextColour("body", nil)
	if shown == "" {
		shown, colour = n.Text, th.TextColour("caption", nil)
	}
	selected := seq != 0 && d.selected(seq, n.Key)
	side, top := padding(th.Pad, th.FieldPad)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		sx, ty := gtx.Dp(side), gtx.Dp(top)
		ts := th.Text("body")
		f := r.face(roleUI)
		f.Weight = font.Weight(ts.Weight - 400)
		size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
		line := int(float64(gtx.Sp(size)) * th.LineHeight)
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			// The text at the box's width, with no bound on its height.
			g := gtx
			g.Constraints = layout.Constraints{Max: image.Pt(max(gtx.Constraints.Max.X-2*sx, 0), unbounded)}
			m := op.Record(gtx.Ops)
			cm := op.Record(gtx.Ops)
			paint.ColorOp{Color: colour}.Add(gtx.Ops)
			material := cm.Stop()
			ld := widget.Label{}.Layout(g, r.shaper, f, size, longShown(shown, int(th.FieldTabSize)), material)
			text := m.Stop()
			height := max(ld.Size.Y, line)
			// The box: at least its lines, at most the room.
			least := int(th.FieldLongLines)*line + 2*ty
			want := max(height+2*ty, least)
			box := gtx.Constraints.Constrain(image.Pt(gtx.Constraints.Max.X, want))
			inner := max(box.Y-2*ty, 0)
			toEnd := sc.typed || selected && !sc.selected
			sc.typed, sc.selected = false, selected
			rect := image.Rectangle{Max: box}
			rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
			edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(th.Outline))
			if selected {
				edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Ring))), th.Focus)
			}
			// Only a text that scrolls takes the driver's wheel, so that
			// a List under a field that fits still scrolls.
			sc.step = 0
			if height <= inner {
				sc.off = 0
			} else {
				sc.step = line
				sc.off += sc.scroll.Update(gtx.Metric, gtx.Source, gtx.Now, gesture.Vertical,
					pointer.ScrollRange{}, pointer.ScrollRange{Min: -sc.off, Max: max(height-inner-sc.off, 0)})
				if toEnd {
					// The end of the text, where the user types.
					sc.off = height - inner
				}
				sc.off = min(max(sc.off, 0), height-inner)
			}
			if selected {
				// The focus is the line of the caret, at the end of the
				// text, down to the box's edge below it (B33). An empty
				// field's caret is on its first line.
				at := ty
				if n.Value != "" {
					at = max(ty+height-line-sc.off, 0)
				}
				r.focusPart(seq, n, image.Rect(0, at, box.X, min(at+line+ty, box.Y)))
			}
			t := op.Offset(image.Pt(sx, ty)).Push(gtx.Ops)
			area := clip.Rect{Max: image.Pt(max(box.X-2*sx, 0), inner)}.Push(gtx.Ops)
			if height > inner {
				sc.scroll.Add(gtx.Ops)
			}
			o := op.Offset(image.Pt(0, -sc.off)).Push(gtx.Ops)
			text.Add(gtx.Ops)
			o.Pop()
			area.Pop()
			t.Pop()
			return layout.Dimensions{Size: box}
		})
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedField, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
		}
		return dims
	})
}

// longShown is the text of a longText field as it draws: a tab as the
// spaces up to the next stop, every stop characters (the theme's
// control.field.tab-size, as CSS's tab-size), since the shaper draws no
// tab [D: Claude, 2026-12-29]. The field's text, and so the value, keeps
// the tab.
func longShown(s string, stop int) string {
	stop = max(stop, 1)
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, c := range s {
		switch c {
		case '\t':
			pad := stop - col%stop
			b.WriteString(strings.Repeat(" ", pad))
			col += pad
		case '\n':
			b.WriteRune(c)
			col = 0
		default:
			b.WriteRune(c)
			col++
		}
	}
	return b.String()
}
