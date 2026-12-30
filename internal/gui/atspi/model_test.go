package atspi

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/screen"
)

// secretText is a value that must never reach the bus. The tree that
// cmd/moseygui builds gives an obscured field's dots, so a tree with the
// value in it is a mistake that the model must still catch.
const secretText = "hunter2"

func rect(x, y, w, h int) *driver.Rect { return &driver.Rect{X: x, Y: y, W: w, H: h} }

// sample is a session's window with the title bar, the terminal and one
// surface: a question with a label, an obscured field and its eye, and
// an OK button.
func sample() driver.Window {
	term := &driver.Terminal{Rect: driver.Rect{X: 0, Y: 30, W: 800, H: 400}, Cols: 98, Rows: 2, Side: 6, Screen: &driver.TerminalScreen{
		Rows: [][]screen.Cell{cellsOf("$ cat a"), cellsOf("one 漢 two")}, CursorX: 3, CursorY: 1,
	}}
	term.Cell.W, term.Cell.H = 8.1, 19
	return driver.Window{
		Name: driver.MainWindow, Kind: "session", Title: "dan@blade: ~", Focused: true, Focus: 7,
		Size: driver.Size{W: 800, H: 600},
		Bar: &driver.Bar{
			Hops: []driver.Hop{{Name: "gw", Role: "host"}, {Name: "blade", Role: "host"}}, Kind: "remote",
			App: "claude", Title: "dan@blade: ~", Dir: "~", Line: "claude · dan@blade: ~", Subtitle: "gw › blade · ~", Height: 30,
			Buttons: []driver.Component{{ID: "close", Kind: "WindowButton", Enabled: true, Rect: rect(770, 0, 30, 30)}},
		},
		Terminal: term,
		Layout:   []driver.Component{{ID: "root", Node: 1, Kind: "Terminal", Enabled: true}},
		Surfaces: []driver.Surface{{
			ID: 7, Place: "bottom", Rect: rect(0, 430, 800, 170), Focus: true,
			Frame: driver.Frame{Hops: []driver.Hop{{Name: "blade"}}, Kind: "remote", Spoken: "remote: blade · passphrase"},
			Root: &driver.Component{ID: "col", Node: 10, Kind: "Column", Enabled: true, Children: []driver.Component{
				{ID: "msg", Node: 11, Kind: "Text", Text: "Unlock the key", Enabled: true},
				{ID: "pass", Node: 12, Kind: "TextField", Variant: "obscured", Text: "Passphrase", Value: secretText,
					Obscured: true, Selected: true, Enabled: true, Rect: rect(10, 470, 300, 30),
					Children: []driver.Component{{ID: "pass.eye", Node: 12, Kind: "Eye", Enabled: true, Rect: rect(310, 470, 30, 30),
						Accessibility: &driver.Accessibility{Label: "show the text"}}}},
				{ID: "ok", Node: 13, Kind: "Button", Text: "OK", Action: "ok", Enabled: true, Rect: rect(10, 510, 60, 30),
					Children: []driver.Component{{ID: "okl", Node: 14, Kind: "Text", Text: "OK", Enabled: true}}},
			}},
		}},
	}
}

// find is the path of the first object, in tree order, with the role and
// name.
func find(t *testing.T, m *Model, role Role, name string) string {
	t.Helper()
	var walk func(p string) string
	walk = func(p string) string {
		n := m.nodes[p]
		if n.role == role && n.name == name {
			return p
		}
		for _, c := range n.children {
			if f := walk(c); f != "" {
				return f
			}
		}
		return ""
	}
	if p := walk(RootPath); p != "" {
		return p
	}
	t.Fatalf("no %s %q", role, name)
	return ""
}

func call(t *testing.T, m *Model, path, iface, member string, args ...any) Reply {
	t.Helper()
	sig := ""
	for _, a := range args {
		switch a.(type) {
		case int32:
			sig += "i"
		case uint32:
			sig += "u"
		case string:
			sig += "s"
		default:
			sig += "v"
		}
	}
	r, err := m.Call(path, iface, member, sig, args)
	if err != nil {
		t.Fatalf("%s.%s%v on %s: %v", iface, member, args, path, err)
	}
	return r
}

func get(t *testing.T, m *Model, path, iface, prop string) any {
	t.Helper()
	return call(t, m, path, IfaceProperties, "Get", iface, prop).Body[0].(Variant).Value
}

func TestTheTreeBecomesObjectsWithRolesNamesAndStates(t *testing.T) {
	m := New("moseygui", "1.2.3")
	m.SetBus(":1.5")
	m.SetWindow(sample())

	if got := call(t, m, RootPath, IfaceAccessible, "GetRole").Body[0]; got != uint32(RoleApplication) {
		t.Errorf("root role %v", got)
	}
	frames := call(t, m, RootPath, IfaceAccessible, "GetChildren").Body[0].([]Ref)
	if len(frames) != 1 || frames[0].Name != ":1.5" {
		t.Fatalf("windows %v", frames)
	}
	win := frames[0].Path
	if get(t, m, win, IfaceAccessible, "Name") != "dan@blade: ~" {
		t.Errorf("window name %v", get(t, m, win, IfaceAccessible, "Name"))
	}
	st := States(call(t, m, win, IfaceAccessible, "GetState").Body[0].([]uint32)[0])
	if !st.Has(StateActive) {
		t.Error("the focused window is not active")
	}

	field := find(t, m, RolePasswordText, "Passphrase")
	fst := States(call(t, m, field, IfaceAccessible, "GetState").Body[0].([]uint32)[0])
	for _, want := range []State{StateFocused, StateEditable, StateSingleLine, StateShowing, StateEnabled} {
		if !fst.Has(want) {
			t.Errorf("the field lacks %s", stateNames[want])
		}
	}
	ifaces := call(t, m, field, IfaceAccessible, "GetInterfaces").Body[0].([]string)
	if !slices.Equal(ifaces, []string{IfaceAccessible, IfaceComponent, IfaceText}) {
		t.Errorf("field interfaces %v", ifaces)
	}
	ok := find(t, m, RoleButton, "OK")
	if n := get(t, m, ok, IfaceAccessible, "ChildCount"); n != int32(0) {
		t.Errorf("the button's label is read twice: %v children", n)
	}
	if e := call(t, m, ok, IfaceComponent, "GetExtents", CoordWindow).Body[0]; e != (Extents{10, 510, 60, 30}) {
		t.Errorf("button extents %v", e)
	}
	// A Text has no rect of its own: it takes its parent's.
	msg := find(t, m, RoleLabel, "Unlock the key")
	if e := call(t, m, msg, IfaceComponent, "GetExtents", CoordWindow).Body[0]; e.(Extents).W == 0 {
		t.Errorf("the text has no size: %v", e)
	}
	// The terminal is named with the program and the host the keys go
	// to, once; its description is the program's title
	// [D: Dan, 2026-12-28].
	term := find(t, m, RoleTerminal, "claude on blade")
	if d := get(t, m, term, IfaceAccessible, "Description"); d != "dan@blade: ~" {
		t.Errorf("the terminal's description %q", d)
	}
	if p := get(t, m, RootPath, IfaceAccessible, "Parent").(Ref); p.Path != NullPath {
		t.Errorf("the application's parent before the embed %v", p)
	}
	m.SetParent(Ref{Name: ":1.0", Path: RootPath})
	if p := get(t, m, RootPath, IfaceAccessible, "Parent").(Ref); p != (Ref{":1.0", RootPath}) {
		t.Errorf("the application's parent %v", p)
	}
}

