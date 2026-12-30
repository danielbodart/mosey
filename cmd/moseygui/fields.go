package main

import (
	"slices"

	"github.com/danielbodart/mosey/internal/gui/fieldedit"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The TextFields of the surfaces (docs/spec/ui.md §5.6, §7, §12): A2UI's
// two-way binding. As the user types, the renderer writes the text to
// its own copy of the surface's data model, at the path that the field's
// value binds. The tree, a Button's context and a key's context all
// resolve from that copy, so a press carries what the user typed, as
// any other value of the data model. Each window keeps its own copy,
// because each window is a renderer with its own event loop.
//
// An obscured field's text is bytes that the renderer zeroes when the
// surface goes; the copy of the data model shares them
// (a2ui.SharedString). A press of a surface with an obscured field is
// marked and detached from those bytes before it leaves the event loop
// (pressOf), so the client and proto zero it in turn.

// surfaceEdits is a window's copy of one surface's data model: the
// owner's, with what the user typed (fieldedit, which drops an edit
// when the owner writes at its path after it [D: Dan, 2026-12-23]).
type surfaceEdits = fieldedit.Copy

// localOf is the surface s as this window's copy holds it: s itself
// while the user has typed nothing in it, else s with the text of each
// field written to its path (fieldedit.Copy.Of).
func (d *uiWidgets) localOf(s *a2ui.Surface) *a2ui.Surface {
	st, ok := d.edits[s.Seq]
	if !ok {
		return s
	}
	return st.Of(s)
}

// edit runs f with the text of the field n of the surface seq, which the
// last frame drew, and makes the copy of the data model again. The text
// starts as the owner's value at the field's path, when that is a string
// that the field takes. A field with no path, one whose value is a
// literal, takes nothing. f edits at the field's caret (B34), and the
// next frame scrolls the text to the caret (caret.go).
func (d *uiWidgets) edit(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	if n.Part == uiview.PartHex {
		// A ColorPicker's hex field writes only a colour (colour.go),
		// from its draft (drafts.go).
		return d.editHex(seq, n, f)
	}
	if n.File == uiview.FileName {
		// A FileChooser's name field writes only a path (files.go),
		// from its draft.
		return d.editName(seq, n, f)
	}
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		return false
	}
	// A longText field takes up to secret.MaxLongText bytes, and a
	// number field writes only a number (ui.md §7).
	switch n.Variant {
	case "longText":
		st.EditLong(n.Path, f)
	case "number":
		st.EditNumber(n.Path, f)
	default:
		st.Edit(n.Path, f)
	}
	if fc, ok := d.carets[nodeKey{seq, n.Key}]; ok {
		fc.reveal, fc.goalSet = true, false
	}
	return true
}

// fieldShown is the text that the TextField n of the surface seq shows,
// and whether it is invalid: a number field shows what the user typed,
// which is not its value while it is no number, and that text, or a
// value from the owner that is no number, gets the error edge (ui.md
// §7). A ColorPicker's hex field shows its draft in the same way
// (hexShown), and so does a FileChooser's name field (nameShown). Every
// other field shows its value.
func (d *uiWidgets) fieldShown(seq uint64, n *uiview.Node) (string, bool) {
	if n.Part == uiview.PartHex {
		return d.hexShown(seq, n)
	}
	if n.File == uiview.FileName {
		return d.nameShown(seq, n)
	}
	if n.Variant != "number" {
		return n.Value, false
	}
	shown := n.Value
	if st, ok := d.edits[seq]; ok && n.Path != nil {
		if b, ok := st.Text(n.Path); ok {
			shown = string(b)
		}
	}
	return shown, shown != "" && !fieldedit.IsNumber([]byte(shown))
}

// copyOf is the window's copy of the data model of the surface seq,
// which the last frame drew, made at its first edit; false when the last
// frame did not draw the surface.
func (d *uiWidgets) copyOf(seq uint64) (*surfaceEdits, bool) {
	owner := d.drawn[seq].s
	if owner == nil {
		return nil, false
	}
	st, ok := d.edits[seq]
	if !ok {
		st = fieldedit.New(owner)
		d.edits[seq] = st
	}
	return st, true
}

// pressOf is the press ev of the surface seq as it leaves the window
// (ui.md §5.6, §6): marked when the surface has an obscured TextField,
// with the user's edits when the surface has sendDataModel, so that
// proto writes the data model as this window holds it [A2UI], and, when
// it is either, detached from the fields' bytes, which the user goes on
// editing. The caller wipes it on every way that does not reach the
// client's channel.
func (d *uiWidgets) pressOf(seq uint64, ev a2ui.ActionEvent) a2ui.ActionEvent {
	ds := d.drawn[seq]
	if ds.s == nil {
		return ev
	}
	ev.Secret = ds.obscured
	if st, ok := d.edits[seq]; ok && ds.s.SendDataModel {
		ev.Edits = st.Edits()
	}
	if ev.Secret || len(ev.Edits) > 0 {
		ev = ev.Detach()
	}
	return ev
}

