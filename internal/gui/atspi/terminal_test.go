package atspi

import (
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/screen"
)

// termCols is the width of each test screen.
const termCols = 10

// cellsOf is the row s, termCols wide: a wide character takes its cell
// and the next one.
func cellsOf(s string) []screen.Cell {
	row := make([]screen.Cell, 0, termCols)
	for _, r := range s {
		w, ok := predict.Width(r)
		if !ok {
			w = 1
		}
		c := screen.Cell{Text: string(r), Width: uint8(w)}
		if r == ' ' {
			c.Text = ""
		}
		row = append(row, c)
		if w == 2 {
			row = append(row, screen.Cell{})
		}
	}
	for len(row) < termCols {
		row = append(row, screen.Cell{Width: 1})
	}
	return row
}

// termScreen is the rows with the cursor at (x, y), the view's top row
// numbered top.
func termScreen(rows []string, x, y int, top uint64) *driver.TerminalScreen {
	s := &driver.TerminalScreen{CursorX: x, CursorY: y, Top: top}
	for _, r := range rows {
		s.Rows = append(s.Rows, cellsOf(r))
	}
	return s
}

// termWindow is a session's window with the keys on the terminal, which
// shows s: cells 8 by 16 pixels from (6, 30), with a margin of 4.
func termWindow(s *driver.TerminalScreen) driver.Window {
	term := &driver.Terminal{Rect: driver.Rect{X: 6, Y: 30, W: 4 + 8*termCols + 4, H: 16 * len(s.Rows)}, Cols: termCols, Rows: len(s.Rows), Side: 4, Screen: s}
	term.Cell.W, term.Cell.H = 8, 16
	return driver.Window{
		Name: driver.MainWindow, Kind: "session", Title: "t", Focused: true, Focus: 0,
		Size: driver.Size{W: 200, H: 300},
		Bar: &driver.Bar{
			Hops: []driver.Hop{{Name: "blade", Role: "host"}}, Kind: "local", Title: "t", Height: 30,
		},
		Terminal: term,
		Layout:   []driver.Component{{ID: "root", Node: 1, Kind: "Terminal", Enabled: true}},
	}
}

// termModel is a model of the window that shows s, and the terminal's
// path.
func termModel(t *testing.T, s *driver.TerminalScreen) (*Model, string) {
	m := New("moseygui", "1")
	m.SetWindow(termWindow(s))
	return m, find(t, m, RoleTerminal, "Terminal on blade")
}

func textOf(t *testing.T, m *Model, p string) string {
	t.Helper()
	return call(t, m, p, IfaceText, "GetText", int32(0), int32(-1)).Body[0].(string)
}

func TestTheTerminalsTextIsItsRowsWithALineFeedAfterEachThatEndsHard(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"$ ls", "a  b", "", ""}, 0, 3, 0))
	if got := textOf(t, m, p); got != "$ ls\na  b\n\n" {
		t.Errorf("text %q", got)
	}
	if got := get(t, m, p, IfaceText, "CharacterCount"); got != int32(11) {
		t.Errorf("count %v", got)
	}
	if !slices.Contains(call(t, m, p, IfaceAccessible, "GetInterfaces").Body[0].([]string), IfaceText) {
		t.Error("the terminal has no Text interface")
	}
}

func TestEachRowLosesItsTrailingBlanksButTheCursorsRowKeepsThoseBeforeTheCursor(t *testing.T) {
	cases := []struct {
		name  string
		x     int
		want  string
		caret int32
	}{
		{"after the prompt", 2, "a\n$ ", 4},
		{"past the text", 5, "a\n$    ", 7},
		{"on the text", 0, "a\n$", 2},
		{"after the last column", termCols, "a\n$         ", 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := termScreen([]string{"a  ", "$ "}, c.x, 1, 0)
			// A space in a cell is a blank too.
			s.Rows[0][2].Text = " "
			m, p := termModel(t, s)
			if got := textOf(t, m, p); got != c.want {
				t.Errorf("text %q, want %q", got, c.want)
			}
			if got := get(t, m, p, IfaceText, "CaretOffset"); got != c.caret {
				t.Errorf("caret %v, want %d", got, c.caret)
			}
		})
	}
}