func TestTheFramesFactsAreReadableText(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	// The surface's panel is named with its frame, so a screen reader
	// says the trust facts as the focus goes into it.
	panel := find(t, m, RolePanel, "remote: blade · passphrase")
	label := m.nodes[panel].children[0]
	if got := call(t, m, label, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != "remote: blade · passphrase" {
		t.Errorf("the frame's text %q", got)
	}
	// The bar's panel has every fact, each host once, from the typed
	// fields.
	want := "remote: gw › blade · ~, claude, dan@blade: ~"
	bar := find(t, m, RolePanel, want)
	facts := m.nodes[bar].children[0]
	if got := call(t, m, facts, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != want {
		t.Errorf("the title bar's text %q", got)
	}
	if n := strings.Count(want, "blade"); n != 2 {
		t.Errorf("%q names blade %d times: once as a hop, once in the title", want, n)
	}
}

// The terminal's name is "<app> on <last hop>": a claim counts, since the
// keys go there; with no program status it is Terminal; and red, from
// measured root or a root claim, adds "as root" [D: Dan, 2026-12-28].
func TestTheTerminalIsNamedWithTheAppAndTheLastHop(t *testing.T) {
	cases := []struct {
		name string
		bar  driver.Bar
		want string
	}{
		{"path A", driver.Bar{Hops: []driver.Hop{{Name: "server", Role: "host"}}, Kind: "remote", App: "claude"}, "claude on server"},
		{"no program status", driver.Bar{Hops: []driver.Hop{{Name: "dan-desktop", Role: "host"}}, Kind: "local"}, "Terminal on dan-desktop"},
		{"nested", driver.Bar{Hops: []driver.Hop{{Name: "dan-desktop", Role: "host"}, {Name: "server", Role: "host", Claim: true}}, Kind: "remote", App: "claude"}, "claude on server"},
		{"measured root", driver.Bar{Hops: []driver.Hop{{Name: "server", Role: "root"}}, Kind: "root"}, "Terminal on server as root"},
		{"a root claim", driver.Bar{Hops: []driver.Hop{{Name: "dan-desktop", Role: "host"}, {Name: "server", Role: "root", Claim: true}}, Kind: "root", App: "claude"}, "claude on server as root"},
		{"a jump host", driver.Bar{Hops: []driver.Hop{{Name: "gw", Role: "host"}, {Name: "b", Role: "host"}}, Kind: "remote"}, "Terminal on b"},
	}
	for _, c := range cases {
		if got := terminalName(&c.bar); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAnObscuredFieldGivesOnlyDotsAlsoWhenTheTreeHasItsText(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	field := find(t, m, RolePasswordText, "Passphrase")
	if got := call(t, m, field, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != "•••••••" {
		t.Errorf("text %q", got)
	}
	if got := call(t, m, field, IfaceText, "GetCharacterAtOffset", int32(0)).Body[0]; got != int32('•') {
		t.Errorf("char %v", got)
	}
	w := sample()
	w.Surfaces[0].Root.Children[1].Value = secretText + "x"
	events := m.SetWindow(w)
	if strings.Contains(fmtAny(events), "hunter") {
		t.Errorf("events %+v", events)
	}
	// The insert, then the caret, at the text's end with no caret in
	// the tree.
	if len(events) != 2 || events[0].Detail != "insert" || events[0].Data != "•" || events[0].Detail1 != 7 ||
		events[1].Member != "TextCaretMoved" || events[1].Detail1 != 8 {
		t.Errorf("events %+v", events)
	}
	assertNoSecret(t, m)
}

// assertNoSecret checks every reply that a reader can get from m.
func assertNoSecret(t *testing.T, m *Model) {
	t.Helper()
	for p, n := range m.nodes {
		for _, iface := range n.interfaces() {
			r := call(t, m, p, IfaceProperties, "GetAll", iface)
			if strings.Contains(fmtAny(r.Body), "hunter") {
				t.Fatalf("%s %s gives the secret", p, iface)
			}
		}
		if n.hasText {
			r := call(t, m, p, IfaceText, "GetText", int32(0), int32(-1))
			if strings.Contains(fmtAny(r.Body), "hunter") {
				t.Fatalf("%s gives the secret", p)
			}
		}
	}
}

func validDBus(s string) bool { return utf8.ValidString(s) && !strings.Contains(s, "\x00") }

func fmtAny(v any) string { return strings.Join(strs(reflect.ValueOf(v)), "\x00") }

// strs is every string in v.
func strs(v reflect.Value) []string {
	switch v.Kind() {
	case reflect.String:
		return []string{v.String()}
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return strs(v.Elem())
	case reflect.Slice, reflect.Array:
		var out []string
		for i := range v.Len() {
			out = append(out, strs(v.Index(i))...)
		}
		return out
	case reflect.Map:
		var out []string
		for _, k := range v.MapKeys() {
			out = append(out, strs(k)...)
			out = append(out, strs(v.MapIndex(k))...)
		}
		return out
	case reflect.Struct:
		var out []string
		for i := range v.NumField() {
			out = append(out, strs(v.Field(i))...)
		}
		return out
	}
	return nil
}

func TestDoActionGivesTheSamePressAsAClick(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	ok := find(t, m, RoleButton, "OK")
	r := call(t, m, ok, IfaceAction, "DoAction", int32(0))
	want := driver.Request{Op: driver.OpPress, Window: driver.MainWindow, Surface: 7, HasSurface: true, Node: 13, HasNode: true}
	if r.Act == nil || *r.Act != want {
		t.Errorf("act %+v", r.Act)
	}
	if got := call(t, m, ok, IfaceAction, "GetName", int32(0)).Body[0]; got != "click" {
		t.Errorf("name %v", got)
	}
	eye := find(t, m, RoleToggleButton, "show the text")
	r = call(t, m, eye, IfaceAction, "DoAction", int32(0))
	if r.Act == nil || r.Act.ID != driver.EyeSuffix || r.Act.Node != 12 || r.Act.Op != driver.OpPress {
		t.Errorf("eye act %+v", r.Act)
	}
	closer := find(t, m, RoleButton, "")
	r = call(t, m, closer, IfaceAction, "DoAction", int32(0))
	if r.Act == nil || r.Act.ID != "close" || r.Act.HasSurface {
		t.Errorf("window button act %+v", r.Act)
	}
}

func TestGrabFocusGivesTheFocusAsTheDriverDoes(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	field := find(t, m, RolePasswordText, "Passphrase")
	r := call(t, m, field, IfaceComponent, "GrabFocus")
	want := driver.Request{Op: driver.OpFocus, Window: driver.MainWindow, Surface: 7, HasSurface: true, Node: 12, HasNode: true}
	if r.Act == nil || *r.Act != want {
		t.Errorf("field %+v", r.Act)
	}
	term := find(t, m, RoleTerminal, "claude on blade")
	r = call(t, m, term, IfaceComponent, "GrabFocus")
	if r.Act == nil || *r.Act != (driver.Request{Op: driver.OpFocus, Window: driver.MainWindow}) {
		t.Errorf("terminal %+v", r.Act)
	}
	// A label takes no focus: no act, and false.
	msg := find(t, m, RoleLabel, "Unlock the key")
	r = call(t, m, msg, IfaceComponent, "GrabFocus")
	if r.Act != nil || r.Body[0] != false {
		t.Errorf("label %+v", r)
	}
}

func TestARefusedCallChangesNothingAndDoesNoAct(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	ok := find(t, m, RoleButton, "OK")
	msg := find(t, m, RoleLabel, "Unlock the key")
	cases := []struct {
		name                     string
		path, iface, member, sig string
		args                     []any
		err                      string
	}{
		{"no object", PathPrefix + "999", IfaceAccessible, "GetRole", "", nil, ErrUnknownObject},
		{"no interface", ok, "org.example.X", "Do", "", nil, ErrUnknownInterface},
		{"no member", ok, IfaceAction, "Explode", "", nil, ErrUnknownMethod},
		{"a wrong signature", ok, IfaceAction, "DoAction", "u", []any{uint32(0)}, ErrInvalidArgs},
		{"a signature that lies", ok, IfaceAction, "DoAction", "i", []any{"0"}, ErrInvalidArgs},
		{"too many arguments", ok, IfaceAction, "DoAction", "i", []any{int32(0), int32(1)}, ErrInvalidArgs},
		{"no such action", ok, IfaceAction, "DoAction", "i", []any{int32(1)}, ErrInvalidArgs},
		{"a negative action", ok, IfaceAction, "DoAction", "i", []any{int32(-1)}, ErrInvalidArgs},
		{"an action of a label", msg, IfaceAction, "DoAction", "i", []any{int32(0)}, ErrUnknownInterface},
		{"a read-only property", ok, IfaceProperties, "Set", "ssv", []any{IfaceAccessible, "Name", "x"}, ErrPropertyReadOnly},
		{"an id that is no int32", RootPath, IfaceProperties, "Set", "ssv", []any{IfaceApplication, "Id", "7"}, ErrInvalidArgs},
		{"a coordinate type", ok, IfaceComponent, "GetExtents", "u", []any{uint32(3)}, ErrInvalidArgs},
		{"a boundary", msg, IfaceText, "GetTextAtOffset", "iu", []any{int32(0), uint32(7)}, ErrInvalidArgs},
		{"a child index", ok, IfaceAccessible, "GetChildAtIndex", "i", []any{int32(0)}, ErrInvalidArgs},
	}
	for _, c := range cases {
		r, err := m.Call(c.path, c.iface, c.member, c.sig, c.args)
		var e *Error
		if !errors.As(err, &e) || e.Name != c.err {
			t.Errorf("%s: %v, want %s", c.name, err, c.err)
		}
		if r.Act != nil || r.Body != nil {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	if m.appID != 0 {
		t.Errorf("id %d", m.appID)
	}
}

func TestTheRegistrySetsTheApplicationsId(t *testing.T) {
	m := New("moseygui", "1")
	if _, err := m.Call(RootPath, IfaceProperties, "Set", "ssv", []any{IfaceApplication, "Id", int32(42)}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, m, RootPath, IfaceApplication, "Id"); got != int32(42) {
		t.Errorf("id %v", got)
	}
}

func TestTheFocusLeavesBeforeItArrives(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	field := find(t, m, RolePasswordText, "Passphrase")
	ok := find(t, m, RoleButton, "OK")
	w := sample()
	w.Surfaces[0].Root.Children[1].Selected = false
	w.Surfaces[0].Root.Children[2].Selected = true
	events := m.SetWindow(w)
	want := []Event{
		{Path: field, Interface: EventObject, Member: "StateChanged", Detail: "focused", Detail1: 0, Data: int32(0)},
		{Path: ok, Interface: EventObject, Member: "StateChanged", Detail: "focused", Detail1: 1, Data: int32(0)},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %+v", events)
	}

	// The window loses the compositor's focus: it deactivates, and the
	// button is no longer focused.
	w.Focused = false
	events = m.SetWindow(w)
	var got []string
	for _, e := range events {
		got = append(got, e.Member+":"+e.Detail)
	}
	if !slices.Equal(got, []string{"Deactivate:", "StateChanged:active", "StateChanged:focused"}) {
		t.Errorf("events %v", got)
	}
}

func TestChildrenChangedWhenASurfaceComesAndGoes(t *testing.T) {
	m := New("moseygui", "1")
	m.SetBus(":1.5")
	w := sample()
	surface := w.Surfaces
	w.Surfaces = nil
	w.Focus = 0
	m.SetWindow(w)
	win := m.nodes[RootPath].children[0]
	term := find(t, m, RoleTerminal, "claude on blade")

	w.Surfaces, w.Focus = surface, 7
	events := m.SetWindow(w)
	if len(events) < 3 || events[0].Member != "ChildrenChanged" || events[0].Detail != "add" || events[0].Path != win {
		t.Fatalf("events %+v", events)
	}
	added := events[0].Data.(Ref).Path
	if !m.Has(added) || events[0].Detail1 != 2 {
		t.Errorf("added %v at %d", added, events[0].Detail1)
	}
	var focus []string
	for _, e := range events {
		if e.Detail == "focused" {
			focus = append(focus, e.Path+":"+string(rune('0'+e.Detail1)))
		}
	}
	field := find(t, m, RolePasswordText, "Passphrase")
	if !slices.Equal(focus, []string{term + ":0", field + ":1"}) {
		t.Errorf("focus %v", focus)
	}

	w.Surfaces, w.Focus = nil, 0
	events = m.SetWindow(w)
	if events[0].Member != "ChildrenChanged" || events[0].Detail != "remove" || events[0].Data.(Ref).Path != added {
		t.Errorf("events %+v", events)
	}
	if m.Has(added) || m.Has(field) {
		t.Error("the surface's objects stay")
	}
	// The paths of what went are not used again.
	w.Surfaces = surface
	m.SetWindow(w)
	if m.Has(added) {
		t.Errorf("%s is used again", added)
	}
}

func TestAWindowThatCloses(t *testing.T) {
	m := New("moseygui", "1")
	m.SetWindow(sample())
	own := driver.Window{Name: "9", Kind: "surface", Title: "hosts", Size: driver.Size{W: 360, H: 240},
		Surfaces: []driver.Surface{{ID: 9, Place: "window", Rect: rect(0, 0, 360, 240), Frame: driver.Frame{Spoken: "local: hosts"}}}}
	events := m.SetWindow(own)
	if len(events) != 1 || events[0].Path != RootPath || events[0].Detail1 != 1 {
		t.Fatalf("events %+v", events)
	}
	events = m.RemoveWindow("9")
	if len(events) != 1 || events[0].Detail != "remove" {
		t.Errorf("events %+v", events)
	}
	if m.RemoveWindow("9") != nil {
		t.Error("a second remove")
	}
}

func TestNamesAndTextChangesAreEvents(t *testing.T) {
	m := New("moseygui", "1")
	w := sample()
	w.Surfaces[0].Root.Children[1].Variant = "shortText"
	w.Surfaces[0].Root.Children[1].Obscured = false
	w.Surfaces[0].Root.Children[1].Children = nil
	w.Surfaces[0].Root.Children[1].Value = "hello world"
	at := 6
	w.Surfaces[0].Root.Children[1].Caret = &at
	m.SetWindow(w)
	field := find(t, m, RoleEntry, "Passphrase")
	w.Surfaces[0].Root.Children[1].Value = "hello there world"
	w.Surfaces[0].Root.Children[1].Text = "Name"
	after := 12
	w.Surfaces[0].Root.Children[1].Caret = &after
	events := m.SetWindow(w)
	want := []Event{
		{Path: field, Interface: EventObject, Member: "PropertyChange", Detail: "accessible-name", Data: "Name"},
		{Path: field, Interface: EventObject, Member: "TextChanged", Detail: "insert", Detail1: 6, Detail2: 6, Data: "there "},
		{Path: field, Interface: EventObject, Member: "TextCaretMoved", Detail1: 12, Data: int32(0)},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %+v", events)
	}
}

// B34: a field's caret and selection come from the tree, as GTK's entry
// gives them, and their changes are events.
func TestAFieldGivesItsCaretAndSelection(t *testing.T) {
	m := New("moseygui", "1")
	w := sample()
	f := &w.Surfaces[0].Root.Children[1]
	f.Variant, f.Obscured, f.Children, f.Value = "shortText", false, nil, "héllo world"
	at := 2
	f.Caret = &at
	m.SetWindow(w)
	field := find(t, m, RoleEntry, "Passphrase")
	if got := get(t, m, field, IfaceText, "CaretOffset"); got != int32(2) {
		t.Errorf("CaretOffset %v", got)
	}
	if got := call(t, m, field, IfaceText, "GetNSelections").Body[0]; got != int32(0) {
		t.Errorf("%v selections with none", got)
	}
	sel := 7
	f.Caret, f.Selection = &sel, &driver.Span{Start: 2, End: 7}
	events := m.SetWindow(w)
	want := []Event{
		{Path: field, Interface: EventObject, Member: "TextCaretMoved", Detail1: 7, Data: int32(0)},
		{Path: field, Interface: EventObject, Member: "TextSelectionChanged", Data: int32(0)},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %+v", events)
	}
	if got := call(t, m, field, IfaceText, "GetNSelections").Body[0]; got != int32(1) {
		t.Errorf("%v selections", got)
	}
	if got := call(t, m, field, IfaceText, "GetSelection", int32(0)).Body; got[0] != int32(2) || got[1] != int32(7) {
		t.Errorf("selection %v", got)
	}
	if got := call(t, m, field, IfaceText, "GetSelection", int32(1)).Body; got[0] != int32(0) || got[1] != int32(0) {
		t.Errorf("a second selection %v", got)
	}
	// A caret past the text is held to it.
	far := 99
	f.Caret, f.Selection = &far, nil
	m.SetWindow(w)
	if got := get(t, m, field, IfaceText, "CaretOffset"); got != int32(11) {
		t.Errorf("CaretOffset %v", got)
	}
}

func TestHiddenComponentsAreLeftOut(t *testing.T) {
	m := New("moseygui", "1")
	w := sample()
	w.Surfaces[0].Root.Children[0].Accessibility = &driver.Accessibility{Hidden: true}
	w.Surfaces[0].Root.Children[2].Accessibility = &driver.Accessibility{Label: "Unlock", Description: "Unlocks the key", Live: "polite"}
	m.SetWindow(w)
	for _, n := range m.nodes {
		if n.name == "Unlock the key" {
			t.Error("a hidden text is there")
		}
	}
	ok := find(t, m, RoleButton, "Unlock")
	if d := get(t, m, ok, IfaceAccessible, "Description"); d != "Unlocks the key" {
		t.Errorf("description %v", d)
	}
	if a := call(t, m, ok, IfaceAccessible, "GetAttributes").Body[0].(map[string]string); a["live"] != "polite" {
		t.Errorf("attributes %v", a)
	}
}

func TestEveryStringIsValidUTF8WithNoNUL(t *testing.T) {
	m := New("mosey\x00gui", "1\xff")
	w := sample()
	w.Title = "bad\xff\x00title"
	w.Surfaces[0].Root.Children[0].Text = "a\x00b"
	m.SetWindow(w)
	for p, n := range m.nodes {
		for _, iface := range n.interfaces() {
			r := call(t, m, p, IfaceProperties, "GetAll", iface)
			for _, s := range strs(reflect.ValueOf(r.Body)) {
				if !validDBus(s) {
					t.Errorf("%s %s: %q", p, iface, s)
				}
			}
		}
	}
}

func TestAPointFindsTheDeepestObjectThatShows(t *testing.T) {
	m := New("moseygui", "1")
	m.SetBus(":1.5")
	m.SetWindow(sample())
	win := m.nodes[RootPath].children[0]
	ok := find(t, m, RoleButton, "OK")
	r := call(t, m, win, IfaceComponent, "GetAccessibleAtPoint", int32(20), int32(520), CoordWindow)
	if r.Body[0].(Ref).Path != ok {
		t.Errorf("at the button: %v", r.Body[0])
	}
	r = call(t, m, ok, IfaceComponent, "GetAccessibleAtPoint", int32(1), int32(1), CoordWindow)
	if r.Body[0].(Ref).Path != NullPath {
		t.Errorf("outside: %v", r.Body[0])
	}
	if !call(t, m, ok, IfaceComponent, "Contains", int32(0), int32(40), CoordParent).Body[0].(bool) {
		t.Error("the button is not at its place in its parent")
	}
}

// A CheckBox is a check box that says its state, and its one action is
// the driver's press on its node, as a click on it (§4.1 of
// docs/plans/base-catalog-and-themes.md).
func TestACheckBoxSaysItsStateAndItsActionPressesIt(t *testing.T) {
	w := sample()
	on := true
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "agree", Node: 15, Kind: "CheckBox", Text: "I agree", Checked: &on, Enabled: true, Rect: rect(10, 550, 120, 24)},
		driver.Component{ID: "news", Node: 16, Kind: "CheckBox", Text: "News", Checked: new(bool), Enabled: true, Rect: rect(140, 550, 120, 24)})
	m := New("moseygui", "1")
	m.SetWindow(w)
	for name, checked := range map[string]bool{"I agree": true, "News": false} {
		p := find(t, m, RoleCheckBox, name)
		w := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		st := States(uint64(w[0]) | uint64(w[1])<<32)
		if !st.Has(StateCheckable) || st.Has(StateChecked) != checked || !st.Has(StateShowing) {
			t.Errorf("%s: the states %v", name, st)
		}
	}
	r := call(t, m, find(t, m, RoleCheckBox, "News"), IfaceAction, "DoAction", int32(0))
	want := driver.Request{Op: driver.OpPress, Window: driver.MainWindow, Surface: 7, HasSurface: true, Node: 16, HasNode: true}
	if r.Act == nil || *r.Act != want {
		t.Errorf("act %+v", r.Act)
	}
}

// A Slider is a focusable slider that shows only with a rect.
func TestASliderIsAFocusableSlider(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "vol", Node: 17, Kind: "Slider", Text: "Volume", Slider: &driver.Range{Value: 3, Max: 10}, Enabled: true, Rect: rect(10, 550, 200, 24)})
	m := New("moseygui", "1")
	m.SetWindow(w)
	p := find(t, m, RoleSlider, "Volume")
	ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
	if st := States(uint64(ws[0]) | uint64(ws[1])<<32); !st.Has(StateFocusable) || !st.Has(StateShowing) {
		t.Errorf("the states %v", st)
	}
}

// A ChoicePicker is a list box whose options are radio buttons, or check
// boxes when the user can choose many. Each says whether it is chosen,
// and its action clicks at its centre.
func TestAChoicePickersOptionsAreRadioButtonsOrCheckBoxes(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "size", Node: 16, Kind: "ChoicePicker", Text: "Size", Variant: "mutuallyExclusive", Enabled: true,
			Rect: rect(10, 550, 200, 60), Choices: []driver.Choice{
				{Label: "Small", Value: "s", Chosen: true, Rect: rect(10, 550, 100, 20)},
				{Label: "Large", Value: "l", Rect: rect(10, 580, 100, 20)},
				{Label: "Hidden", Value: "h"}}},
		driver.Component{ID: "tops", Node: 17, Kind: "ChoicePicker", Text: "Toppings", Variant: "multipleSelection", Enabled: true,
			Rect: rect(10, 620, 200, 30), Choices: []driver.Choice{{Label: "Ham", Value: "ham", Rect: rect(10, 620, 50, 20)}}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	if st := states(find(t, m, RoleListBox, "Toppings")); !st.Has(StateMultiSelectable) || !st.Has(StateFocusable) {
		t.Errorf("Toppings: %v", st)
	}
	if st := states(find(t, m, RoleListBox, "Size")); st.Has(StateMultiSelectable) {
		t.Errorf("Size: %v", st)
	}
	small := find(t, m, RoleRadioButton, "Small")
	if st := states(small); !st.Has(StateChecked) || !st.Has(StateCheckable) || !st.Has(StateShowing) {
		t.Errorf("Small: %v", st)
	}
	if st := states(find(t, m, RoleRadioButton, "Hidden")); st.Has(StateShowing) {
		t.Errorf("a hidden option shows: %v", st)
	}
	find(t, m, RoleCheckBox, "Ham")
	r := call(t, m, find(t, m, RoleRadioButton, "Large"), IfaceAction, "DoAction", int32(0))
	want := driver.Request{Op: driver.OpClick, Window: driver.MainWindow, X: 60, Y: 590, Button: driver.Left}
	if r.Act == nil || *r.Act != want {
		t.Errorf("act %+v", r.Act)
	}
}

// A Tabs is a page tab list of page tabs, each named by its title and
// holding its tab's content, as a desktop's notebook. The active tab is
// selected; the content of another tab does not show; a tab's action
// clicks at its title's centre.
func TestATabsIsAPageTabListOfPageTabsThatHoldTheirContent(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "tabs", Node: 20, Kind: "Tabs", Enabled: true, Selected: true, Rect: rect(10, 550, 200, 48),
			Tabs: []driver.Tab{{Title: "General", Active: true, Rect: rect(10, 550, 100, 48)}, {Title: "About", Rect: rect(110, 550, 100, 48)}},
			Children: []driver.Component{
				{ID: "g", Node: 21, Kind: "Text", Text: "first", Enabled: true},
				{ID: "a", Node: 22, Kind: "Text", Text: "second", Enabled: true}}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	if st := states(find(t, m, RolePageTabList, "")); !st.Has(StateFocusable) {
		t.Errorf("the page tab list: %v", st)
	}
	general, about := find(t, m, RolePageTab, "General"), find(t, m, RolePageTab, "About")
	if st := states(general); !st.Has(StateSelected) || !st.Has(StateSelectable) || !st.Has(StateShowing) {
		t.Errorf("General: %v", st)
	}
	if st := states(about); st.Has(StateSelected) {
		t.Errorf("About: %v", st)
	}
	if m.nodes[find(t, m, RoleLabel, "first")].parent != general || m.nodes[find(t, m, RoleLabel, "second")].parent != about {
		t.Error("a tab's content is not in its page tab")
	}
	if st := states(find(t, m, RoleLabel, "second")); st.Has(StateShowing) {
		t.Errorf("the content of a tab that is not active shows: %v", st)
	}
	r := call(t, m, about, IfaceAction, "DoAction", int32(0))
	want := driver.Request{Op: driver.OpClick, Window: driver.MainWindow, X: 160, Y: 574, Button: driver.Left}
	if r.Act == nil || *r.Act != want {
		t.Errorf("act %+v", r.Act)
	}
}

// A Modal is a panel that holds its trigger. While it is open, a modal
// dialog follows the trigger, with its close button first and then the
// content; the close button's action presses the Modal, which closes
// it. A closed Modal has no dialog, and its own action opens it.
func TestAnOpenModalIsAModalDialogWithItsCloseButtonFirst(t *testing.T) {
	modal := func(open bool) driver.Window {
		w := sample()
		w.Surfaces[0].Root.Children[1].Selected = false
		c := driver.Component{ID: "m", Node: 30, Kind: "Modal", Enabled: true, Selected: open, Open: &open, Rect: rect(10, 550, 80, 30),
			Children: []driver.Component{
				{ID: "b", Node: 31, Kind: "Button", Text: "Rename", Enabled: true, Rect: rect(10, 550, 80, 30)},
				{ID: "c", Node: 32, Kind: "Text", Text: "inside", Enabled: true}}}
		if open {
			c.Dialog, c.Close = rect(100, 440, 300, 150), rect(356, 464, 40, 40)
		}
		w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children, c)
		return w
	}
	m := New("moseygui", "1")
	m.SetWindow(modal(true))
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	dialog := find(t, m, RoleDialog, "")
	if st := states(dialog); !st.Has(StateModal) || !st.Has(StateShowing) {
		t.Errorf("the dialog: %v", st)
	}
	panel := m.nodes[dialog].parent
	if m.nodes[find(t, m, RoleButton, "Rename")].parent != panel {
		t.Error("the trigger is not in the Modal's panel")
	}
	d := m.nodes[dialog]
	closer := find(t, m, RoleButton, "Close")
	if len(d.children) != 2 || d.children[0] != closer || m.nodes[find(t, m, RoleLabel, "inside")].parent != dialog {
		t.Errorf("the dialog holds %v", d.children)
	}
	if st := states(closer); !st.Has(StateFocused) || states(panel).Has(StateFocused) {
		t.Errorf("the close button %v, the panel %v: the selection is on the close button", st, states(panel))
	}
	want := driver.Request{Op: driver.OpPress, Window: driver.MainWindow, Surface: 7, HasSurface: true, Node: 30, HasNode: true}
	if r := call(t, m, closer, IfaceAction, "DoAction", int32(0)); r.Act == nil || *r.Act != want {
		t.Errorf("the close button's act %+v", r.Act)
	}

	m.SetWindow(modal(false))
	if _, ok := findOK(m, RoleDialog, ""); ok {
		t.Error("a closed Modal has a dialog")
	}
	if _, ok := findOK(m, RoleLabel, "inside"); ok {
		t.Error("a closed Modal's content is in the tree")
	}
	panel = m.nodes[find(t, m, RoleButton, "Rename")].parent
	if r := call(t, m, panel, IfaceAction, "DoAction", int32(0)); r.Act == nil || *r.Act != want {
		t.Errorf("the closed Modal's act %+v", r.Act)
	}
}

// findOK is the path of the first object with the role and name, if
// there is one.
func findOK(m *Model, role Role, name string) (string, bool) {
	for p, n := range m.nodes {
		if n.role == role && n.name == name {
			return p, true
		}
	}
	return "", false
}

// A number TextField is an entry of one line. While its text is no
// number it says invalid-entry, and a reader hears the state come and go.
func TestANumberFieldWhoseTextIsNoNumberIsAnInvalidEntry(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "n", Node: 16, Kind: "TextField", Variant: "number", Text: "How many", Value: "2.", Invalid: true,
			Enabled: true, Rect: rect(10, 550, 200, 30)})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	n := find(t, m, RoleEntry, "How many")
	if st := states(n); !st.Has(StateInvalidEntry) || !st.Has(StateSingleLine) || !st.Has(StateEditable) {
		t.Errorf("the states %v", st)
	}
	if got := call(t, m, n, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != "2." {
		t.Errorf("the text %q, want what the user typed", got)
	}
	w.Surfaces[0].Root.Children[3].Value, w.Surfaces[0].Root.Children[3].Invalid = "2.5", false
	events := m.SetWindow(w)
	if st := states(n); st.Has(StateInvalidEntry) {
		t.Errorf("a number is still invalid: %v", st)
	}
	if !strings.Contains(fmtAny(events), "invalid-entry") {
		t.Errorf("no event says the state went: %+v", events)
	}
}

// A longText TextField is a multi-line entry whose text holds its lines
// and tabs as the user typed them.
func TestALongTextFieldIsAMultiLineEntryWithItsLines(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "notes", Node: 16, Kind: "TextField", Variant: "longText", Text: "Notes", Value: "one\n\ttwo",
			Enabled: true, Rect: rect(10, 550, 200, 60)})
	m := New("moseygui", "1")
	m.SetWindow(w)
	n := find(t, m, RoleEntry, "Notes")
	ws := call(t, m, n, IfaceAccessible, "GetState").Body[0].([]uint32)
	if st := States(uint64(ws[0]) | uint64(ws[1])<<32); !st.Has(StateMultiLine) || st.Has(StateSingleLine) {
		t.Errorf("the states %v", st)
	}
	if got := call(t, m, n, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != "one\n\ttwo" {
		t.Errorf("the text %q", got)
	}
}

