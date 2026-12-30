package atspi

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/screen"
)

var fuzzIfaces = []string{IfaceAccessible, IfaceApplication, IfaceComponent, IfaceAction, IfaceText, IfaceProperties, IfaceCache}

// FuzzCall sends the model any call that a process on the bus can make:
// any object, interface, member, signature and arguments. No call
// panics. A refused call gets an *Error, an empty reply and no act, and
// changes nothing. A call that is answered acts only for DoAction and
// GrabFocus, and every string of its reply is valid on D-Bus and holds
// no secret.
func FuzzCall(f *testing.F) {
	f.Add(uint8(3), uint8(0), "GetChildAtIndex", "i", "i", int32(0), int32(-1), uint32(0), "")
	f.Add(uint8(9), uint8(3), "DoAction", "i", "i", int32(0), int32(0), uint32(0), "")
	f.Add(uint8(7), uint8(4), "GetTextAtOffset", "iu", "iu", int32(3), int32(0), uint32(5), "")
	f.Add(uint8(7), uint8(5), "Get", "ss", "ss", int32(0), int32(0), uint32(0), "Name")
	f.Add(uint8(0), uint8(5), "Set", "ssv", "ssi", int32(4), int32(0), uint32(0), "Id")
	f.Add(uint8(5), uint8(2), "GetAccessibleAtPoint", "iiu", "iiu", int32(20), int32(520), uint32(1), "")
	f.Fuzz(func(t *testing.T, pathAt, ifaceAt uint8, member, sig, kinds string, a, b int32, c uint32, s string) {
		m := New("moseygui", "1")
		m.SetBus(":1.5")
		m.SetWindow(sample())
		paths := sortedPaths(m.nodes)
		path := PathPrefix + strconv.Itoa(int(pathAt))
		switch {
		case int(pathAt) < len(paths):
			path = paths[pathAt]
		case pathAt == 255:
			path = CachePath
		}
		iface := s
		if int(ifaceAt) < len(fuzzIfaces) {
			iface = fuzzIfaces[ifaceAt]
		}
		var args []any
		ints := []int32{a, b}
		for i, k := range []byte(kinds) {
			switch k % 4 {
			case 0:
				args = append(args, ints[i%2])
			case 1:
				args = append(args, c)
			case 2:
				args = append(args, s)
			default:
				args = append(args, []byte(s))
			}
			if i > 8 {
				break
			}
		}
		if strings.HasPrefix(kinds, "ss") && len(args) >= 2 {
			// Name a real interface and property often.
			args[0] = iface
		}
		before := m.nodes
		r, err := m.Call(path, iface, member, sig, args)
		if err != nil {
			if _, ok := err.(*Error); !ok {
				t.Fatalf("%T %v", err, err)
			}
			if r.Act != nil || r.Body != nil || m.appID != 0 {
				t.Fatalf("a refused call gave %+v, id %d", r, m.appID)
			}
		} else {
			if r.Act != nil && member != "DoAction" && member != "GrabFocus" {
				t.Fatalf("%s acts: %+v", member, r.Act)
			}
			for _, x := range strs(reflect.ValueOf(r.Body)) {
				if !validDBus(x) || strings.Contains(x, secretText) {
					t.Fatalf("%s gives %q", member, x)
				}
			}
		}
		if reflect.ValueOf(before).UnsafePointer() != reflect.ValueOf(m.nodes).UnsafePointer() {
			t.Fatal("a call rebuilt the objects")
		}
	})
}

// marker starts each obscured value in FuzzTree, and is taken out of
// every other string, so the model must never give it.
const marker = "☃"

var fuzzKinds = []string{"Column", "Row", "Text", "Button", "TextField", "List", "Eye", "CheckBox", "Tabs", "Modal", "DateTimeInput", "ProgressBar", "ColorPicker", "FileChooser", "Unknown"}