func TestAWideCharacterIsOneCharacterAndItsRightHalfAddsNothing(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"漢x"}, 1, 0, 0))
	if got := textOf(t, m, p); got != "漢x" {
		t.Fatalf("text %q", got)
	}
	// The cursor on the right half is on the wide character.
	if got := get(t, m, p, IfaceText, "CaretOffset"); got != int32(0) {
		t.Errorf("caret %v", got)
	}
	b := call(t, m, p, IfaceText, "GetCharacterExtents", int32(0), CoordWindow).Body
	if b[0] != int32(10) || b[1] != int32(30) || b[2] != int32(16) || b[3] != int32(16) {
		t.Errorf("the wide character's extents %v", b)
	}
	b = call(t, m, p, IfaceText, "GetCharacterExtents", int32(1), CoordWindow).Body
	if b[0] != int32(26) || b[2] != int32(8) {
		t.Errorf("the next character's extents %v", b)
	}
	if got := call(t, m, p, IfaceText, "GetOffsetAtPoint", int32(19), int32(35), CoordWindow).Body[0]; got != int32(0) {
		t.Errorf("the wide character's right half is offset %v", got)
	}
}

func TestEachRowHasOneYAndAPointFindsItsCharacter(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"ab", "cd"}, 0, 1, 0))
	cases := []struct {
		x, y int32
		want int32
	}{
		{10, 30, 0},
		{18, 45, 1},
		{11, 46, 3},
		{60, 47, 5}, // past the second row's text: its end
		{60, 31, 2}, // past the first row's text: its line feed
		{7, 31, 0},  // in the margin: the nearest cell
		{0, 0, -1},  // outside the terminal
	}
	for _, c := range cases {
		if got := call(t, m, p, IfaceText, "GetOffsetAtPoint", c.x, c.y, CoordWindow).Body[0]; got != c.want {
			t.Errorf("(%d, %d) is offset %v, want %d", c.x, c.y, got, c.want)
		}
	}
	b := call(t, m, p, IfaceText, "GetCharacterExtents", int32(4), CoordWindow).Body
	if b[1] != int32(46) || b[3] != int32(16) {
		t.Errorf("the second row's y %v", b)
	}
	b = call(t, m, p, IfaceText, "GetRangeExtents", int32(0), int32(5), CoordWindow).Body
	if b[0] != int32(10) || b[1] != int32(30) || b[2] != int32(16) || b[3] != int32(32) {
		t.Errorf("the range's extents %v", b)
	}
}

func TestHostileOffsetsAndPointsReadNothingOutsideTheText(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"ab"}, 0, 0, 0))
	zero := []any{int32(0), int32(0), int32(0), int32(0)}
	for _, off := range []int32{-1, 3, 1 << 30, -1 << 31} {
		if b := call(t, m, p, IfaceText, "GetCharacterExtents", off, CoordWindow).Body; !slices.Equal(b, zero) {
			t.Errorf("extents of %d: %v", off, b)
		}
	}
	if b := call(t, m, p, IfaceText, "GetRangeExtents", int32(2), int32(0), CoordWindow).Body; !slices.Equal(b, zero) {
		t.Errorf("a range that ends before it starts: %v", b)
	}
	if got := call(t, m, p, IfaceText, "GetOffsetAtPoint", int32(-1<<31), int32(1<<30), CoordParent).Body[0]; got != int32(-1) {
		t.Errorf("a point far outside: %v", got)
	}
	for _, member := range []string{"GetCharacterExtents", "GetOffsetAtPoint"} {
		args := []any{int32(0), uint32(9)}
		if member == "GetOffsetAtPoint" {
			args = []any{int32(0), int32(0), uint32(9)}
		}
		sig := map[string]string{"GetCharacterExtents": "iu", "GetOffsetAtPoint": "iiu"}[member]
		if _, err := m.Call(p, IfaceText, member, sig, args); err == nil {
			t.Errorf("%s took a coordinate type that is not there", member)
		}
	}
}