// A DateTimeInput is a date editor whose text is what its field shows,
// invalid-entry while it does not write, with a button for each day of
// its grid and each arrow. A day's action clicks its centre, and a day
// out of the range is not sensitive and has no action.
func TestADateTimeInputIsADateEditorWithItsDays(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "d", Node: 16, Kind: "DateTimeInput", Text: "When", Value: "2026-12-DD", Invalid: true,
			Enabled: true, Rect: rect(10, 550, 200, 30), Date: &driver.DateField{
				Parts: []string{"year", "month", "day"}, Part: "day", Month: "2026-12", Prev: rect(10, 590, 40, 40),
				Days: []driver.Day{{Day: 1, Enabled: false, Rect: rect(10, 670, 40, 40)}, {Day: 29, Enabled: true, Chosen: true, Rect: rect(50, 670, 40, 40)}},
			}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	n := find(t, m, RoleDateEditor, "When")
	if st := states(n); !st.Has(StateInvalidEntry) || !st.Has(StateEditable) || !st.Has(StateFocusable) {
		t.Errorf("the states %v", st)
	}
	if got := call(t, m, n, IfaceText, "GetText", int32(0), int32(-1)).Body[0]; got != "2026-12-DD" {
		t.Errorf("the text %q", got)
	}
	day := find(t, m, RoleButton, "2026-12-29")
	if st := states(day); !st.Has(StateSelected) || !st.Has(StateSensitive) {
		t.Errorf("the chosen day's states %v", st)
	}
	r := call(t, m, day, IfaceAction, "DoAction", int32(0))
	if r.Act == nil || r.Act.Op != driver.OpClick || r.Act.X != 70 || r.Act.Y != 690 {
		t.Errorf("the day's act %+v", r.Act)
	}
	if st := states(find(t, m, RoleButton, "2026-12-01")); st.Has(StateSensitive) {
		t.Errorf("a day out of the range is sensitive: %v", st)
	}
	if find(t, m, RoleButton, "the month before") == "" {
		t.Error("no arrow")
	}
}

