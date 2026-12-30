package main

import (
	"bytes"
	"image"
	"io"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"

	"github.com/danielbodart/mosey/internal/gui/caret"
	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The caret of a TextField (B34 of docs/plans/base-catalog-and-themes.md,
// ui.md §7): each field, of one line or longText, has a caret and a
// selection, which the keys, a click and a drag move. The text and the
// caret are the field's secret.Entry, in the window's copy of the data
// model (fieldedit); a move that edits nothing writes nothing there
// (fieldedit.Copy.Move). This file holds the renderer's part: where the
// characters drew in the last frame (caret.Index), so that a click, a
// drag and the moves by drawn lines find their place, and the scroll
// that keeps the caret in view.
//
// The real pointer and the driver's click and drag take the same path
// (fieldPress, fieldDrag), and so do the real keys and the driver's
// (fieldKey). No key's character is logged.

// fieldCaret is the renderer's state of one TextField's caret.
type fieldCaret struct {
	// ix is where the shown text's characters drew in the last frame,
	// and shown maps the field's text to it (a tab in a longText field
	// draws as spaces). runes is the number of the field's runes that ix
	// holds: a move by the drawn lines lays the text out again
	// (relayout) when an edit since the frame changed it.
	ix       *caret.Index
	shown    caret.Shown
	runes    int
	relayout func(s string) *caret.Index
	// stop is the tab stop that the last frame drew a longText field's
	// tabs with.
	stop int
	// origin is where the shown text's top left drew in the field's box:
	// the padding, less the scroll.
	origin f32.Point
	// goal is the x that ArrowUp and ArrowDown keep, from the first of
	// them; any other move or edit forgets it (goalSet).
	goal    float32
	goalSet bool
	// scroll is how far a field of one line shows its text from its
	// start, in pixels, to keep the caret in view.
	scroll int
	// reveal says that the caret moved or the text changed: the next
	// frame scrolls the text to the caret.
	reveal bool
	// click and drag take the field's presses and drags; dragging is
	// set from a press of one click to its release.
	click    gesture.Click
	drag     gesture.Drag
	dragging bool
}

// caretOf is the caret state of the field k, made at its first frame.
func (d *uiWidgets) caretOf(k nodeKey) *fieldCaret {
	d.used[k] = true
	fc, ok := d.carets[k]
	if !ok {
		fc = &fieldCaret{}
		d.carets[k] = fc
	}
	return fc
}

// caretAt is the anchor and the caret of the TextField n of the surface
// seq, as rune offsets of its text of runes characters. A field that
// the user neither edited nor moved in has its caret at the end of its
// text, as a desktop's field has it when it takes the focus.
func (d *uiWidgets) caretAt(seq uint64, n *uiview.Node, runes int) (anchor, at int) {
	if isDraft(n) {
		// A hex field and a name field keep their caret in their draft.
		if a, c, ok := d.draftCaret(seq, n, runes); ok {
			return min(a, runes), min(c, runes)
		}
		return runes, runes
	}
	if st, ok := d.edits[seq]; ok && n.Path != nil {
		if b, ok := st.Text(n.Path); ok {
			if a, c, ok := st.Caret(n.Path); ok {
				return min(caret.RuneOffset(b, a), runes), min(caret.RuneOffset(b, c), runes)
			}
		}
	}
	return runes, runes
}

// move runs f with the text of the TextField n of the surface seq for a
// move of its caret, which writes nothing to the data model
// (fieldedit.Copy.Move), and says whether the field has a path to hold
// it.
func (d *uiWidgets) move(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	if isDraft(n) {
		return d.moveDraft(seq, n, f)
	}
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		return false
	}
	st.Move(n.Path, n.Variant == "longText", n.Variant == "number", f)
	if fc, ok := d.carets[nodeKey{seq, n.Key}]; ok {
		fc.reveal = true
	}
	return true
}

// hit is the field's rune offset nearest the point p of the field's box.
func (fc *fieldCaret) hit(p f32.Point) int {
	if fc.ix == nil {
		return 0
	}
	p = p.Sub(fc.origin)
	return fc.shown.FromShown(fc.ix.At(p.X, p.Y))
}

// fieldPress is a press of the pointer at p in the box of the TextField
// n of the surface seq, the clicks'th of a quick run: it selects the
// field, so that the keys type into it, and a first click puts the
// caret at p, or with extend (Shift) moves the caret there and keeps the
// anchor; a second selects the word there, and a third the whole text,
// as a desktop's text field does. A field that is no stop, as in a List
// (ui.md §12), takes only the selection, as before B34.
func (d *uiWidgets) fieldPress(seq uint64, n *uiview.Node, p f32.Point, clicks int, extend bool) {
	d.selectField(seq, n)
	fc, ok := d.carets[nodeKey{seq, n.Key}]
	if !ok || !d.isStop(seq, n) {
		return
	}
	r := fc.hit(p)
	fc.goalSet, fc.dragging = false, clicks == 1
	d.move(seq, n, func(e *secret.Entry) {
		at := caret.ByteOffset(e.Bytes(), r)
		switch {
		case clicks == 2:
			e.SelectWord(at)
		case clicks >= 3:
			e.SelectAll()
		default:
			e.SetCaret(at, extend)
		}
	})
	keylogf("surface field id=%d source=%s press clicks=%d", seq, a2ui.LogID(n.ID), clicks)
}

// fieldDrag moves the caret of the TextField n of the surface seq to the
// point p of its box, and keeps the anchor, while the press that put the
// caret is held: a drag selects the text that it passes.
func (d *uiWidgets) fieldDrag(seq uint64, n *uiview.Node, p f32.Point, release bool) {
	fc, ok := d.carets[nodeKey{seq, n.Key}]
	if !ok || !fc.dragging || !d.isStop(seq, n) {
		return
	}
	r := fc.hit(p)
	d.move(seq, n, func(e *secret.Entry) { e.SetCaret(caret.ByteOffset(e.Bytes(), r), true) })
	if release {
		fc.dragging = false
		keylogf("surface field id=%d source=%s drag", seq, a2ui.LogID(n.ID))
	}
}

// isStop says whether the TextField n of the surface seq is a stop of
// the keys (view.Parts): a row of a List too (B35). One that is not,
// such as a field under a hidden tab, takes no drag.
func (d *uiWidgets) isStop(seq uint64, n *uiview.Node) bool {
	_, _, ok := uiview.Find(d.parts(seq), uiview.On(n))
	return ok
}

// fieldPointer takes this frame's presses and drags of the TextField n
// of the surface seq, in its box of size, and adds its handlers there.
// It runs inside the field's box.
func (r *renderer) fieldPointer(gtx layout.Context, seq uint64, n *uiview.Node, fc *fieldCaret, size image.Point) {
	d := r.wd
	for {
		ev, ok := fc.click.Update(gtx.Source)
		if !ok {
			break
		}
		// The press also gives the surface the focus (renderer.surface),
		// so it sets no r.hit.
		if ev.Kind == gesture.KindPress && seq != 0 {
			d.fieldPress(seq, n, layout.FPt(ev.Position), ev.NumClicks, ev.Modifiers.WithoutLocks() == key.ModShift)
		}
	}
	for {
		ev, ok := fc.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		if (ev.Kind == pointer.Drag || ev.Kind == pointer.Release) && seq != 0 {
			d.fieldDrag(seq, n, ev.Position, ev.Kind == pointer.Release)
		}
	}
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	pointer.CursorText.Add(gtx.Ops)
	fc.click.Add(gtx.Ops)
	if seq != 0 && d.isStop(seq, n) {
		fc.drag.Add(gtx.Ops)
	}
	area.Pop()
}

// shaped is a text as the shaper laid it out: where its characters are,
// its size, and its paint.
type shaped struct {
	ix    *caret.Index
	size  image.Point
	paint op.CallOp
}

// shapeText lays s out at most maxWidth pixels wide, as widget.Label
// lays it out with no bound on its lines, and records its paint in
// material: one pass over the shaper's glyphs gives both the paint and
// the index (caret.Build), so that the caret is where the text draws.
// The paint of each line follows widget.Label's (gioui.org/widget/
// label.go, textIterator.paintGlyph): the line's outline from the
// shaper, offset to its first glyph's dot.
func (r *renderer) shapeText(gtx layout.Context, f font.Font, size unit.Sp, s string, maxWidth int, material op.CallOp) shaped {
	m := op.Record(gtx.Ops)
	ix := layoutText(r.shaper, textParams(gtx, f, size, maxWidth), s, func(line []text.Glyph) {
		r.paintLine(gtx, line, material)
	})
	call := m.Stop()
	var sz image.Point
	for l := range ix.Lines() {
		ln := ix.Line(l)
		sz.X = max(sz.X, int(math.Ceil(float64(ln.End))))
		sz.Y = max(sz.Y, ln.Bottom)
	}
	return shaped{ix: ix, size: sz, paint: call}
}

// textParams are the shaper's parameters for a field's text in f at
// size, at most maxWidth pixels wide.
func textParams(gtx layout.Context, f font.Font, size unit.Sp, maxWidth int) text.Parameters {
	return text.Parameters{Font: f, PxPerEm: fixed.I(gtx.Sp(size)), MaxWidth: max(maxWidth, 0), Locale: gtx.Locale}
}

// layoutText lays s out with sh and p, gives each line's glyphs to
// paint, if any, and is the index of its characters.
func layoutText(sh *text.Shaper, p text.Parameters, s string, paint func(line []text.Glyph)) *caret.Index {
	sh.LayoutString(p, s)
	var gs []caret.Glyph
	var line []text.Glyph
	for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
		gs = append(gs, caret.Glyph{
			X: fx(g.X), Advance: fx(g.Advance), Y: int(g.Y), Ascent: fx(g.Ascent), Descent: fx(g.Descent),
			Runes: int(g.Runes), LineBreak: g.Flags&text.FlagLineBreak != 0,
			ClusterBreak: g.Flags&text.FlagClusterBreak != 0, ParagraphBreak: g.Flags&text.FlagParagraphBreak != 0,
		})
		if paint == nil {
			continue
		}
		line = append(line, g)
		if g.Flags&text.FlagLineBreak != 0 {
			paint(line)
			line = line[:0]
		}
	}
	if paint != nil && len(line) > 0 {
		paint(line)
	}
	return caret.Build(gs)
}