// fuzzTree is a window whose surface's tree is made from shape: each
// byte adds a component of some kind, in the last one or beside it, with
// a node key that may be used twice.
func fuzzTree(shape []byte, title, text, value string, focus bool) driver.Window {
	text = strings.ReplaceAll(text, marker, "")
	title = strings.ReplaceAll(title, marker, "")
	root := driver.Component{ID: "root", Node: 1, Kind: "Column", Enabled: true}
	stack := []*driver.Component{&root}
	for i, b := range shape {
		if i > 64 {
			break
		}
		c := driver.Component{
			// The id is the fuzzer's text: no id reaches the bus (B36).
			ID: title + strconv.Itoa(i), Node: uint64(b % 16), Kind: fuzzKinds[int(b)%len(fuzzKinds)],
			Text: text, Enabled: b&1 == 0, Selected: b&2 != 0,
		}
		if b&4 != 0 {
			c.Rect = rect(int(b), i, 10, 10)
		}
		if b&8 != 0 {
			c.Accessibility = &driver.Accessibility{Label: text, Description: title, Hidden: b&16 != 0, Live: "polite"}
		}
		if c.Kind == "TextField" && b&32 != 0 {
			// A placeholder, which goes as an attribute (B36).
			c.Placeholder = title
		}
		if c.Kind == "Tabs" {
			// Fewer, as many or more tabs than the children that come.
			for j := range int(b>>4) % 4 {
				tab := driver.Tab{Title: text, Active: j == int(b)%3}
				if b&32 != 0 {
					tab.Rect = rect(j, i, 10, 10)
				}
				c.Tabs = append(c.Tabs, tab)
			}
		}
		if c.Kind == "Modal" {
			// Open or closed, with or without its dialog's rects, and
			// with fewer, as many or more children than a trigger and
			// a content.
			open := b&32 != 0
			c.Open = &open
			if open && b&16 != 0 {
				c.Dialog, c.Close = rect(i, int(b), 20, 20), rect(i, int(b), 4, 4)
			}
		}
		if c.Kind == "ProgressBar" && b&16 != 0 {
			// Determinate, with a value that may be outside 0 to 1 or
			// no number; else indeterminate.
			v := []float64{0.25, -1, 7, math.NaN()}[int(b>>5)%4]
			c.Progress = &v
		}
		if c.Kind == "ColorPicker" {
			// A colour, or a value that is none, with the error edge;
			// its parts come as the next bytes' components inside it.
			c.Value, c.Invalid = value, b&16 != 0
		}
		if c.Kind == "FileChooser" {
			// A chooser of one or many files, with entries; its parts
			// come as the next bytes' components inside it.
			c.Multiple = b&16 != 0
			c.Choices = []driver.Choice{{Label: text, Value: value, Chosen: b&32 != 0}}
		}
		if c.Kind == "Button" && b&64 != 0 {
			// A file's row of a FileChooser, chosen or not.
			on := b&32 != 0
			c.Checked = &on
			c.Accessibility = &driver.Accessibility{Label: text, Description: "file"}
		}
		if c.Kind == "DateTimeInput" {
			// A field with or without its grid, whose days may have
			// rects or not and be in the range or not. It shows its
			// text, so the value holds no marker.
			c.Value, c.Invalid = strings.ReplaceAll(value, marker, ""), b&32 != 0
			c.Date = &driver.DateField{Parts: []string{"year"}, Part: "year"}
			if b&16 != 0 {
				c.Date.Month = text
				c.Date.Prev = rect(i, 0, 4, 4)
				for d := range int(b>>5) + 1 {
					day := driver.Day{Day: d + 1, Enabled: d%2 == 0, Chosen: d == 1}
					if b&64 != 0 {
						day.Rect = rect(d, i, 4, 4)
					}
					c.Date.Days = append(c.Date.Days, day)
				}
			}
		}
		switch {
		case c.Kind == "TextField" && b&16 != 0 && b&8 == 0 && b&1 != 0:
			// A longText field of lines: it shows its text, so the
			// value holds no marker.
			v := strings.ReplaceAll(value, marker, "")
			c.Variant, c.Value = "longText", v+"\n\t"+v
		case c.Kind == "TextField" && b&16 != 0 && b&8 == 0:
			// A number field, whose text may be no number: it shows
			// its text, so the value holds no marker.
			c.Variant, c.Invalid = "number", b&32 != 0
			c.Value = strings.ReplaceAll(value, marker, "")
		case c.Kind == "TextField":
			c.Value = marker + value
			if b&32 != 0 {
				c.Obscured = true
			} else {
				c.Variant = "obscured"
			}
		}
		if c.Kind == "TextField" && b&2 != 0 {
			// A caret and a selection that may be outside the text.
			at, start, end := int(b)-100, int(b)%7-2, int(b)%13
			c.Caret, c.Selection = &at, &driver.Span{Start: start, End: end}
		}
		parent := stack[len(stack)-1]
		parent.Children = append(parent.Children, c)
		if b&64 != 0 {
			stack = append(stack, &parent.Children[len(parent.Children)-1])
		} else if b&128 != 0 && len(stack) > 1 {
			stack = stack[:len(stack)-1]
		}
	}
	return driver.Window{
		Name: driver.MainWindow, Kind: "session", Title: title, Focused: focus, Focus: 3,
		Size: driver.Size{W: 100, H: 100},
		Bar:  &driver.Bar{Title: title, Kind: "local", Buttons: []driver.Component{{ID: "close", Kind: "WindowButton", Enabled: true}}},
		Surfaces: []driver.Surface{{ID: 3, Place: "bottom", Focus: true, Rect: rect(0, 0, 50, 50),
			Frame: driver.Frame{Spoken: title}, Root: &root}},
	}
}

