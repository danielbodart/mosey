package view

import (
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/gui/checks"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// A FileChooser (mosey's own, B3) shows the owner's files only (B4 of
// plans/base-catalog-and-themes.md): the owner sends the entries of one
// directory, and the event navigate asks it for the next. Nothing here
// or in the renderer reads a file of this machine (D16): a path is the
// owner's text, which this file only compares, splits at its last "/"
// and joins to a name. TestTheFileChooserCodeImportsNoFileAPI holds it
// to that.
//
// Build expands it into parts that exist (§4.1 of the plan), as the
// FileChooser's Children, so that each part draws, takes keys and shows
// in the driver and in AT-SPI as its kind:
//
//   - a Text of the directory's path (FileDirectory);
//   - a List of row Buttons, one for each entry: a directory's row
//     (FileDir) with the folder icon, and a file's row (FileEntry) with
//     the check icon while it is chosen. The List is one stop, so Tab
//     passes the whole directory at once, and ArrowUp and ArrowDown move
//     through it, with B33's scroll to the selected row;
//   - in mode save, a one-line TextField for the name (FileName);
//   - a Button that sends the owner's action (FileConfirm).
//
// A press on a directory's row sends the event navigate, with the
// context {"path": the row's path}, from the FileChooser (NavigateEvent,
// NavigatePath): the event path of a Button's action, with no new wire
// message. A press on a file's row chooses it. The renderer writes each
// choice to its copy of the data model at the path that value binds, as
// a ChoicePicker writes its values (FileChoose, SaveValue).

// FilePart says which part of a FileChooser a node is.
type FilePart uint8

const (
	// NoFile is every node that is no part of a FileChooser.
	NoFile FilePart = iota
	// FileDirectory is the Text of the directory's path.
	FileDirectory
	// FileList is the List of the entries.
	FileList
	// FileDir is the row Button of a directory's entry: its press sends
	// navigate.
	FileDir
	// FileEntry is the row Button of a file's entry: its press chooses
	// the file.
	FileEntry
	// FileName is the TextField of the name, in mode save.
	FileName
	// FileConfirm is the Button that sends the owner's action.
	FileConfirm
)

// NavigateEvent is the name of the event that a press on a directory's
// row sends, and NavigatePath the member of its context that holds the
// row's path (§4.1 of plans/base-catalog-and-themes.md: "a directory row
// sends navigate with its path").
const (
	NavigateEvent = "navigate"
	NavigatePath  = "path"
)

// The texts of the parts [D: Claude, 2026-12-29: English, as a
// ColorPicker's part names, until there is a locale]: the name field's
// label, and the confirm Button's label for each mode.
const nameLabel = "Name"

var confirmLabel = map[string]string{"open": "Open", "save": "Save", "directory": "Select"}

// The icons of the rows, from a2ui.IconNames: Material Symbols has no
// icon of a plain file among A2UI's 59 names, so a file's row has an
// empty icon square, which keeps the labels in line, and the check icon
// while it is chosen.
const (
	dirIcon    = "folder"
	chosenIcon = "check"
)

// IsDirEntry says whether the path p is a directory's: it ends with
// "/" (a2ui.IsDirPath).
func IsDirEntry(p string) bool { return strings.HasSuffix(p, "/") }

// NameOf is the name of the file at path p: what follows its last "/",
// or p when it has none. A directory's path gives "".
func NameOf(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// ChosenPaths are the paths of a FileChooser's value v: the strings of
// the list that are paths (a2ui.IsFilePath), each once, in order, and at
// most a2ui.MaxOptions. A value that is no list gives none.
func ChosenPaths(v a2ui.Value) []string {
	if v.Kind != a2ui.Array {
		return nil
	}
	var out []string
	for _, e := range v.A {
		if len(out) == a2ui.MaxOptions {
			break
		}
		if e.Kind == a2ui.String && a2ui.IsFilePath(e.S) && !slices.Contains(out, e.S) {
			out = append(out, e.S)
		}
	}
	return out
}

// SaveValue is what a FileChooser of mode save writes when its name
// field holds name, in the directory dir: dir and name joined, or the
// empty list for no name. ok is false, and nothing is written, when the
// name is no file's name (a2ui.IsFileName), dir is no directory's path,
// or the two are longer than a path.
func SaveValue(dir, name string) (paths []string, ok bool) {
	if name == "" {
		return []string{}, true
	}
	if !a2ui.IsFileName(name) || !a2ui.IsDirPath(dir) || !a2ui.IsFilePath(dir+name) {
		return nil, false
	}
	return []string{dir + name}, true
}

// FileChoose is the value that the FileChooser fc writes after a press
// on its row, from the value now, and false when the press writes
// nothing:
//
//   - a file's row, in mode open: the file alone, or with multiple, the
//     file added at the end or taken out; in mode save: the file, whose
//     name the name field then shows. A directory's mode shows no file.
//   - a directory's row, in mode directory: the directory, the one that
//     the user goes into; in mode save: the directory joined to the
//     name of the value now, so that the name goes with the user, when
//     there is one. In mode open it writes nothing: the choice stays.
//
// The result is always one that fieldedit.SetPaths takes.
func FileChoose(fc *Node, now []string, row *Node) ([]string, bool) {
	p := row.Value
	if !a2ui.IsFilePath(p) {
		return nil, false
	}
	switch {
	case row.File == FileEntry && fc.Variant == "open" && fc.Multiple:
		out := ChosenPaths(a2ui.ArrayOf(stringValues(now)...))
		if i := slices.Index(out, p); i >= 0 {
			return slices.Delete(out, i, i+1), true
		}
		if len(out) == a2ui.MaxOptions {
			return nil, false
		}
		return append(out, p), true
	case row.File == FileEntry && fc.Variant != "directory":
		return []string{p}, true
	case row.File == FileDir && fc.Variant == "directory":
		return []string{p}, true
	case row.File == FileDir && fc.Variant == "save" && len(now) > 0:
		name := NameOf(now[0])
		if name == "" {
			return nil, false
		}
		return SaveValue(p, name)
	}
	return nil, false
}

func stringValues(ss []string) []a2ui.Value {
	vs := make([]a2ui.Value, len(ss))
	for i, s := range ss {
		vs[i] = a2ui.StringValue(s)
	}
	return vs
}

// fileChooser fills the node n of the FileChooser c: its directory, its
// mode and multiple, its value's path, its entries as Options, with
// those that the value holds chosen, and its parts as its Children.
func (b *builder) fileChooser(n *Node, c *a2ui.Component, scope checks.Scope) {
	n.Directory = b.text(c, "directory", scope)
	n.Variant = b.enum(c, "mode")
	n.Multiple = b.flag(c, "multiple") && n.Variant == "open"
	n.Path = b.path(c, scope)
	var chosen []string
	if p, ok := prop(c, "value"); ok {
		if v, ok := b.dyn(p.Dyn, scope); ok {
			chosen = ChosenPaths(v)
		}
	}
	if p, ok := prop(c, "entries"); ok {
		for _, e := range p.Pairs {
			// A directory's mode shows the directories only: a file is
			// no choice there.
			if n.Variant == "directory" && !IsDirEntry(e.Text) {
				continue
			}
			n.Options = append(n.Options, Option{Label: b.dynText(e.Label, scope), Value: e.Text, Chosen: slices.Contains(chosen, e.Text)})
		}
	}
	// confirm holds what a press of the confirm Button does.
	var confirm Node
	if p, ok := prop(c, "action"); ok {
		b.press(&confirm, n.ID, p.Action, scope)
	}
	name := ""
	if len(chosen) > 0 {
		name = NameOf(chosen[0])
	}
	n.Children = b.fileParts(n, &confirm, name)
}

// fileParts are the parts of the FileChooser n, as many as MaxNodes
// leaves room for: the directory's Text, the List with a row for each of
// its Options, the name field in mode save, and the confirm Button with
// its label. Each row is four nodes, a Button, a Row, an Icon and a Text,
// so the rows past the room are cut whole, and the parts after the List
// go only when every row fits. A part's key comes from the chooser's key
// and an id with "#". A component id may hold "#" too (B36), but no
// component is a child of the chooser or of its parts, so no other node
// has their parent key, and the keys do not meet.
func (b *builder) fileParts(n *Node, confirm *Node, name string) []*Node {
	part := func(typ, id string, f FilePart) *Node {
		return &Node{Type: typ, ID: n.ID, Key: key(n.Key, id, -1), File: f, Picker: n.Key}
	}
	label := func(parent *Node, s string) *Node {
		return &Node{Type: "Text", ID: n.ID, Key: key(parent.Key, "#text", -1), Text: s, Runs: plainRuns(s), Variant: "body", Picker: n.Key}
	}
	save := n.Variant == "save"
	tail := 2 // the confirm Button and its label
	if save {
		tail++
	}
	if b.left < 2 {
		b.cut = true
		return nil
	}
	b.left -= 2
	dir := part("Text", "#directory", FileDirectory)
	dir.Text, dir.Runs, dir.Variant = n.Directory, plainRuns(n.Directory), "body"
	list := part("List", "#list", FileList)
	// The List takes the height that the other parts leave, as the
	// hosts list does in its Column, so that a long directory scrolls
	// in it (B33) and the parts after it stay in view.
	list.Axis, list.Align, list.Weight = "vertical", "stretch", 1
	out := []*Node{dir, list}
	for i, o := range n.Options {
		if b.left < 4 {
			b.cut = true
			return out
		}
		b.left -= 4
		row := &Node{Type: "Button", ID: n.ID, Key: key(list.Key, "#entry", i), Variant: "borderless", Value: o.Value,
			Path: n.Path, Picker: n.Key, Checked: o.Chosen}
		icon := ""
		if IsDirEntry(o.Value) {
			row.File, icon = FileDir, dirIcon
			// The event path of a Button's action (ui.md §6): a literal
			// context, so a press on an old view still names the
			// directory that the user saw (ui.md §10).
			row.Action = a2ui.ActionEvent{Seq: b.s.Seq, Name: NavigateEvent, Source: n.ID,
				Context: a2ui.ObjectOf(a2ui.M(NavigatePath, a2ui.StringValue(o.Value)))}
			row.Checked = false
		} else {
			row.File = FileEntry
			row.Action = a2ui.ActionEvent{Seq: b.s.Seq, Source: n.ID, Context: a2ui.ObjectOf()}
			if o.Chosen {
				icon = chosenIcon
			}
		}
		line := &Node{Type: "Row", ID: n.ID, Key: key(row.Key, "#line", -1), Justify: "start", Align: "center", Picker: n.Key}
		line.Children = []*Node{
			{Type: "Icon", ID: n.ID, Key: key(line.Key, "#icon", -1), Icon: icon, Picker: n.Key},
			label(line, o.Label),
		}
		row.Children = []*Node{line}
		list.Children = append(list.Children, row)
	}
	if b.left < tail {
		b.cut = true
		return out
	}
	b.left -= tail
	if save {
		f := part("TextField", "#name", FileName)
		f.Text, f.Variant, f.Value, f.Path = nameLabel, "shortText", name, n.Path
		out = append(out, f)
	}
	ok := part("Button", "#confirm", FileConfirm)
	ok.Variant, ok.Action, ok.ActionErr = "primary", confirm.Action, confirm.ActionErr
	ok.Local, ok.OpenURL = confirm.Local, confirm.OpenURL
	ok.Children = []*Node{label(ok, confirmLabel[n.Variant])}
	return append(out, ok)
}

// plainRuns is s as one plain run: a path or a file's name shows exactly
// as it is, with no Markdown (B12), since a name such as "*.txt" or
// "a_b_c" is no mark. The empty text has no runs, as markdown.Parse
// gives it.
func plainRuns(s string) []markdown.Run {
	if s == "" {
		return nil
	}
	return []markdown.Run{{Text: s}}
}
