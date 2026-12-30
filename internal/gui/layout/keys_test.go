package layout

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// keyed is a remote surface with seq 9 and the given mosey_keys object.
func keyed(t *testing.T, keys string) *a2ui.Surface {
	t.Helper()
	line := `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog +
		`,"components":[{"id":"root","component":"Text","text":"x"}],"metadata":{"extensions":{"mosey_keys":` + keys + `}}}}` + "\n"
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		t.Fatalf("CheckJSONLine: %v", err)
	}
	s, err := a2ui.NewSurface(9, m)
	if err != nil {
		t.Fatalf("NewSurface: %v", err)
	}
	return s
}

func TestKeyNameGivesEachPressItsOneNameInTheGrammar(t *testing.T) {
	for _, c := range []struct {
		m    Mods
		name string
		want string
	}{
		{Ctrl | Shift, "N", "Ctrl+Shift+N"},
		{Shift | Ctrl, "Tab", "Ctrl+Shift+Tab"},
		{Super | Alt | Shift | Ctrl, "F12", "Ctrl+Shift+Alt+Super+F12"},
		{0, "Space", "Space"},
		{Ctrl, "=", "Ctrl+="},
		// The character holds the Shift state: Shift+= is "+".
		{Ctrl | Shift, "+", "Ctrl++"},
		{Shift, "!", "!"},
		{Ctrl | Shift, "0", "Ctrl+0"},
		{Shift, "PageUp", "Shift+PageUp"},
	} {
		got, ok := KeyName(c.m, c.name)
		if !ok || got != c.want {
			t.Errorf("KeyName(%b, %q) = %q, %v; want %q", c.m, c.name, got, ok, c.want)
		}
		if !a2ui.ValidKey(got) {
			t.Errorf("%q is outside the grammar", got)
		}
	}
}

func TestKeyNameRefusesANameOutsideTheGrammar(t *testing.T) {
	for _, name := range []string{"", "a", "é", "⏎", "Ctrl", "Shift+A", "F13", "Insert"} {
		if k, ok := KeyName(Ctrl, name); ok {
			t.Errorf("KeyName(Ctrl, %q) = %q", name, k)
		}
	}
}

// ui.md §12: the built-in layouts bind today's keys to the local actions,
// and they are checked first: before the terminal and before a surface
// with the focus.
func TestTheLayoutsKeysAreCheckedFirst(t *testing.T) {
	l := Builtin(Combined)
	s := keyed(t, `{"Ctrl+R":{"event":{"name":"refresh"}}}`)
	for k, want := range map[string]string{
		"Ctrl+Shift+N": ActNewWindow, "Ctrl+=": ActZoomIn, "Ctrl++": ActZoomIn,
		"Ctrl+-": ActZoomOut, "Ctrl+0": ActZoomReset, "Ctrl+Shift+C": ActCopy,
		"Ctrl+Shift+V": ActPaste, "Ctrl+Shift+F": ActFind, "Shift+PageUp": ActPageUp,
		"Shift+PageDown": ActPageDown, "Ctrl+Tab": ActFocusNext, "Ctrl+Shift+Tab": ActFocusPrevious,
	} {
		for _, focused := range []*a2ui.Surface{nil, s} {
			d, a := l.Route(k, focused, true, false)
			if d != ToLocal || a.Name != want {
				t.Errorf("%s with focus %v goes to %v %q; want the local action %q", k, focused != nil, d, a.Name, want)
			}
		}
	}
	if _, ok := Builtin(Separate).LocalKey("Ctrl+Tab"); ok {
		t.Error("separate binds Ctrl+Tab: the window manager moves the focus there")
	}
}

func TestAKeyThatNoBindingTakesGoesToTheTerminalWithoutASurfaceFocus(t *testing.T) {
	l := Builtin(Separate)
	for _, k := range []string{"A", "Ctrl+C", "Enter", ""} {
		if d, _ := l.Route(k, nil, true, false); d != ToTerminal {
			t.Errorf("%q goes to %v", k, d)
		}
	}
}

// Step 26 (8): the order of keys is the layout's, then the focused
// widget's, then the surface's mosey_keys.
func TestTheLayoutsKeysComeFirstThenTheSelectionThenTheSurfaces(t *testing.T) {
	l := Builtin(Combined)
	s := keyed(t, `{"Enter":{"event":{"name":"yes"}},"Ctrl+Tab":{"event":{"name":"steal"}}}`)
	if d, _ := l.Route("Enter", s, true, true); d != ToWidget {
		t.Errorf("Enter that the selection takes goes to %v", d)
	}
	if d, a := l.Route("Enter", s, true, false); d != ToSurface || a.Name != "yes" {
		t.Errorf("Enter that the selection does not take goes to %v %q", d, a.Name)
	}
	if d, _ := l.Route("Ctrl+Tab", s, true, true); d != ToLocal {
		t.Errorf("the layout's key goes to %v", d)
	}
	if d, _ := l.Route("Enter", nil, true, true); d != ToTerminal {
		t.Errorf("with no surface focused, Enter goes to %v", d)
	}
}

// ui.md §12: the focused surface's binding gives its A2UI action; a key
// that it does not bind goes nowhere, not to the terminal.
func TestAFocusedSurfaceTakesItsBindingsAndTheTerminalGetsNoKey(t *testing.T) {
	l := Builtin(Combined)
	s := keyed(t, `{"Ctrl+R":{"event":{"name":"refresh","context":{"n":1}}}}`)
	d, a := l.Route("Ctrl+R", s, true, false)
	if d != ToSurface || a.Name != "refresh" || len(a.Context) != 1 {
		t.Errorf("Ctrl+R goes to %v %+v", d, a)
	}
	if d, _ := l.Route("A", s, true, false); d != ToNothing {
		t.Errorf("an unbound key goes to %v", d)
	}
	if d, _ := l.Route("", s, true, false); d != ToNothing {
		t.Errorf("a key outside the grammar goes to %v", d)
	}
}

// ui.md §12: no surface gets keys without the focus.
func TestNoSurfaceGetsKeysWithoutTheFocus(t *testing.T) {
	l := Builtin(Combined)
	if d, _ := l.Route("Ctrl+R", nil, true, false); d != ToTerminal {
		t.Errorf("in a session's window the key goes to %v", d)
	}
	if d, _ := l.Route("Ctrl+R", nil, false, false); d != ToNothing {
		t.Errorf("in a surface's own window with no focus the key goes to %v", d)
	}
}

// ui.md §12: a surface cannot bind a key that the layout uses, so the
// binding is dropped, and the key goes to the local action.
func TestASurfaceCannotBindAKeyThatTheLayoutUses(t *testing.T) {
	l := Builtin(Combined)
	s := keyed(t, `{"Ctrl+Tab":{"event":{"name":"steal"}},"Ctrl+Shift+V":{"event":{"name":"steal"}},"Ctrl+R":{"event":{"name":"refresh"}}}`)
	keep, dropped := l.SurfaceKeys(s)
	if !slices.Equal(dropped, []string{"Ctrl+Shift+V", "Ctrl+Tab"}) {
		t.Errorf("dropped %q", dropped)
	}
	if len(keep) != 1 || keep[0].Key != "Ctrl+R" {
		t.Errorf("kept %+v", keep)
	}
	// A surface's own window acts on the layout's keys too (step 26
	// (5)), so the surface cannot have the key there either.
	if d, a := l.Route("Ctrl+Tab", s, false, false); d != ToLocal || a.Name != ActFocusNext {
		t.Errorf("a layout key in a surface's own window goes to %v %q", d, a.Name)
	}
	if d, a := l.Route("Ctrl+R", s, false, false); d != ToSurface || a.Name != "refresh" {
		t.Errorf("Ctrl+R in a surface's own window goes to %v %q", d, a.Name)
	}
}

// ui.md §12: the local layout's actions come from the fixed set, so a
// file that names another is refused, in mosey_keys and in a Button.
func TestALayoutThatNamesAnActionOutsideTheLocalSetIsRefused(t *testing.T) {
	for name, file := range map[string]string{
		"keys": create(`"mosey_keys":{"Ctrl+R":{"event":{"name":"refresh"}}}`, terminal("root")),
		"button": create("", column("root", "t", "b"), terminal("t"),
			`{"id":"b","component":"Button","child":"l","action":{"event":{"name":"refresh"}}}`, `{"id":"l","component":"Text","text":"r"}`),
		// A call, A2UI's functionCall form, is no local action either.
		"a key's call": create(`"mosey_keys":{"Ctrl+O":{"functionCall":{"@call":"openUrl","args":{"url":"https://example.com/"}}}}`, terminal("root")),
		"a button's call": create("", column("root", "t", "b"), terminal("t"),
			`{"id":"b","component":"Button","child":"l","action":{"functionCall":{"@call":"openUrl","args":{"url":"https://example.com/"}}}}`, `{"id":"l","component":"Text","text":"r"}`),
	} {
		_, err := Parse(strings.NewReader(file))
		if !errors.Is(err, errLayout) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok := create(`"mosey_keys":{"Ctrl+R":{"event":{"name":"zoomReset"}}}`, column("root", "t", "b"), terminal("t"),
		`{"id":"b","component":"Button","child":"l","action":{"event":{"name":"newWindow"}}}`, `{"id":"l","component":"Text","text":"r"}`)
	if _, err := Parse(strings.NewReader(ok)); err != nil {
		t.Errorf("local actions are refused: %v", err)
	}
}

// ui.md §12: a single character that is not a letter holds its Shift, so
// no press gives Shift with it. Every name that KeyName gives is
// reachable, and the local layout refuses a binding that is not.
func TestABindingOfShiftWithACharacterThatHoldsItIsUnreachableAndTheLayoutRefusesIt(t *testing.T) {
	for k, want := range map[string]bool{
		"Ctrl+Shift+=": false, "Shift+1": false, "Ctrl+Shift++": false, "Shift++": false,
		"Ctrl++": true, "+": true, "Ctrl+Shift+N": true, "Shift+PageUp": true,
		"Ctrl+Shift+Tab": true, "Ctrl+=": true, "Shift+Space": true,
	} {
		if got := Reachable(k); got != want {
			t.Errorf("Reachable(%q) = %v; want %v", k, got, want)
		}
	}
	for _, m := range []Mods{0, Shift, Ctrl | Shift, Ctrl | Shift | Alt | Super} {
		for _, name := range []string{"=", "+", "1", "N", "Tab", "Space"} {
			if k, ok := KeyName(m, name); ok && !Reachable(k) {
				t.Errorf("KeyName gives %q, which Reachable refuses", k)
			}
		}
	}
	file := create(`"mosey_keys":{"Ctrl+Shift+=":{"event":{"name":"zoomIn"}}}`, terminal("root"))
	if _, err := Parse(strings.NewReader(file)); !errors.Is(err, errLayout) {
		t.Errorf("a binding that no press gives is accepted: %v", err)
	}
}

// ui.md §12: focusNext goes from the terminal through each surface in the
// order that the last frame drew them, and round to the terminal again;
// focusPrevious goes the other way.
func TestFocusNextGoesThroughTheTerminalAndEachSurfaceInDrawingOrder(t *testing.T) {
	var f Focus
	for _, seq := range []uint64{5, 2, 8} {
		f.Show(seq)
	}
	f.EndFrame()
	var got []uint64
	for range 4 {
		if !f.Cycle(false) {
			t.Fatal("focusNext did not move the focus")
		}
		got = append(got, f.At())
	}
	if !slices.Equal(got, []uint64{5, 2, 8, NoSurface}) {
		t.Errorf("focusNext goes %v", got)
	}
	got = got[:0]
	for range 4 {
		f.Cycle(true)
		got = append(got, f.At())
	}
	if !slices.Equal(got, []uint64{8, 2, 5, NoSurface}) {
		t.Errorf("focusPrevious goes %v", got)
	}
}

func TestFocusNextWithNoSurfaceLeavesTheFocusWithTheTerminal(t *testing.T) {
	var f Focus
	f.EndFrame()
	if f.Cycle(false) || f.Cycle(true) || f.At() != NoSurface {
		t.Errorf("the focus moved to %d", f.At())
	}
}

// A surface that went is no stop: the cycle is the last frame's.
func TestFocusNextSkipsASurfaceThatWent(t *testing.T) {
	var f Focus
	f.Show(1)
	f.Show(2)
	f.EndFrame()
	f.Show(2)
	f.EndFrame()
	f.Cycle(false)
	if f.At() != 2 {
		t.Errorf("focusNext gave %d; want 2", f.At())
	}
}
