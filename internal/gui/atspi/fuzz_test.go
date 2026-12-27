package atspi

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/driver"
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

var fuzzKinds = []string{"Column", "Row", "Text", "Button", "TextField", "List", "Eye", "CheckBox", "Unknown"}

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
			ID: "c" + strconv.Itoa(i), Node: uint64(b % 16), Kind: fuzzKinds[int(b)%len(fuzzKinds)],
			Text: text, Enabled: b&1 == 0, Selected: b&2 != 0,
		}
		if b&4 != 0 {
			c.Rect = rect(int(b), i, 10, 10)
		}
		if b&8 != 0 {
			c.Accessibility = &driver.Accessibility{Label: text, Description: title, Hidden: b&16 != 0, Live: "polite"}
		}
		if c.Kind == "TextField" {
			c.Value = marker + value
			if b&32 != 0 {
				c.Obscured = true
			} else {
				c.Variant = "obscured"
			}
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