// FuzzTree builds the model from any tree, then from a second one. The
// objects form one tree, with each child's parent and index right; every
// string is valid on D-Bus; no event names an object that is not there;
// at most one object has the focus; and no obscured value, in the
// objects or in an event, reaches the bus.
func FuzzTree(f *testing.F) {
	f.Add([]byte{4, 0x44, 2, 6, 0x84, 3}, []byte{6, 2}, "title", "text", "secret", true)
	f.Add([]byte{0x46, 0x46, 0x4c, 4}, []byte{}, "t\xff", "a\x00b", "", false)
	// A Tabs of two tabs, with a TextField and a Text in it.
	f.Add([]byte{0x68, 0x04, 0x02}, []byte{0x68, 0x84}, "title", "tab", "secret", true)
	// An open Modal with its rects, a Button trigger and a TextField in
	// its content, then a closed one.
	f.Add([]byte{0x77, 0x0e, 0x04}, []byte{0x40, 0x03}, "title", "dialog", "secret", true)
	// A number field whose text is no number, then one whose text is.
	f.Add([]byte{0x30}, []byte{0x51}, "title", "count", "2.", true)
	// A longText field of two lines.
	f.Add([]byte{0x51}, []byte{0x30}, "title", "notes", "one", true)
	// A DateTimeInput with its grid, then one with only its field.
	f.Add([]byte{0x5e}, []byte{0x46}, "title", "2026-12", "2026-12-29", true)
	// A ColorPicker with a TextField, then one whose value
	// is no colour.
	f.Add([]byte{12, 4}, []byte{26}, "title", "Accent", "#5fe3b8", true)
	// A FileChooser with a List of a chosen file's row, then one of many
	// files.
	f.Add([]byte{14, 5, 99}, []byte{30}, "title", "/home/dan/", "/home/dan/a.txt", true)
	// A TextField with a placeholder, then one without (B36).
	f.Add([]byte{34}, []byte{4}, "Ada Lovelace", "Name", "", true)
	f.Fuzz(func(t *testing.T, shape1, shape2 []byte, title, text, value string, focus bool) {
		m := New("moseygui", "1")
		m.SetBus(":1.5")
		w1 := fuzzTree(shape1, title, text, value, focus)
		events := m.SetWindow(w1)
		check(t, m, events)
		w2 := fuzzTree(shape2, text, title, value+value, !focus)
		events = m.SetWindow(w2)
		check(t, m, events)
		events = m.RemoveWindow(driver.MainWindow)
		check(t, m, events)
		if len(m.nodes) != 1 || len(m.ids) != 0 {
			t.Fatalf("%d objects, %d ids after the window went", len(m.nodes), len(m.ids))
		}
	})
}