// A ProgressBar is a progress bar that takes no focus and shows only
// with a rect. A determinate one says its value as its description; an
// indeterminate one has no value, and its state says so.
func TestAProgressBarSaysItsValueOrThatItIsIndeterminate(t *testing.T) {
	w := sample()
	quarter := 0.254
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "p", Node: 20, Kind: "ProgressBar", Variant: "determinate", Text: "Copying", Progress: &quarter, Enabled: true, Rect: rect(10, 550, 200, 4)},
		driver.Component{ID: "q", Node: 21, Kind: "ProgressBar", Variant: "indeterminate", Text: "Waiting", Enabled: true})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	p := find(t, m, RoleProgressBar, "Copying")
	if d := m.nodes[p].desc; d != "25%" {
		t.Errorf("the description %q", d)
	}
	if st := states(p); st.Has(StateFocusable) || st.Has(StateIndeterminate) || !st.Has(StateShowing) {
		t.Errorf("the determinate states %v", st)
	}
	q := find(t, m, RoleProgressBar, "Waiting")
	if st := states(q); !st.Has(StateIndeterminate) || st.Has(StateShowing) {
		t.Errorf("the indeterminate states %v: it has no rect", st)
	}
}

// A ColorPicker is a colour chooser named by its label, with its colour
// as its description and its parts as its children: a slider each for
// L, C and h, and the hex entry. It is no stop itself. A value that is
// no colour has invalid-entry, as its swatch has the error edge.
func TestAColorPickerIsAColourChooserWithItsPartsInside(t *testing.T) {
	w := sample()
	part := func(node uint64, kind, text string) driver.Component {
		c := driver.Component{ID: "tint", Node: node, Kind: kind, Text: text, Enabled: true, Rect: rect(10, 550, 200, 24)}
		if kind == "Slider" {
			c.Slider = &driver.Range{Value: 0.5, Max: 1}
		} else {
			c.Value = "#5fe3b8"
		}
		return c
	}
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "tint", Node: 30, Kind: "ColorPicker", Text: "Accent", Value: "#5fe3b8", Enabled: true,
			Children: []driver.Component{part(31, "Slider", "Lightness"), part(32, "Slider", "Chroma"), part(33, "Slider", "Hue"), part(34, "TextField", "Hex")}},
		driver.Component{ID: "bad", Node: 40, Kind: "ColorPicker", Text: "Broken", Value: "red", Invalid: true, Enabled: true})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	p := find(t, m, RoleColorChooser, "Accent")
	if d := m.nodes[p].desc; d != "#5fe3b8" {
		t.Errorf("the description %q", d)
	}
	if st := states(p); st.Has(StateFocusable) || st.Has(StateInvalidEntry) || !st.Has(StateShowing) {
		t.Errorf("the states %v", st)
	}
	for _, name := range []string{"Lightness", "Chroma", "Hue"} {
		if s := find(t, m, RoleSlider, name); m.nodes[s].parent != p {
			t.Errorf("the %s slider is not inside the picker", name)
		}
	}
	if e := find(t, m, RoleEntry, "Hex"); m.nodes[e].parent != p {
		t.Error("the hex entry is not inside the picker")
	}
	if st := states(find(t, m, RoleColorChooser, "Broken")); !st.Has(StateInvalidEntry) {
		t.Errorf("a value that is no colour has the states %v", st)
	}
}

