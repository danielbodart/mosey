package view

import (
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

const chooserEntries = `"entries":[{"label":"..","value":"/home/"},{"label":"docs","value":"/home/dan/docs/"},` +
	`{"label":"a_b*.txt","value":"/home/dan/a.txt"},{"label":"b.txt","value":"/home/dan/b.txt"}]`

func chooserOf(t *testing.T, members, data string) *Node {
	t.Helper()
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"FileChooser","directory":"/home/dan/",`+chooserEntries+`,`+
		`"action":{"event":{"name":"open","context":{"files":{"@path":"/files"}}}},"value":{"@path":"/files"}`+members+`}`, data)
	root, _ := Build(s, false)
	return root
}

// A FileChooser builds into the parts of §4.1 of
// plans/base-catalog-and-themes.md: the directory's Text, a List with a
// row Button for each entry, and the confirm Button with the owner's
// action. Each label shows as it is, with no Markdown.
func TestAFileChooserBuildsIntoAPathAListAndAButton(t *testing.T) {
	n := chooserOf(t, ``, `{"files":["/home/dan/a.txt","/elsewhere"]}`)
	if n.Type != "FileChooser" || n.Directory != "/home/dan/" || n.Variant != "open" || n.Multiple || n.Path.String() != "/files" {
		t.Fatalf("the chooser is %+v", n)
	}
	if len(n.Children) != 3 {
		t.Fatalf("%d parts", len(n.Children))
	}
	dir, list, ok := n.Children[0], n.Children[1], n.Children[2]
	if dir.Type != "Text" || dir.File != FileDirectory || dir.Text != "/home/dan/" {
		t.Errorf("the directory part is %+v", dir)
	}
	if list.Type != "List" || list.File != FileList || len(list.Children) != 4 {
		t.Fatalf("the list part is %+v", list)
	}
	for i, w := range []struct {
		file  FilePart
		icon  string
		label string
		value string
		on    bool
	}{
		{FileDir, "folder", "..", "/home/", false},
		{FileDir, "folder", "docs", "/home/dan/docs/", false},
		{FileEntry, "check", "a_b*.txt", "/home/dan/a.txt", true},
		{FileEntry, "", "b.txt", "/home/dan/b.txt", false},
	} {
		r := list.Children[i]
		line := r.Children[0]
		if r.Type != "Button" || r.Variant != "borderless" || r.File != w.file || r.Value != w.value || r.Checked != w.on ||
			r.Picker != n.Key || r.ID != n.ID || !slices.Equal(r.Path, n.Path) || line.Children[0].Icon != w.icon ||
			line.Children[1].Text != w.label || len(line.Children[1].Runs) != 1 {
			t.Errorf("row %d is %+v, %+v", i, r, line.Children)
		}
	}
	if ok.Type != "Button" || ok.File != FileConfirm || ok.Variant != "primary" || ok.Children[0].Text != "Open" ||
		ok.Action.Name != "open" || ok.Action.Source != "root" || string(a2ui.AppendValueJSON(nil, ok.Action.Context)) != `{"files":["/home/dan/a.txt","/elsewhere"]}` {
		t.Errorf("the confirm part is %+v", ok)
	}
}

// A press on a directory's row is the event navigate from the
// FileChooser, with the row's path as its context, a literal, so that a
// press on an old view still names the directory that the user saw
// (ui.md §6, §10). A file's row sends no event: its press chooses.
func TestADirectorysRowSendsNavigateWithItsPath(t *testing.T) {
	n := chooserOf(t, ``, `{"files":[]}`)
	rows := n.Children[1].Children
	got := rows[1].Action
	if got.Name != NavigateEvent || got.Source != "root" || got.Seq != 7 || string(a2ui.AppendValueJSON(nil, got.Context)) != `{"path":"/home/dan/docs/"}` {
		t.Errorf("the directory's press is %+v", got)
	}
	if err := got.Check(); err != nil {
		t.Errorf("the event breaks a bound: %v", err)
	}
	if f := rows[2].Action; f.Name != "" {
		t.Errorf("a file's row sends %+v", f)
	}
}

// The rows are one stop, the List's, so Tab passes the directory at
// once; in mode save the name field is a stop, then the confirm Button.
func TestAFileChoosersListIsOneStopAndItsFieldAndButtonFollow(t *testing.T) {
	n := chooserOf(t, `,"mode":"save"`, `{"files":["/home/dan/b.txt"]}`)
	parts := Parts(n, AllShown{})
	if len(parts) != 3 || parts[0].List == nil || len(parts[0].Rows) != 4 {
		t.Fatalf("the stops are %+v", parts)
	}
	name, ok := parts[1].Rows[0].Node, parts[2].Rows[0].Node
	if name.Type != "TextField" || name.File != FileName || name.Value != "b.txt" || name.Text != "Name" || !slices.Equal(name.Path, n.Path) {
		t.Errorf("the name field is %+v", name)
	}
	if ok.File != FileConfirm || ok.Children[0].Text != "Save" {
		t.Errorf("the confirm Button is %+v", ok)
	}
}

// In mode directory only the directories show, and multiple counts in
// mode open only.
func TestADirectoryModeShowsOnlyDirectories(t *testing.T) {
	n := chooserOf(t, `,"mode":"directory","multiple":true`, ``)
	rows := n.Children[1].Children
	if len(rows) != 2 || rows[0].File != FileDir || rows[1].File != FileDir || n.Multiple {
		t.Errorf("the rows are %+v, multiple %v", rows, n.Multiple)
	}
	if n.Children[2].Children[0].Text != "Select" {
		t.Errorf("the confirm Button says %q", n.Children[2].Children[0].Text)
	}
}

// What a press on each row writes, in each mode (FileChoose).
func TestFileChooseWritesWhatEachModeChooses(t *testing.T) {
	dir := &Node{File: FileDir, Value: "/srv/"}
	a := &Node{File: FileEntry, Value: "/home/a"}
	b := &Node{File: FileEntry, Value: "/home/b"}
	open := &Node{Variant: "open"}
	many := &Node{Variant: "open", Multiple: true}
	save := &Node{Variant: "save"}
	pick := &Node{Variant: "directory"}
	for _, c := range []struct {
		name string
		fc   *Node
		now  []string
		row  *Node
		want []string
		ok   bool
	}{
		{"open a file", open, []string{"/home/b"}, a, []string{"/home/a"}, true},
		{"open a directory", open, []string{"/home/b"}, dir, nil, false},
		{"add a file", many, []string{"/home/b"}, a, []string{"/home/b", "/home/a"}, true},
		{"take a file out", many, []string{"/home/a", "/home/b"}, a, []string{"/home/b"}, true},
		{"drop what is no path", many, []string{"", "/home/b", "/home/b"}, a, []string{"/home/b", "/home/a"}, true},
		{"replace a file", save, []string{"/x/new"}, b, []string{"/home/b"}, true},
		{"take the name along", save, []string{"/x/new"}, dir, []string{"/srv/new"}, true},
		{"go with no name", save, nil, dir, nil, false},
		{"go with a directory as the value", save, []string{"/x/"}, dir, nil, false},
		{"go into a directory", pick, []string{"/x/"}, dir, []string{"/srv/"}, true},
		{"a file in directory mode", pick, nil, a, nil, false},
		{"a row with no path", open, nil, &Node{File: FileEntry}, nil, false},
	} {
		got, ok := FileChoose(c.fc, c.now, c.row)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q %v, want %q %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// A multiple choice holds at most a2ui.MaxOptions paths: a press past it
// writes nothing.
func TestAMultipleChoiceStopsAtMaxOptions(t *testing.T) {
	now := make([]string, a2ui.MaxOptions)
	for i := range now {
		now[i] = "/" + strconv.Itoa(i)
	}
	if got, ok := FileChoose(&Node{Variant: "open", Multiple: true}, now, &Node{File: FileEntry, Value: "/new"}); ok {
		t.Errorf("a press past the bound writes %d paths", len(got))
	}
}

// SaveValue joins the directory and a name that is a file's name, and
// writes the empty list for no name; anything else writes nothing.
func TestSaveValueJoinsTheDirectoryAndAFilesName(t *testing.T) {
	for _, c := range []struct {
		dir, name string
		want      []string
		ok        bool
	}{
		{"/home/", "a.txt", []string{"/home/a.txt"}, true},
		{"/home/", "", []string{}, true},
		{"/home/", "a/b", nil, false},
		{"/home/", "..", nil, false},
		{"/home/", "a\tb", nil, false},
		{"/home", "a", nil, false},
		{"/" + strings.Repeat("d", 4000) + "/", strings.Repeat("n", 200), nil, false},
	} {
		got, ok := SaveValue(c.dir, c.name)
		if ok != c.ok || !slices.Equal(got, c.want) || ok && got == nil {
			t.Errorf("SaveValue(%.16q, %q) is %q %v", c.dir, c.name, got, ok)
		}
	}
}

func TestNameOfIsWhatFollowsTheLastSlash(t *testing.T) {
	for p, want := range map[string]string{"/a/b.txt": "b.txt", "/a/": "", "b": "b", "/": "", "C:/x y": "x y"} {
		if got := NameOf(p); got != want {
			t.Errorf("NameOf(%q) is %q, want %q", p, got, want)
		}
	}
}

// A directory of a2ui.MaxOptions entries builds whole: 4 nodes a row,
// under MaxNodes.
func TestADirectoryOfMaxOptionsEntriesBuildsWhole(t *testing.T) {
	var es []string
	for i := range a2ui.MaxOptions {
		es = append(es, `{"label":"f`+strconv.Itoa(i)+`","value":"/d/f`+strconv.Itoa(i)+`"}`)
	}
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"FileChooser","directory":"/d/","entries":[`+strings.Join(es, ",")+`],`+
		`"action":{"event":{"name":"open"}},"mode":"save"}`, ``)
	root, full := Build(s, false)
	if !full || len(root.Children) != 4 || len(root.Children[1].Children) != a2ui.MaxOptions {
		t.Fatalf("full %v, %d parts", full, len(root.Children))
	}
}

// B4: moseygui never reads a local file for a FileChooser (D16). The
// code that reads and draws one imports no API that opens, lists or
// stats a file, runs a program or reaches the network, so a path from a
// remote owner can only be compared, split and joined as text.
func TestTheFileChooserCodeImportsNoFileAPI(t *testing.T) {
	forbidden := []string{"os", "os/exec", "io/fs", "io/ioutil", "path/filepath", "syscall", "net", "embed", "plugin",
		"unsafe", "golang.org/x/sys/unix", "golang.org/x/sys/windows"}
	for _, f := range []string{"files.go", "../../ui/a2ui/files.go", "../../../cmd/moseygui/files.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("reading the imports of %s: %v", f, err)
		}
		for _, im := range file.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if slices.Contains(forbidden, p) {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