func check(t *testing.T, m *Model, events []Event) {
	t.Helper()
	focused := 0
	seen := map[string]bool{}
	var walk func(p string)
	walk = func(p string) {
		if seen[p] {
			t.Fatalf("%s twice", p)
		}
		seen[p] = true
		n := m.nodes[p]
		if n.states.Has(StateFocused) {
			focused++
		}
		if n.field {
			// A field's caret and selection are in its text (B34).
			count := len([]rune(n.text))
			sel := n.selection()
			if c := caret(n, int32(count)); c < 0 || int(c) > count || sel[0] < 0 || sel[1] > count {
				t.Fatalf("%s: caret %d, selection %v of %d characters", p, c, sel, count)
			}
		}
		for i, c := range n.children {
			ch, ok := m.nodes[c]
			if !ok || ch.parent != p || ch.index != int32(i) {
				t.Fatalf("%s's child %d %s is not in place", p, i, c)
			}
			walk(c)
		}
		for _, s := range strs(reflect.ValueOf(*n)) {
			if !validDBus(s) || strings.Contains(s, marker) {
				t.Fatalf("%s holds %q", p, s)
			}
		}
	}
	walk(RootPath)
	if len(seen) != len(m.nodes) {
		t.Fatalf("%d objects, %d in the tree", len(m.nodes), len(seen))
	}
	if focused > 1 {
		t.Fatalf("%d objects have the focus", focused)
	}
	for _, e := range events {
		if !m.Has(e.Path) {
			t.Fatalf("an event of %s, which is not there", e.Path)
		}
		if r, ok := e.Data.(Ref); ok && e.Detail == "add" && !m.Has(r.Path) {
			t.Fatalf("added %s, which is not there", r.Path)
		}
		for _, s := range append(strs(reflect.ValueOf(e.Data)), e.Detail) {
			if !validDBus(s) || strings.Contains(s, marker) {
				t.Fatalf("event %+v", e)
			}
		}
		if !slices.Contains([]string{EventObject, EventWindow}, e.Interface) {
			t.Fatalf("event %+v", e)
		}
	}
}

// fuzzScreen is a screen made from data: each byte adds a cell of some
// kind to the row, or starts the next row. A small alphabet makes two
// screens share their starts and ends often.
func fuzzScreen(data []byte, cx, cy uint8, top uint64) *driver.TerminalScreen {
	s := &driver.TerminalScreen{CursorX: int(cx % (termCols + 2)), CursorY: int(cy%8) - 1, Top: top}
	row := []screen.Cell{}
	// flush ends the row as w says: hard, soft-wrapped, padded, or the
	// padded bit alone, which no screen sends.
	flush := func(w screen.Wrap) {
		for len(row) < termCols {
			row = append(row, screen.Cell{Width: 1})
		}
		if w != 0 {
			for len(s.Wraps) < len(s.Rows) {
				s.Wraps = append(s.Wraps, 0)
			}
			s.Wraps = append(s.Wraps, w)
		}
		s.Rows = append(s.Rows, row)
		row = []screen.Cell{}
	}
	for i, b := range data {
		if i > 256 || len(s.Rows) >= 8 {
			break
		}
		var c []screen.Cell
		switch b % 8 {
		case 0:
			flush(screen.Wrap(b >> 3 % 4))
			continue
		case 1:
			c = []screen.Cell{{Width: 1}}
		case 2:
			c = []screen.Cell{{Text: string(rune('a' + b>>3%3)), Width: 1}}
		case 3:
			c = []screen.Cell{{Text: "漢", Width: 2}, {}}
		case 4:
			c = []screen.Cell{{Text: " ", Width: 1}}
		case 5:
			c = []screen.Cell{{Text: "e\u0301", Width: 1}}
		case 6:
			// No screen holds a control; the text must hold its lines
			// even so.
			c = []screen.Cell{{Text: "\n\x00\xff", Width: 1}}
		default:
			c = []screen.Cell{{Text: "x", Width: 1}}
		}
		if len(row)+len(c) > termCols {
			// A row that the text filled wraps, padded when a wide
			// character did not fit.
			w := screen.WrapSoft
			if len(row) < termCols {
				w |= screen.WrapPadded
			}
			flush(w)
		}
		row = append(row, c...)
	}
	if len(row) > 0 || len(s.Rows) == 0 {
		flush(0)
	}
	return s
}