// A FileChooser is a file chooser named by its directory, with its parts
// as its children: the directory's label, the list of rows, each a
// button described as a directory or a file, and the confirm button. A
// chosen file's row is checked; multiple makes it multi-selectable. It
// is no stop itself.
func TestAFileChooserIsAFileChooserWithItsRowsInside(t *testing.T) {
	w := sample()
	on, off := true, false
	row := func(node uint64, text, kind string, checked *bool) driver.Component {
		return driver.Component{ID: "files", Node: node, Kind: "Button", Text: text, Checked: checked, Enabled: true,
			Rect: rect(10, 550, 200, 24), Accessibility: &driver.Accessibility{Label: text, Description: kind}}
	}
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "files", Node: 50, Kind: "FileChooser", Text: "/home/dan/", Variant: "open", Multiple: true, Enabled: true,
			Children: []driver.Component{
				{ID: "files", Node: 51, Kind: "Text", Text: "/home/dan/", Enabled: true},
				{ID: "files", Node: 52, Kind: "List", Enabled: true, Rect: rect(10, 500, 200, 100), Children: []driver.Component{
					row(53, "docs", "directory", nil), row(54, "a.txt", "file", &on), row(55, "b.txt", "file", &off)}},
				{ID: "files", Node: 56, Kind: "Button", Text: "Open", Action: "open", Enabled: true, Rect: rect(10, 610, 60, 24)},
			}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	p := find(t, m, RoleFileChooser, "/home/dan/")
	if st := states(p); st.Has(StateFocusable) || !st.Has(StateMultiSelectable) {
		t.Errorf("the states %v", st)
	}
	docs := find(t, m, RoleButton, "docs")
	if d := m.nodes[docs].desc; d != "directory" || states(docs).Has(StateCheckable) {
		t.Errorf("a directory's row says %q, states %v", d, states(docs))
	}
	a, b := find(t, m, RoleButton, "a.txt"), find(t, m, RoleButton, "b.txt")
	if d := m.nodes[a].desc; d != "file" || !states(a).Has(StateChecked) || !states(b).Has(StateCheckable) || states(b).Has(StateChecked) {
		t.Errorf("the files' rows say %q, states %v and %v", d, states(a), states(b))
	}
	if list := m.nodes[a].parent; m.nodes[list].role != RoleList || m.nodes[list].parent != p {
		t.Error("the rows are not in a list inside the chooser")
	}
}