// paintLine paints the glyphs of one line in material.
func (r *renderer) paintLine(gtx layout.Context, line []text.Glyph, material op.CallOp) {
	if len(line) == 0 {
		return
	}
	t := op.Affine(f32.AffineId().Offset(f32.Pt(fx(line[0].X), float32(line[0].Y)))).Push(gtx.Ops)
	outline := clip.Outline{Path: r.shaper.Shape(line)}.Op().Push(gtx.Ops)
	material.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	outline.Pop()
	if call := r.shaper.Bitmaps(line); call != (op.CallOp{}) {
		call.Add(gtx.Ops)
	}
	t.Pop()
}

// fx is a fixed-point length in pixels.
func fx(v fixed.Int26_6) float32 { return float32(v) / 64 }

// caretWidth is the caret's width in pixels for a line line pixels high
// (control.field.caret).
func (r *renderer) caretWidth(line int) int {
	return max(int(math.Round(r.f.th.FieldCaret*float64(line))), 1)
}

// drawSelection paints the selection from the shown rune offset a to b
// of t, in the text's own coordinates, with control.field.selection.
func (r *renderer) drawSelection(gtx layout.Context, ix *caret.Index, a, b int) {
	for _, rect := range ix.Rects(a, b) {
		paint.FillShape(gtx.Ops, r.f.th.FieldSelection, clip.Rect(rect).Op())
	}
}

