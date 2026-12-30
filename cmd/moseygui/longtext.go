package main

import (
	"image"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/caret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
)

// A TextField's variant longText (ui.md §7, §4.1 of
// docs/plans/base-catalog-and-themes.md): a box of several lines, whose
// text wraps at the box's width with the shaper. Its text is the
// window's copy's, in a secret.Entry of up to secret.MaxLongText bytes
// beside fieldedit, as a one-line field's is, so that the driver's keys,
// the key log and the wipe take the same path as for every field. It has
// a caret and a selection as a one-line field has (B34, caret.go), and
// moves by its drawn lines too: Enter adds a line (textKey), Ctrl+Enter
// goes on to mosey_keys, and Tab moves to the next stop (view.Select).
// There is no IME composition in it in v1.

// longScroll is the scroll of a longText field whose text is higher than
// the room that its place gives: off is how far down the text shows, in
// pixels. The text scrolls to the caret when the user moved it or edited
// the text (fieldCaret.reveal) and when the selection comes to the
// field (selected is whether it had the selection in the last frame),
// and else stays, as a ChoicePicker's options scroll to the option only
// when the keys move it (choiceScroll). step is a line's height, the
// driver's wheel notch.
type longScroll struct {
	scroll   gesture.Scroll
	off      int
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
// shows in the room and scrolls: with the wheel, and to the caret when
// the user moves it or edits, and when the selection comes to the field,
// so that the caret stays in view. A click selects it and puts its caret
// there, as on a one-line field (textField).
func (r *renderer) longTextField(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	fc := d.caretOf(k)
	sc := d.longScrollOf(k)
	th := r.f.th
	shown, colour := n.Value, th.TextColour("body", nil)
	if shown == "" {
		shown, colour = emptyText(n), th.FieldPlaceholder
	}
	// selected says that the field has the keys: its ring and its
	// caret show. onRow says that it is selected on its List's row only,
	// so it takes the row's tint (B35).
	selected := seq != 0 && d.typing(seq, n.Key)
	onRow := seq != 0 && d.selected(seq, n.Key) && !selected
	side, top := padding(th.Pad, th.FieldPad)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		sx, ty := gtx.Dp(side), gtx.Dp(top)
		ts := th.Text("body")
		f := r.face(roleUI)
		f.Weight = font.Weight(ts.Weight - 400)
		size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
		line := int(float64(gtx.Sp(size)) * th.LineHeight)
		// The text at the box's width, with no bound on its height.
		width := max(gtx.Constraints.Max.X-2*sx, 0)
		cm := op.Record(gtx.Ops)
		paint.ColorOp{Color: colour}.Add(gtx.Ops)
		material := cm.Stop()
		stop := int(th.FieldTabSize)
		drawn, smap := caret.Tabs(shown, stop)
		t := r.shapeText(gtx, f, size, drawn, width, material)
		runes := 0
		if n.Value != "" {
			runes = utf8.RuneCountInString(n.Value)
		} else {
			// The placeholder or the label is no text of the field: the
			// caret is at the field's start.
			smap = caret.Shown{}
		}
		height := max(t.size.Y, line)
		// The box: at least its lines, at most the room.
		least := int(th.FieldLongLines)*line + 2*ty
		want := max(height+2*ty, least)
		box := gtx.Constraints.Constrain(image.Pt(gtx.Constraints.Max.X, want))
		inner := max(box.Y-2*ty, 0)
		anchor, at := d.caretAt(seq, n, runes)
		cw := r.caretWidth(line)
		car := t.ix.Caret(smap.ToShown(at), cw)
		toCaret := fc.reveal || selected && !sc.selected
		fc.reveal, sc.selected = false, selected
		rect := image.Rectangle{Max: box}
		rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
		if onRow {
			paint.FillShape(gtx.Ops, r.flat(th.Tint()), clip.UniformRRect(rect, rr).Op(gtx.Ops))
		}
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
			if toCaret {
				// The least scroll that shows the caret's line.
				sc.off = min(sc.off, car.Min.Y)
				sc.off = max(sc.off, car.Max.Y-inner)
			}
			sc.off = min(max(sc.off, 0), height-inner)
		}
		if selected {
			// The focus is the caret's line, down to the box's edge
			// below it (B33).
			at := min(max(ty+car.Min.Y-sc.off, 0), box.Y)
			r.focusPart(seq, n, image.Rect(0, at, box.X, min(at+line+ty, box.Y)))
		}
		origin := image.Pt(sx, ty-sc.off)
		fc.ix, fc.shown, fc.runes, fc.origin, fc.stop = t.ix, smap, runes, layout.FPt(origin), stop
		// A move by the drawn lines after an edit in the same frame lays
		// the text out again as this frame did (fieldCaret.index).
		sh, params := r.shaper, textParams(gtx, f, size, width)
		fc.relayout = func(s string) *caret.Index { return layoutText(sh, params, s, nil) }
		area := clip.Rect{Min: image.Pt(sx, ty), Max: image.Pt(sx+width, ty+inner)}.Push(gtx.Ops)
		if height > inner {
			sc.scroll.Add(gtx.Ops)
		}
		o := op.Offset(origin).Push(gtx.Ops)
		if selected {
			r.drawSelection(gtx, t.ix, smap.ToShown(anchor), smap.ToShown(at))
		}
		t.paint.Add(gtx.Ops)
		if selected {
			r.drawCaret(gtx, t.ix, smap.ToShown(at), cw)
		}
		o.Pop()
		area.Pop()
		r.fieldPointer(gtx, seq, n, fc, box)
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedField, key: k, source: n.ID, rect: image.Rectangle{Max: box}})
		}
		return layout.Dimensions{Size: box}
	})
}