// A field and a Button with failed checks (ui.md §7, "A check"): the
// field is an invalid entry whose description is its messages, and the
// Button is disabled, with its message too.
func TestAComponentWithFailedChecksSaysSo(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "c", Node: 16, Kind: "TextField", Text: "Code", Invalid: true, Enabled: true, Rect: rect(10, 550, 200, 30),
			Checks: []driver.Check{{Message: "Enter a code", Severity: "error"}, {Message: "Three capitals", Severity: "error"}}},
		driver.Component{ID: "go", Node: 17, Kind: "Button", Text: "Send", Invalid: true, Rect: rect(10, 600, 80, 30),
			Checks: []driver.Check{{Message: "Not yet", Severity: "error"}}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	states := func(p string) States {
		ws := call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)
		return States(uint64(ws[0]) | uint64(ws[1])<<32)
	}
	f := find(t, m, RoleEntry, "Code")
	if st := states(f); !st.Has(StateInvalidEntry) {
		t.Errorf("the field's states %v", st)
	}
	if d := get(t, m, f, IfaceAccessible, "Description"); d != "Enter a code; Three capitals" {
		t.Errorf("the field's description %q", d)
	}
	b := find(t, m, RoleButton, "Send")
	if st := states(b); st.Has(StateEnabled) || st.Has(StateSensitive) {
		t.Errorf("the button's states %v", st)
	}
	if d := get(t, m, b, IfaceAccessible, "Description"); d != "Not yet" {
		t.Errorf("the button's description %q", d)
	}
}

