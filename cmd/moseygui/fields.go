package main

import (
	"slices"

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
// owner's, with what the user typed.
type surfaceEdits struct {
	// owner is the owner's surface that local was made from.
	owner *a2ui.Surface
	// local is owner with each field's text written, or nil when an edit
	// or a new owner's surface means that it is made again.
	local *a2ui.Surface
	// fields are the paths that the user wrote, in the order of their
	// first edit.
	fields []*fieldEdit
}

// fieldEdit is the text that the user typed for one path.
type fieldEdit struct {
	path a2ui.Pointer
	text *secret.Entry
	// base is the owner's value at path when the user first wrote it, and
	// had says that there was one: a change of it is the owner's update,
	// which wins (localOf).
	base a2ui.Value
	had  bool
}

// localOf is the surface s as this window's copy holds it: s itself
// while the user has typed nothing in it, else s with the text of each
// field written to its path.
//
// An owner's updateDataModel replaces the value at its path, also one
// that the user edited, and the field shows the new value [A2UI v1.0
// §"Two-way binding", Read]. The renderer gets states, not messages
// (ui.md §4.4), so it sees an update as a change of the owner's value at
// a path: when the value at an edited path is not what it was at the
// first edit, the user's text there is zeroed and dropped.
func (d *uiWidgets) localOf(s *a2ui.Surface) *a2ui.Surface {
	st, ok := d.edits[s.Seq]
	if !ok {
		return s
	}
	if st.owner != s {
		st.fields = slices.DeleteFunc(st.fields, func(f *fieldEdit) bool {
			v, had := a2ui.Lookup(s.Data, f.path)
			if had == f.had && (!had || v.Equal(f.base)) {
				return false
			}
			f.text.Wipe()
			return true
		})
		st.owner, st.local = s, nil
	}
	if st.local == nil {
		data := s.Data
		for _, f := range st.fields {
			// A path that the data model cannot take, such as one
			// through a string, keeps the owner's value.
			if nd, err := a2ui.Set(data, f.path, a2ui.SharedString(f.text.Bytes())); err == nil && nd.Kind == a2ui.Object {
				data = nd
			}
		}
		local := *s
		local.Data = data
		st.local = &local
	}
	return st.local
}

// edit runs f with the text of the field n of the surface seq, which the
// last frame drew, and makes the copy of the data model again. The text
// starts as the owner's value at the field's path, when that is a string
// that the field takes. A field with no path, one whose value is a
// literal, takes nothing.
func (d *uiWidgets) edit(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	owner := d.drawn[seq].s
	if owner == nil || n.Path == nil {
		return false
	}
	st, ok := d.edits[seq]
	if !ok {
		st = &surfaceEdits{owner: owner}
		d.edits[seq] = st
	}
	var fe *fieldEdit
	for _, x := range st.fields {
		if slices.Equal(x.path, n.Path) {
			fe = x
		}
	}
	if fe == nil {
		fe = &fieldEdit{path: n.Path, text: secret.New()}
		fe.base, fe.had = a2ui.Lookup(st.owner.Data, n.Path)
		if fe.had && fe.base.Kind == a2ui.String {
			fe.text.Insert(fe.base.S)
		}
		st.fields = append(st.fields, fe)
	}
	f(fe.text)
	st.local = nil
	return true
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
		for _, f := range st.fields {
			ev.Edits = append(ev.Edits, a2ui.Edit{Path: f.path.String(), Value: a2ui.SharedString(f.text.Bytes())})
		}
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
// end, or its window went (ui.md §5.6). all wipes every surface's.
func (d *uiWidgets) wipeEdits(all bool) {
	for seq, st := range d.edits {
		if all || !d.drawnNow[seq] {
			for _, f := range st.fields {
				f.text.Wipe()
			}
			delete(d.edits, seq)
		}
	}
}

// selectedField is the TextField that the keys type into in the focused
// surface s of the window d, or nil: the selection is on it (ui.md §12).
func (d *uiWidgets) selectedField(s *a2ui.Surface) *uiview.Node {
	if s == nil {
		return nil
	}
	parts := d.parts(s.Seq)
	pi, ri, ok := uiview.Find(parts, d.sel[s.Seq])
	if !ok {
		return nil
	}
	if n := parts[pi].Rows[ri].Button; n.Type == "TextField" {
		return n
	}
	return nil
}

// fieldText types text into the selected TextField of the focused
// surface of the window d, and says whether there is one. Text that the
// field refuses is dropped (secret.Entry.Insert). The text is not
// logged.
func (w *window) fieldText(d *uiWidgets, text string) bool {
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	if !d.edit(s.Seq, n, func(e *secret.Entry) {
		if !e.Insert(text) {
			uilogf("surface field id=%d: text refused", s.Seq)
		}
	}) {
		uilogf("surface field id=%d source=%s: no path to write", s.Seq, n.ID)
	}
	return true
}

// fieldPaste puts the clipboard's text b in the selected TextField of
// the focused surface of d, and says whether there is one. It zeroes b.
func (w *window) fieldPaste(d *uiWidgets, b []byte) bool {
	defer clear(b)
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	d.edit(s.Seq, n, func(e *secret.Entry) {
		if !e.InsertBytes(b) {
			uilogf("surface field id=%d: paste refused", s.Seq)
		}
	})
	keylogf("surface field id=%d paste", s.Seq)
	return true
}

// fieldKey does the field's own key k when the selected TextField of the
// focused surface s takes it, and says so: Backspace removes the last
// character. Copy and cut take nothing from a field: their keys reach no
// field (ui.md §5.6). Enter is not the field's: it goes on to the
// surface's mosey_keys (ui.md §12).
func (w *window) fieldKey(d *uiWidgets, s *a2ui.Surface, k string) bool {
	n := d.selectedField(s)
	if n == nil || k != "Backspace" {
		return false
	}
	d.edit(s.Seq, n, func(e *secret.Entry) { e.Backspace() })
	return true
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