func TestTheTerminalTextsLinesAndWordsAreAsOrcaReadsThem(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"$ echo hi", "hi"}, 2, 1, 0))
	b := call(t, m, p, IfaceText, "GetTextAtOffset", int32(4), BoundaryLineStart).Body
	if b[0] != "$ echo hi\n" || b[1] != int32(0) || b[2] != int32(10) {
		t.Errorf("line %v", b)
	}
	b = call(t, m, p, IfaceText, "GetStringAtOffset", int32(11), GranularityLine).Body
	if b[0] != "hi" || b[1] != int32(10) || b[2] != int32(12) {
		t.Errorf("the cursor's line %v", b)
	}
	b = call(t, m, p, IfaceText, "GetStringAtOffset", int32(3), GranularityWord).Body
	if b[0] != "echo" || b[1] != int32(2) || b[2] != int32(6) {
		t.Errorf("word %v", b)
	}
	b = call(t, m, p, IfaceText, "GetStringAtOffset", int32(7), GranularityChar).Body
	if b[0] != "h" || b[1] != int32(7) || b[2] != int32(8) {
		t.Errorf("char %v", b)
	}
}

func TestTheTerminalIsTheFocusedObjectWhenItHasTheKeys(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"$"}, 1, 0, 0))
	st := States(call(t, m, p, IfaceAccessible, "GetState").Body[0].([]uint32)[0])
	for _, want := range []State{StateFocused, StateFocusable, StateMultiLine} {
		if !st.Has(want) {
			t.Errorf("the terminal lacks %s", stateNames[want])
		}
	}
	if call(t, m, p, IfaceAccessible, "GetRole").Body[0] != uint32(RoleTerminal) {
		t.Error("the terminal's role")
	}
}

// textEventsOf is the TextChanged and TextCaretMoved events of path.
func textEventsOf(events []Event, path string) []Event {
	var out []Event
	for _, e := range events {
		if e.Path == path && (e.Member == "TextChanged" || e.Member == "TextCaretMoved") {
			out = append(out, e)
		}
	}
	return out
}

// eventsAfter sets the window to show s after the model's screen, and
// gives the terminal's text events.
func eventsAfter(m *Model, p string, s *driver.TerminalScreen) []Event {
	return textEventsOf(m.SetWindow(termWindow(s)), p)
}

func TestTheCaretMovesOnlyWhenTheCursorDoes(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"$ "}, 2, 0, 0))
	if es := eventsAfter(m, p, termScreen([]string{"$ "}, 2, 0, 0)); len(es) != 0 {
		t.Errorf("events with no change: %+v", es)
	}
	es := eventsAfter(m, p, termScreen([]string{"$ l"}, 3, 0, 0))
	want := []Event{
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "insert", Detail1: 2, Detail2: 1, Data: "l"},
		{Path: p, Interface: EventObject, Member: "TextCaretMoved", Detail1: 3, Data: int32(0)},
	}
	if !slices.Equal(es, want) {
		t.Errorf("events %+v, want %+v", es, want)
	}
	// The cursor moves back over the text: the caret moves, the text
	// does not change.
	es = eventsAfter(m, p, termScreen([]string{"$ l"}, 2, 0, 0))
	if len(es) != 1 || es[0].Member != "TextCaretMoved" || es[0].Detail1 != 2 {
		t.Errorf("events %+v", es)
	}
}

func TestAChangeInPlaceIsOneDeleteAndOneInsertBetweenTheCommonStartAndEnd(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"one", "$ cat", "x"}, 0, 2, 0))
	es := eventsAfter(m, p, termScreen([]string{"one", "$ dog", "x"}, 0, 2, 0))
	want := []Event{
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "delete", Detail1: 6, Detail2: 3, Data: "cat"},
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "insert", Detail1: 6, Detail2: 3, Data: "dog"},
	}
	if !slices.Equal(es, want) {
		t.Errorf("events %+v, want %+v", es, want)
	}
}

func TestLinesThatScrollOffAreDeletedFromTheTopAndOnlyTheNewOutputIsInserted(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"a", "b", "$ ls"}, 4, 2, 7))
	es := eventsAfter(m, p, termScreen([]string{"$ ls", "out", "$ "}, 2, 2, 9))
	want := []Event{
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "delete", Detail1: 0, Detail2: 4, Data: "a\nb\n"},
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "insert", Detail1: 4, Detail2: 7, Data: "\nout\n$ "},
		{Path: p, Interface: EventObject, Member: "TextCaretMoved", Detail1: 11, Data: int32(0)},
	}
	if !slices.Equal(es, want) {
		t.Errorf("events %+v, want %+v", es, want)
	}
}