// B36: a TextField's placeholder goes as GTK 4 gives an entry's, the
// attribute placeholder-text, and as the description while the owner
// gives none. The owner's description stays.
func TestAPlaceholderIsThePlaceholderTextAttribute(t *testing.T) {
	w := sample()
	w.Surfaces[0].Root.Children = append(w.Surfaces[0].Root.Children,
		driver.Component{ID: "p", Node: 16, Kind: "TextField", Text: "Name", Placeholder: "Ada Lovelace", Enabled: true, Rect: rect(10, 550, 200, 30)},
		driver.Component{ID: "q", Node: 17, Kind: "TextField", Text: "Mail", Placeholder: "you@example.com", Enabled: true, Rect: rect(10, 590, 200, 30),
			Accessibility: &driver.Accessibility{Label: "Mail", Description: "Where the answer goes"}})
	m := New("moseygui", "1")
	m.SetWindow(w)
	for name, want := range map[string][2]string{"Name": {"Ada Lovelace", "Ada Lovelace"}, "Mail": {"you@example.com", "Where the answer goes"}} {
		n := find(t, m, RoleEntry, name)
		if a := call(t, m, n, IfaceAccessible, "GetAttributes").Body[0].(map[string]string); a["placeholder-text"] != want[0] {
			t.Errorf("%s: attributes %v", name, a)
		}
		if d := get(t, m, n, IfaceAccessible, "Description"); d != want[1] {
			t.Errorf("%s: description %v", name, d)
		}
	}
}