// FuzzTerminalText shows the terminal any screen, then any other, with
// rows that end hard, soft-wrapped or padded. The
// events of the change are at most one delete and then one insert, and a
// reader that does them on the first text has exactly the second; the
// caret moves with an event only when it changes. A Text call with any
// offset or point gives a place in the text, or none.
func FuzzTerminalText(f *testing.F) {
	f.Add([]byte{2, 2, 0, 7, 4}, []byte{2, 2, 0, 7, 4, 2}, uint8(2), uint8(2), uint8(0), uint8(1), int32(3), int32(40))
	f.Add([]byte{2, 0, 10, 0, 18, 0, 7}, []byte{18, 0, 7, 0, 3, 5}, uint8(1), uint8(4), uint8(2), uint8(4), int32(-1), int32(1<<30))
	f.Add([]byte{3, 3, 6, 0, 0, 1, 1}, []byte{}, uint8(9), uint8(0), uint8(200), uint8(7), int32(5), int32(31))
	f.Fuzz(func(t *testing.T, a, b []byte, cx, cy, shift, cy2 uint8, off, y int32) {
		m := New("moseygui", "1")
		m.SetWindow(termWindow(fuzzScreen(a, cx, cy, 100)))
		p := find(t, m, RoleTerminal, "Terminal on blade")
		before := []rune(textOf(t, m, p))
		caret := get(t, m, p, IfaceText, "CaretOffset").(int32)
		es := textEventsOf(m.SetWindow(termWindow(fuzzScreen(b, cy2, cy2, 100+uint64(shift)))), p)
		now := textOf(t, m, p)
		if got := replay(t, before, es); got != now {
			t.Fatalf("the events %+v take %q to %q, not %q", es, string(before), got, now)
		}
		count := get(t, m, p, IfaceText, "CharacterCount").(int32)
		newCaret := get(t, m, p, IfaceText, "CaretOffset").(int32)
		if newCaret < 0 || newCaret > count {
			t.Fatalf("caret %d of %d", newCaret, count)
		}
		var moved []Event
		for i, e := range es {
			if e.Member == "TextCaretMoved" {
				if i != len(es)-1 {
					t.Fatalf("the caret moved before the text changed: %+v", es)
				}
				moved = append(moved, e)
			}
		}
		if (newCaret != caret) != (len(moved) == 1) || (len(moved) == 1 && moved[0].Detail1 != newCaret) {
			t.Fatalf("caret %d to %d with %+v", caret, newCaret, moved)
		}
		for _, x := range []int32{off, y, 0, 10, 13} {
			r := call(t, m, p, IfaceText, "GetOffsetAtPoint", x, y, CoordWindow).Body[0].(int32)
			if r < -1 || r > count {
				t.Fatalf("(%d, %d) is offset %d of %d", x, y, r, count)
			}
		}
		call(t, m, p, IfaceText, "GetCharacterExtents", off, CoordParent)
		call(t, m, p, IfaceText, "GetRangeExtents", off, y, CoordScreen)
		for _, bt := range []uint32{BoundaryChar, BoundaryWordStart, BoundaryLineStart} {
			b := call(t, m, p, IfaceText, "GetTextAtOffset", off, bt).Body
			if s, e := b[1].(int32), b[2].(int32); s < 0 || e < s || e > count {
				t.Fatalf("piece %v of %d", b, count)
			}
		}
	})
}