// drawCaret paints the caret at the shown rune offset at of t, in the
// text's colour.
func (r *renderer) drawCaret(gtx layout.Context, ix *caret.Index, at, w int) {
	paint.FillShape(gtx.Ops, r.f.th.TextColour("body", nil), clip.Rect(ix.Caret(at, w)).Op())
}

// fieldLong says whether n is a longText field, whose keys move by its
// drawn lines.
func fieldLong(n *uiview.Node) bool { return n.Variant == "longText" }

// splitKey is the key k of the key grammar as its modifiers and its
// name (uilayout.KeyName gives them in the order Ctrl, Shift, Alt,
// Super).
func splitKey(k string) (ctrl, shift, other bool, name string) {
	name = k
	for {
		i := strings.IndexByte(name, '+')
		if i <= 0 || i == len(name)-1 {
			return
		}
		switch name[:i] {
		case "Ctrl":
			ctrl = true
		case "Shift":
			shift = true
		default:
			other = true
		}
		name = name[i+1:]
	}
}

// textKey does the caret's key k in the selected TextField n of the
// surface seq, and says whether the field takes it (B34):
//
//   - ArrowLeft and ArrowRight move a character, with Ctrl a word;
//     Home and End go to the start and the end of the drawn line, with
//     Ctrl of the text; ArrowUp and ArrowDown, in a longText field, go
//     to the drawn line above and below, at the same x. Shift with any
//     of them selects.
//   - Backspace and Delete remove the selection or the character before
//     or after the caret, with Ctrl the word.
//   - Ctrl+A selects all. Ctrl+C copies the selection and Ctrl+X cuts
//     it, but in an obscured field they do nothing (ui.md §5.6).
//     Ctrl+V pastes.
//   - Enter in a longText field adds a line.
//
// Any other key is not the field's: it goes on to the surface's
// mosey_keys (ui.md §12).
func (d *uiWidgets) textKey(seq uint64, n *uiview.Node, k string) bool {
	ctrl, shift, other, name := splitKey(k)
	if other {
		return false
	}
	long := fieldLong(n)
	fc := d.caretOf(nodeKey{seq, n.Key})
	keepGoal := false
	defer func() {
		if !keepGoal {
			fc.goalSet = false
		}
	}()
	moveBy := func(m secret.Move) bool {
		d.move(seq, n, func(e *secret.Entry) { e.Move(m, shift) })
		return true
	}
	// pick is a or b, by which: the move of a key without Ctrl or with
	// it, or of Home or End.
	pick := func(which bool, a, b secret.Move) secret.Move {
		if which {
			return b
		}
		return a
	}
	edit := func(f func(e *secret.Entry)) bool {
		d.edit(seq, n, f)
		return true
	}
	switch {
	case name == "ArrowLeft":
		return moveBy(pick(ctrl, secret.Left, secret.WordLeft))
	case name == "ArrowRight":
		return moveBy(pick(ctrl, secret.Right, secret.WordRight))
	case (name == "Home" || name == "End") && (ctrl || !long):
		return moveBy(pick(name == "End", secret.Start, secret.End))
	case (name == "Home" || name == "End") && long:
		d.move(seq, n, func(e *secret.Entry) { fc.lineEnd(e, name == "End", shift) })
		return true
	case (name == "ArrowUp" || name == "ArrowDown") && long && !ctrl:
		keepGoal = true
		d.move(seq, n, func(e *secret.Entry) { fc.vertical(e, name == "ArrowDown", shift) })
		return true
	case name == "Backspace" && !shift:
		if ctrl {
			return edit((*secret.Entry).DeleteWordBack)
		}
		return edit((*secret.Entry).Backspace)
	case name == "Delete" && !shift:
		if ctrl {
			return edit((*secret.Entry).DeleteWordForward)
		}
		return edit((*secret.Entry).Delete)
	case name == "Enter" && long && !ctrl && !shift:
		return edit(func(e *secret.Entry) {
			if !e.Insert("\n") {
				uilogf("surface field id=%d: text refused", seq)
			}
		})
	case ctrl && !shift && name == "A":
		d.move(seq, n, (*secret.Entry).SelectAll)
		return true
	case ctrl && !shift && (name == "C" || name == "X"):
		d.fieldCopy(seq, n, name == "X")
		return true
	case ctrl && !shift && name == "V":
		d.fieldClip.read = true
		return true
	}
	return false
}