func TestAScrollThatChangesTheRowsThatStayFallsBackToTheCommonStartAndEnd(t *testing.T) {
	m, p := termModel(t, termScreen([]string{"a", "b", "c"}, 0, 2, 0))
	// A clear and a redraw, while the history grew: "b" did not stay.
	es := eventsAfter(m, p, termScreen([]string{"x", "y", "c"}, 0, 2, 1))
	got := replay(t, []rune("a\nb\nc"), es)
	if got != "x\ny\nc" {
		t.Errorf("the events give %q", got)
	}
}

// Local echo's predictions are in the text, as the window draws them
// [D: Dan, 2026-12-28]. Under echo off nothing is predicted, so a
// password typed at the prompt never reaches the text: not until the
// server echoes it, and the server echoes nothing.
func TestAPasswordTypedWithEchoOffNeverReachesTheText(t *testing.T) {
	grid := func(text string, x int, ack uint64, echoOff bool) *screen.Grid {
		g := screen.NewGrid(termCols, 1)
		for i, c := range cellsOf(text) {
			g.SetCell(i, 0, c)
		}
		g.Cursor = screen.Cursor{X: x, Visible: true}
		g.EchoAck, g.EchoApplied = ack, ack
		g.EchoOff = echoOff
		return g
	}
	shown := func(g *screen.Grid) *driver.TerminalScreen {
		return &driver.TerminalScreen{Rows: [][]screen.Cell{g.Row(0)}, CursorX: g.Cursor.X}
	}
	e := predict.New(predict.Config{Mode: predict.Always})
	e.SetRTT(200 * time.Millisecond)
	e.Frame(grid("$ ", 2, 0, false))
	e.Key(1, []byte("l"))
	e.Frame(grid("$ l", 3, 1, false))
	// With echo on, a key shows at once: the prediction is in the text.
	e.Key(2, []byte("s"))
	m, p := termModel(t, shown(e.Overlay()))
	if got := textOf(t, m, p); got != "$ ls" {
		t.Fatalf("a predicted key is not in the text: %q", got)
	}
	// sudo asks for the password: echo is off.
	e.Frame(grid("Password: ", 10, 3, true))
	m.SetWindow(termWindow(shown(e.Overlay())))
	for i, k := range []string{"h", "u", "n"} {
		e.Key(uint64(4+i), []byte(k))
		es := eventsAfter(m, p, shown(e.Overlay()))
		if got := textOf(t, m, p); got != "Password: " {
			t.Fatalf("a key typed with echo off is in the text: %q", got)
		}
		for _, ev := range es {
			if ev.Member == "TextChanged" {
				t.Fatalf("a key typed with echo off made an event: %+v", ev)
			}
		}
	}
	// The server's frame after the keys: no echo.
	e.Frame(grid("Password: ", 10, 6, true))
	if es := eventsAfter(m, p, shown(e.Overlay())); len(es) != 0 {
		t.Fatalf("events %+v", es)
	}
}

// replay is the text t with the TextChanged events done, as a screen
// reader that follows them has it. It checks the events' shape too: at
// most one delete, then at most one insert, each with its length, and a
// delete that names the text it took.
func replay(t testing.TB, text []rune, es []Event) string {
	t.Helper()
	inserted, deleted := false, false
	for _, e := range es {
		if e.Member != "TextChanged" {
			continue
		}
		data := []rune(e.Data.(string))
		off := int(e.Detail1)
		if int(e.Detail2) != len(data) || len(data) == 0 {
			t.Fatalf("event %+v has the length %d", e, len(data))
		}
		switch e.Detail {
		case "delete":
			if deleted || inserted {
				t.Fatalf("a delete after a delete or an insert: %+v", es)
			}
			deleted = true
			if off < 0 || off+len(data) > len(text) || string(text[off:off+len(data)]) != string(data) {
				t.Fatalf("delete %+v of %q", e, string(text))
			}
			text = append(text[:off:off], text[off+len(data):]...)
		case "insert":
			if inserted {
				t.Fatalf("two inserts: %+v", es)
			}
			inserted = true
			if off < 0 || off > len(text) {
				t.Fatalf("insert %+v into %q", e, string(text))
			}
			text = append(text[:off:off], append(data, text[off:]...)...)
		default:
			t.Fatalf("event %+v", e)
		}
	}
	return string(text)
}
