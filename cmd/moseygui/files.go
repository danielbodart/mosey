package main

import (
	"unicode/utf8"

	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/caret"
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
//     hex field does, and writes the directory and the name joined only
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

// pressButton is a press of the Button n of the surface seq: a row of a
// FileChooser chooses or goes into its entry (pressFile), and every
// other Button sends its action (act). how says what pressed it, for
// the log.
func (w *window) pressButton(d *uiWidgets, seq uint64, n *uiview.Node, how string) {
	if n.File == uiview.FileDir || n.File == uiview.FileEntry {
		w.pressFile(d, seq, n, how)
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
		uilogf("surface file id=%d source=%s: no chooser", seq, n.ID)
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
		uilogf("surface file id=%d source=%s: no path to write", seq, n.ID)
		return
	}
	if err := st.SetPaths(n.Path, paths); err != nil {
		uilogf("surface file id=%d source=%s: %v", seq, n.ID, err)
		return
	}
	keylogf("surface file id=%d source=%s paths=%d", seq, n.ID, len(paths))
}

// firstPath is the first of paths, or "".
func firstPath(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// nameDraftOf is the draft of the name field n of the surface seq: the
// one that it holds while the value at its path is the one that the
// draft began from or wrote, else a new one with the name of that value.
func (d *uiWidgets) nameDraftOf(seq uint64, n *uiview.Node) *hexDraft {
	k := nodeKey{seq, n.Key}
	now := firstPath(d.chosenPaths(seq, n.Path))
	dr, ok := d.nameDrafts[k]
	if !ok || dr.base != now {
		if ok {
			dr.text.Wipe()
		}
		dr = &hexDraft{text: secret.New(), base: now}
		dr.text.Insert(uiview.NameOf(now))
		d.nameDrafts[k] = dr
	}
	return dr
}

// editName runs f with the draft of the name field n of a FileChooser of
// the surface seq, and writes the chooser's directory and the name
// joined when the name is a file's name, or the empty list for no name
// (view.SaveValue). It says whether the field has a path to write.
func (d *uiWidgets) editName(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	fc := nodeByKey(d.drawn[seq].root, n.Picker)
	if _, ok := d.copyOf(seq); !ok || n.Path == nil || fc == nil {
		return false
	}
	dr := d.nameDraftOf(seq, n)
	f(dr.text)
	if c := d.carets[nodeKey{seq, n.Key}]; c != nil {
		c.reveal, c.goalSet = true, false
	}
	paths, ok := uiview.SaveValue(fc.Directory, string(dr.text.Bytes()))
	if !ok {
		return true
	}
	d.setPaths(seq, n, paths)
	dr.base = firstPath(paths)
	return true
}

// moveName runs f with the draft of the name field n of the surface seq
// for a move of its caret, which writes nothing.
func (d *uiWidgets) moveName(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	if _, ok := d.copyOf(seq); !ok || n.Path == nil {
		return false
	}
	f(d.nameDraftOf(seq, n).text)
	if c := d.carets[nodeKey{seq, n.Key}]; c != nil {
		c.reveal = true
	}
	return true
}

// nameDraft is the draft of the name field n of the surface seq while it
// still holds, or nil: the value at its path is the one that the draft
// began from or wrote.
func (d *uiWidgets) nameDraft(seq uint64, n *uiview.Node) *hexDraft {
	dr, ok := d.nameDrafts[nodeKey{seq, n.Key}]
	if !ok || dr.base != firstPath(d.chosenPaths(seq, n.Path)) {
		return nil
	}
	return dr
}

// nameShown is the text that the name field n of the surface seq shows,
// and whether it gets the error edge: its draft while it holds, else the
// name of the value. A name that the chooser does not write gets the
// edge; an empty one shows the label, as an empty field does.
func (d *uiWidgets) nameShown(seq uint64, n *uiview.Node) (string, bool) {
	shown := n.Value
	if dr := d.nameDraft(seq, n); dr != nil {
		shown = string(dr.text.Bytes())
	}
	dir := ""
	if fc := nodeByKey(d.drawn[seq].root, n.Picker); fc != nil {
		dir = fc.Directory
	}
	_, ok := uiview.SaveValue(dir, shown)
	return shown, !ok
}

// nameCaret is the anchor and the caret of the name field n of the
// surface seq, as rune offsets of its text of runes characters, and
// whether its draft has them.
func (d *uiWidgets) nameCaret(seq uint64, n *uiview.Node, runes int) (anchor, at int, ok bool) {
	dr := d.nameDraft(seq, n)
	if dr == nil {
		return 0, 0, false
	}
	b := dr.text.Bytes()
	if utf8.RuneCount(b) != runes {
		return 0, 0, false
	}
	return caret.RuneOffset(b, dr.text.Anchor()), caret.RuneOffset(b, dr.text.Caret()), true
}

// dropNameDrafts zeroes and drops the draft of each name field that this
// frame did not draw.
func (d *uiWidgets) dropNameDrafts() {
	for k, dr := range d.nameDrafts {
		if !d.used[k] {
			dr.text.Wipe()
			delete(d.nameDrafts, k)
		}
	}
}