// lineEnd moves the caret of e to the start or the end of its drawn
// line (Home, End in a longText field). The end of a line that wraps
// after a space is before that space, so that the caret stays on the
// line; a line that wraps inside a word ends where the next one starts.
func (fc *fieldCaret) lineEnd(e *secret.Entry, end, extend bool) {
	ix, shown, ok := fc.index(e)
	if !ok {
		m := secret.LineStart
		if end {
			m = secret.LineEnd
		}
		e.Move(m, extend)
		return
	}
	at := shown.ToShown(caret.RuneOffset(e.Bytes(), e.Caret()))
	_, l := ix.Pos(at)
	ln := ix.Line(l)
	to := ln.First
	if end {
		to = ln.Last
		if ln.Soft && !fc.spaceAt(e, shown.FromShown(ln.Last)) {
			to = ln.Last + 1
		}
	}
	e.SetCaret(caret.ByteOffset(e.Bytes(), shown.FromShown(to)), extend)
}

// spaceAt says whether the field's rune r of e is a space.
func (fc *fieldCaret) spaceAt(e *secret.Entry, r int) bool {
	b := e.Bytes()
	i := caret.ByteOffset(b, r)
	return i < len(b) && (b[i] == ' ' || b[i] == '\t')
}

// vertical moves the caret of e to the drawn line below (down) or above,
// at the x that the first of a run of these moves started from, as a
// desktop's text area does. From the first line up it goes to the
// start, and from the last line down to the end.
func (fc *fieldCaret) vertical(e *secret.Entry, down, extend bool) {
	ix, shown, ok := fc.index(e)
	if !ok {
		return
	}
	at := shown.ToShown(caret.RuneOffset(e.Bytes(), e.Caret()))
	x, l := ix.Pos(at)
	if !fc.goalSet {
		fc.goal, fc.goalSet = x, true
	}
	to := l - 1
	if down {
		to = l + 1
	}
	switch {
	case to < 0:
		e.Move(secret.Start, extend)
	case to >= ix.Lines():
		e.Move(secret.End, extend)
	default:
		e.SetCaret(caret.ByteOffset(e.Bytes(), shown.FromShown(ix.OnLine(to, fc.goal))), extend)
	}
}