// obscured says whether the tree from root has an obscured TextField.
func obscured(root *uiview.Node) bool {
	if root == nil {
		return false
	}
	if root.Type == "TextField" && root.Variant == "obscured" {
		return true
	}
	return slices.ContainsFunc(root.Children, obscured)
}

// wipeEdits zeroes and drops the text of each surface that this frame
// did not draw: the surface went, by deleteSurface or by its owner's
// end, or its window went (ui.md §5.6). all wipes every surface's,
// and every draft (drafts.go).
func (d *uiWidgets) wipeEdits(all bool) {
	if all {
		d.drafts.Keep(func(nodeKey) bool { return false })
	}
	for seq, st := range d.edits {
		if all || !d.drawnNow[seq] {
			st.Wipe()
			delete(d.edits, seq)
		}
	}
}

// selectedField is the TextField, the DateTimeInput, or the filterable
// ChoicePicker's filter, that the keys type into in the focused surface s of the window
// d, or nil (view.Typing): the selection is on it, and a field in a
// List's row has the keys only after Enter or Tab (ui.md §12, B35).
func (d *uiWidgets) selectedField(s *a2ui.Surface) *uiview.Node {
	if s == nil {
		return nil
	}
	return uiview.Typing(d.parts(s.Seq), d.sel[s.Seq])
}

// fieldText types text into the selected TextField of the focused
// surface of the window d, at its caret and in the place of its
// selection (B34), and says whether there is one. Text that the field
// refuses is dropped whole (secret.Entry.Insert). The text is not
// logged.
func (w *window) fieldText(d *uiWidgets, text string) bool {
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	switch n.Type {
	case "ChoicePicker":
		d.filterText(s.Seq, n, text, true)
		return true
	case "DateTimeInput":
		d.dateText(s.Seq, n, text)
		return true
	}
	if !d.edit(s.Seq, n, func(e *secret.Entry) {
		// A number field takes only the characters of a number.
		if n.Variant == "number" && !fieldedit.NumberText(text) || !e.Insert(text) {
			uilogf("surface field id=%d: text refused", s.Seq)
		}
	}) {
		uilogf("surface field id=%d source=%s: no path to write", s.Seq, a2ui.LogID(n.ID))
	}
	return true
}

// fieldPaste puts the clipboard's text b in the selected TextField of
// the focused surface of d, at its caret and in the place of its
// selection, and says whether there is one. It zeroes b.
func (w *window) fieldPaste(d *uiWidgets, b []byte) bool {
	defer clear(b)
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	switch n.Type {
	case "ChoicePicker":
		d.filterText(s.Seq, n, string(b), false)
		keylogf("surface filter id=%d paste", s.Seq)
		return true
	case "DateTimeInput":
		d.datePaste(s.Seq, n, b)
		return true
	}
	if n.Variant == "longText" {
		// A line end of CR LF, as a Windows program copies it, is LF,
		// as a textarea takes it [HTML §4.10.11, "normalize newlines"].
		// A lone CR is a control character, which the field refuses.
		b = secret.LineEnds(b)
	}
	d.edit(s.Seq, n, func(e *secret.Entry) {
		if n.Variant == "number" && !fieldedit.NumberText(b) || !e.InsertBytes(b) {
			uilogf("surface field id=%d: paste refused", s.Seq)
		}
	})
	keylogf("surface field id=%d paste", s.Seq)
	return true
}

// fieldKey does the field's own key k when the selected field of the
// focused surface s takes it, and says so. A TextField takes the keys of
// its caret, its edits and its clipboard (textKey, B34). A ChoicePicker's
// filter and a DateTimeInput take Backspace, which removes their last
// character or part. Enter in a field of one line, and Ctrl+Enter in a
// longText field, are not the field's: they go on to the surface's
// mosey_keys (ui.md §12).
func (w *window) fieldKey(d *uiWidgets, s *a2ui.Surface, k string) bool {
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	switch n.Type {
	case "TextField":
		return d.textKey(s.Seq, n, k)
	case "ChoicePicker":
		if k == "Backspace" {
			d.filterBackspace(s.Seq, n)
			return true
		}
	case "DateTimeInput":
		if k == "Backspace" {
			d.dateErase(s.Seq, n)
			return true
		}
	}
	return false
}

// focusedSurface is the surface with the focus in the window d, as the
// window's copy holds it now, or nil.
func (w *window) focusedSurface(d *uiWidgets) *a2ui.Surface {
	seq := d.focus.At()
	if seq == uilayout.NoSurface {
		return nil
	}
	return d.drawnSurface(seq)
}
