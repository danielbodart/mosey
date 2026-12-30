package main

import (
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The FileChooser (§4.1 of docs/plans/base-catalog-and-themes.md): its
// parts, which view.Build makes, in a column: the directory's Text, a
// List of row Buttons, the name field in mode save, and the confirm
// Button. The parts draw, take keys and show in the driver's tree as
// their kinds do. Only their presses and writes differ:
//
//   - a press on a directory's row writes what view.FileChoose says
//     (in mode save and directory), then sends its event navigate on the
//     path of every Button's press (act);
//   - a press on a file's row writes the chosen paths, with fieldedit's
//     SetPaths, and sends nothing;
//   - the name field keeps a draft in the renderer, as a ColorPicker's
//     hex field does (drafts.go), and writes the directory and the name joined only
//     when the name is a file's name (view.SaveValue). A draft that is
//     no name shows with the error edge and writes nothing.
//
// B4: moseygui never reads a local file for it (D16). A path is the
// owner's text: this file only compares it, splits it and joins it.
// view's TestTheFileChooserCodeImportsNoFileAPI checks that this file
// imports no API that reaches a file.

// fileChooser draws a FileChooser: its parts in a column, at most the
// theme's control.file.height high, where the List takes what the other
// parts leave, so that a long directory scrolls in it.
func (r *renderer) fileChooser(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	r.wd.used[nodeKey{seq, n.Key}] = true
	if h := gtx.Dp(unit.Dp(float32(r.f.th.File().Height))); gtx.Constraints.Max.Y > h {
		gtx.Constraints.Max.Y = h
	}
	gtx.Constraints.Min.Y = min(gtx.Constraints.Min.Y, gtx.Constraints.Max.Y)
	return r.flex(gtx, seq, layout.Vertical, "start", "stretch", n.Children)
}

// pressButton is a press of the Button n of the surface seq: a Button
// whose checks fail takes none, a row of a FileChooser chooses or goes
// into its entry (pressFile), a Button whose action is a call runs it
// (runCall), and every other Button sends its action (act). how says
// what pressed it, for the log.
func (w *window) pressButton(d *uiWidgets, seq uint64, n *uiview.Node, how string) {
	if n.Invalid {
		// A Button whose checks fail is disabled [A2UI web_core's
		// Button]: a press does nothing, and the log says why.
		uilogf("surface %s id=%d source=%s action=%s not sent: its checks fail", how, seq, a2ui.LogID(n.ID), a2ui.LogID(n.Action.Name))
		return
	}
	if n.File == uiview.FileDir || n.File == uiview.FileEntry {
		w.pressFile(d, seq, n, how)
		return
	}
	if n.Local {
		w.runCall(d, seq, n.OpenURL, n.ActionErr, n.ID, how)
		return
	}
	if n.ActionErr != nil {
		// A call of the context failed (B24): the press sends
		// nothing, as one that breaks a bound of ui.md §6 (act).
		uilogf("surface %s id=%d source=%s action=%s not sent: %v", how, seq, a2ui.LogID(n.ID), a2ui.LogID(n.Action.Name), n.ActionErr)
		return
	}
	w.act(d, seq, n.Action, n.ID, how)
}

// pressFile is a press on the row n of a FileChooser of the surface seq:
// it writes what the row chooses (view.FileChoose) to the window's copy,
// and a directory's row then sends navigate, whose edits carry the write
// when the surface has sendDataModel.
func (w *window) pressFile(d *uiWidgets, seq uint64, n *uiview.Node, how string) {
	fc := nodeByKey(d.drawn[seq].root, n.Picker)
	if fc == nil {
		uilogf("surface file id=%d source=%s: no chooser", seq, a2ui.LogID(n.ID))
		return
	}
	if paths, ok := uiview.FileChoose(fc, d.chosenPaths(seq, n.Path), n); ok {
		d.setPaths(seq, n, paths)
	}
	if n.File == uiview.FileDir {
		w.act(d, seq, n.Action, n.ID, how)
	}
}

// chosenPaths are the paths at path in the window's copy of the surface
// seq, as the tree reads them (view.ChosenPaths): the copy as it is now,
// so that two presses in one frame give two changes.
func (d *uiWidgets) chosenPaths(seq uint64, path a2ui.Pointer) []string {
	s := d.drawnSurface(seq)
	if s == nil || path == nil {
		return nil
	}
	v, _ := a2ui.Lookup(s.Data, path)
	return uiview.ChosenPaths(v)
}

// setPaths writes paths, the value of a FileChooser of the surface seq,
// at the path of its part n. A chooser with no path, whose value is a
// literal or a call, does not change: the user cannot edit it (ui.md
// §7). The key log says how many paths it holds, not which.
func (d *uiWidgets) setPaths(seq uint64, n *uiview.Node, paths []string) {
	st, ok := d.copyOf(seq)
	if !ok || n.Path == nil {
		uilogf("surface file id=%d source=%s: no path to write", seq, a2ui.LogID(n.ID))
		return
	}
	if err := st.SetPaths(n.Path, paths); err != nil {
		uilogf("surface file id=%d source=%s: %v", seq, a2ui.LogID(n.ID), err)
		return
	}
	keylogf("surface file id=%d source=%s paths=%d", seq, a2ui.LogID(n.ID), len(paths))
}

// firstPath is the first of paths, or "".
func firstPath(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// editName runs f with the draft of the name field n of a FileChooser
// of the surface seq (editDraft), and writes the chooser's directory and
// the name joined when the name is a file's name, or the empty list for
// no name (view.SaveValue). It says whether the field has a path to
// write.
func (d *uiWidgets) editName(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	fc := nodeByKey(d.drawn[seq].root, n.Picker)
	if _, ok := d.copyOf(seq); !ok || n.Path == nil || fc == nil {
		return false
	}
	paths, ok := uiview.SaveValue(fc.Directory, d.editDraft(seq, n, f))
	if !ok {
		return true
	}
	d.setPaths(seq, n, paths)
	d.drafts.Wrote(nodeKey{seq, n.Key}, firstPath(paths))
	return true
}

// nameShown is the text that the name field n of the surface seq shows,
// and whether it gets the error edge: its draft while it holds, else the
// name of the value. A name that the chooser does not write gets the
// edge; an empty one shows the label, as an empty field does.
func (d *uiWidgets) nameShown(seq uint64, n *uiview.Node) (string, bool) {
	shown := n.Value
	if e, ok := d.heldDraft(seq, n); ok {
		shown = string(e.Bytes())
	}
	dir := ""
	if fc := nodeByKey(d.drawn[seq].root, n.Picker); fc != nil {
		dir = fc.Directory
	}
	_, ok := uiview.SaveValue(dir, shown)
	return shown, !ok
}