// index is the drawn index of the text of e: the last frame's, or, when
// an edit since then changed the text, the text laid out again at the
// frame's width. A longText field is never obscured, so its text may be
// a string here. It is false before the field's first frame.
func (fc *fieldCaret) index(e *secret.Entry) (*caret.Index, caret.Shown, bool) {
	if fc.ix == nil {
		return nil, caret.Shown{}, false
	}
	if fc.runes == e.Runes() || fc.relayout == nil {
		return fc.ix, fc.shown, true
	}
	return fc.relayoutText(e)
}

// relayoutText lays out the text of e again, with the last frame's
// font, size and width.
func (fc *fieldCaret) relayoutText(e *secret.Entry) (*caret.Index, caret.Shown, bool) {
	s, shown := caret.Tabs(string(e.Bytes()), fc.stop)
	fc.ix, fc.shown, fc.runes = fc.relayout(s), shown, e.Runes()
	return fc.ix, fc.shown, true
}

// fieldClip is the clipboard work that a field's keys leave for the
// window's frame, which runs Gio's clipboard (clipboardWork, pasteWork).
type fieldClip struct {
	// write is a copy of a selection to put on the clipboard, or nil.
	write []byte
	// read asks for the clipboard's text, to paste it in the field
	// (Ctrl+V).
	read bool
}

// fieldCopy copies the selection of the TextField n of the surface seq
// for the clipboard, and with cut removes it. In an obscured field it
// does nothing (ui.md §5.6): its bytes reach no clipboard. The text is
// copied out of the field's array, because the next edit changes that.
func (d *uiWidgets) fieldCopy(seq uint64, n *uiview.Node, cut bool) {
	what := "copy"
	if cut {
		what = "cut"
	}
	if n.Variant == "obscured" {
		uilogf("surface field id=%d source=%s %s: nothing, the field is obscured", seq, a2ui.LogID(n.ID), what)
		return
	}
	var b []byte
	d.move(seq, n, func(e *secret.Entry) { b = bytes.Clone(e.Selected()) })
	if len(b) == 0 {
		keylogf("surface field id=%d source=%s %s: nothing selected", seq, a2ui.LogID(n.ID), what)
		return
	}
	if cut {
		d.edit(seq, n, func(e *secret.Entry) { e.DeleteSelection() })
	}
	d.fieldClip.write = b
	keylogf("surface field id=%d source=%s %s bytes=%d", seq, a2ui.LogID(n.ID), what, len(b))
}

// writeFieldClip puts a field's copy on the clipboard: the frame of the
// window d runs it.
func (d *uiWidgets) writeFieldClip(gtx layout.Context) {
	if b := d.fieldClip.write; b != nil {
		d.fieldClip.write = nil
		gtx.Execute(clipboard.WriteCmd{Type: textType, Data: io.NopCloser(bytes.NewReader(b))})
	}
}

// localCopy is the local action copy (Ctrl+Shift+C) while a field of the
// focused surface s has the keys: it copies the field's selection, as
// Ctrl+C does, and not the terminal's. It says whether a field has the
// keys.
func (d *uiWidgets) localCopy(s *a2ui.Surface) bool {
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	if n.Type == "TextField" {
		d.fieldCopy(s.Seq, n, false)
	}
	return true
}
