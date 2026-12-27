package atspibus

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/atspi"
	"github.com/danielbodart/mosey/internal/gui/driver"
)

func rect(x, y, w, h int) *driver.Rect { return &driver.Rect{X: x, Y: y, W: w, H: h} }

// question is a window with one surface: an obscured field, whose tree
// value is wrongly its text, and an OK button.
func question(selected int) driver.Window {
	field := driver.Component{ID: "pass", Node: 2, Kind: "TextField", Variant: "obscured", Text: "Passphrase",
		Value: "hunter2", Obscured: true, Enabled: true, Rect: rect(0, 0, 100, 20), Selected: selected == 0}
	ok := driver.Component{ID: "ok", Node: 3, Kind: "Button", Text: "OK", Enabled: true, Rect: rect(0, 30, 50, 20), Selected: selected == 1}
	return driver.Window{
		Name: "4", Kind: "surface", Title: "passphrase", Focused: true, Focus: 4, Size: driver.Size{W: 200, H: 100},
		Surfaces: []driver.Surface{{ID: 4, Place: "window", Focus: true, Rect: rect(0, 0, 200, 100),
			Frame: driver.Frame{Kind: "local", Spoken: "local: passphrase"},
			Root:  &driver.Component{ID: "col", Node: 1, Kind: "Column", Enabled: true, Children: []driver.Component{field, ok}}}},
	}
}

// target records each act, and answers with err.
type target struct {
	mu   sync.Mutex
	acts []driver.Request
	err  error
	// hold, when set, keeps each act until it is closed.
	hold    chan struct{}
	started chan struct{}
}

func (t *target) Act(r driver.Request) error {
	t.mu.Lock()
	started, hold := t.started, t.hold
	t.mu.Unlock()
	if started != nil {
		started <- struct{}{}
	}
	if hold != nil {
		<-hold
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.acts = append(t.acts, r)
	return t.err
}

func (t *target) list() []driver.Request {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.acts)
}

// registry is a fake AT-SPI registry on the bus: it owns
// org.a11y.atspi.Registry and records each Embed.
type registry struct {
	conn   *dbus.Conn
	embeds chan ref
}

func newRegistry(t *testing.T, bus *fakeBus) *registry {
	conn, err := dbus.Connect(bus.address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	r := &registry{conn: conn, embeds: make(chan ref, 4)}
	if _, err := conn.RequestName(atspi.Registry, 0); err != nil {
		t.Fatal(err)
	}
	err = conn.ExportMethodTable(map[string]any{
		"Embed": func(plug ref) (ref, *dbus.Error) {
			r.embeds <- plug
			return ref{Name: conn.Names()[0], Path: atspi.RootPath}, nil
		},
	}, atspi.RootPath, atspi.IfaceSocket)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// reader is a screen reader on the bus: a connection that calls the
// bridge and gets its signals.
type reader struct {
	conn    *dbus.Conn
	signals chan *dbus.Signal
	app     string
}

func newReader(t *testing.T, bus *fakeBus, app string) *reader {
	conn, err := dbus.Connect(bus.address, dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	r := &reader{conn: conn, signals: make(chan *dbus.Signal, 256), app: app}
	conn.Signal(r.signals)
	return r
}

func (r *reader) call(path, member string, args ...any) *dbus.Call {
	return r.conn.Object(r.app, dbus.ObjectPath(path)).Call(member, 0, args...)
}

func (r *reader) get(t *testing.T, path, iface, prop string) any {
	t.Helper()
	var v dbus.Variant
	if err := r.call(path, "org.freedesktop.DBus.Properties.Get", iface, prop).Store(&v); err != nil {
		t.Fatalf("%s %s.%s: %v", path, iface, prop, err)
	}
	return v.Value()
}

// next is the next signal of member, from the bridge.
func (r *reader) next(member string) *dbus.Signal {
	for s := range r.signals {
		if s.Sender == r.app && s.Name == member {
			return s
		}
	}
	return nil
}

// find is the path of the first object below path with the role and
// name, in tree order, as a screen reader walks the tree.
func (r *reader) find(t *testing.T, path string, role atspi.Role, name string) string {
	t.Helper()
	var got uint32
	if err := r.call(path, atspi.IfaceAccessible+".GetRole").Store(&got); err != nil {
		t.Fatal(err)
	}
	if atspi.Role(got) == role && r.get(t, path, atspi.IfaceAccessible, "Name") == name {
		return path
	}
	var children []ref
	if err := r.call(path, atspi.IfaceAccessible+".GetChildren").Store(&children); err != nil {
		t.Fatal(err)
	}
	for _, c := range children {
		if c.Name != r.app {
			t.Fatalf("a child of another application: %v", c)
		}
		if p := r.find(t, string(c.Path), role, name); p != "" {
			return p
		}
	}
	return ""
}

type setup struct {
	bus      *fakeBus
	registry *registry
	target   *target
	bridge   *Bridge
	reader   *reader
}

func start(t *testing.T) *setup {
	t.Helper()
	s := &setup{bus: newFakeBus(t), target: &target{}}
	s.registry = newRegistry(t, s.bus)
	b, err := Connect(s.bus.address, s.target, "moseygui", "1.2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	s.bridge = b
	s.reader = newReader(t, s.bus, b.conn.Names()[0])
	return s
}

// show gives the bridge the window and waits until its objects are
// there: the root says that a child came.
func (s *setup) show(w driver.Window) {
	s.bridge.SetWindow(w)
	s.reader.next(atspi.EventObject + ".ChildrenChanged")
}

func TestTheBridgeEmbedsItselfAndShowsTheTree(t *testing.T) {
	s := start(t)
	plug := <-s.registry.embeds
	if plug != (ref{Name: s.reader.app, Path: atspi.RootPath}) {
		t.Errorf("embedded %v", plug)
	}
	if p := s.reader.get(t, atspi.RootPath, atspi.IfaceAccessible, "Parent").([]any); p[0] != s.registry.conn.Names()[0] {
		t.Errorf("parent %v", p)
	}
	if v := s.reader.get(t, atspi.RootPath, atspi.IfaceApplication, "ToolkitName"); v != "mosey" {
		t.Errorf("toolkit %v", v)
	}
	// libatspi asks for the cache first: it is there, and empty.
	var items []any
	if err := s.reader.call(atspi.CachePath, atspi.IfaceCache+".GetItems").Store(&items); err != nil || len(items) != 0 {
		t.Errorf("cache: %v %v", items, err)
	}
	s.show(question(0))
	field := s.reader.find(t, atspi.RootPath, atspi.RolePasswordText, "Passphrase")
	var text string
	if err := s.reader.call(field, atspi.IfaceText+".GetText", int32(0), int32(-1)).Store(&text); err != nil {
		t.Fatal(err)
	}
	if text != "•••••••" {
		t.Errorf("the obscured field gives %q", text)
	}
	var states []uint32
	if err := s.reader.call(field, atspi.IfaceAccessible+".GetState").Store(&states); err != nil {
		t.Fatal(err)
	}
	if !atspi.States(uint64(states[0]) | uint64(states[1])<<32).Has(atspi.StateFocused) {
		t.Errorf("states %v", states)
	}
	frame := s.reader.find(t, atspi.RootPath, atspi.RolePanel, "local: passphrase")
	if frame == "" {
		t.Error("the frame's facts are not there")
	}
	var e struct{ X, Y, W, H int32 }
	ok := s.reader.find(t, atspi.RootPath, atspi.RoleButton, "OK")
	if err := s.reader.call(ok, atspi.IfaceComponent+".GetExtents", atspi.CoordWindow).Store(&e); err != nil || e.Y != 30 || e.W != 50 {
		t.Errorf("extents %v %v", e, err)
	}
}

func TestDoActionPressesThroughTheWindow(t *testing.T) {
	s := start(t)
	s.show(question(0))
	ok := s.reader.find(t, atspi.RootPath, atspi.RoleButton, "OK")
	var done bool
	if err := s.reader.call(ok, atspi.IfaceAction+".DoAction", int32(0)).Store(&done); err != nil || !done {
		t.Fatalf("DoAction: %v %v", done, err)
	}
	want := driver.Request{Op: driver.OpPress, Window: "4", Surface: 4, HasSurface: true, Node: 3, HasNode: true}
	if acts := s.target.list(); len(acts) != 1 || acts[0] != want {
		t.Errorf("acts %+v", acts)
	}
	// The window refuses the act: DoAction says so.
	s.target.mu.Lock()
	s.target.err = errors.New("the window drew no frame")
	s.target.mu.Unlock()
	if err := s.reader.call(ok, atspi.IfaceAction+".DoAction", int32(0)).Store(&done); err != nil || done {
		t.Errorf("DoAction of a refused act: %v %v", done, err)
	}
}

func TestEventsReachTheReader(t *testing.T) {
	s := start(t)
	s.show(question(0))
	field := s.reader.find(t, atspi.RootPath, atspi.RolePasswordText, "Passphrase")
	ok := s.reader.find(t, atspi.RootPath, atspi.RoleButton, "OK")
	// The field had the focus from the start.
	if first := s.reader.next(atspi.EventObject + ".StateChanged"); string(first.Path) != field || first.Body[1] != int32(1) {
		t.Errorf("the first focus %s %v", first.Path, first.Body)
	}
	s.bridge.SetWindow(question(1))
	lost := s.reader.next(atspi.EventObject + ".StateChanged")
	gained := s.reader.next(atspi.EventObject + ".StateChanged")
	for i, c := range []struct {
		s    *dbus.Signal
		path string
		on   int32
	}{{lost, field, 0}, {gained, ok, 1}} {
		if string(c.s.Path) != c.path || len(c.s.Body) != 5 || c.s.Body[0] != "focused" || c.s.Body[1] != c.on {
			t.Errorf("event %d: %s %v", i, c.s.Path, c.s.Body)
		}
	}
	if sig := dbus.SignatureOf(gained.Body...).String(); sig != "siiva{sv}" {
		t.Errorf("signature %s", sig)
	}
	w := question(1)
	w.Surfaces[0].Root.Children[0].Value = "hunter22"
	s.bridge.SetWindow(w)
	text := s.reader.next(atspi.EventObject + ".TextChanged")
	if text.Body[0] != "insert" || text.Body[3].(dbus.Variant).Value() != "•" {
		t.Errorf("text event %v", text.Body)
	}
	s.bridge.RemoveWindow("4")
	gone := s.reader.next(atspi.EventObject + ".ChildrenChanged")
	if gone.Body[0] != "remove" || string(gone.Path) != atspi.RootPath {
		t.Errorf("remove %v", gone.Body)
	}
}

func TestMalformedCallsAreRefusedAndDoNothing(t *testing.T) {
	s := start(t)
	s.show(question(0))
	ok := s.reader.find(t, atspi.RootPath, atspi.RoleButton, "OK")
	cases := []struct {
		path, member string
		args         []any
		err          string
	}{
		{ok, atspi.IfaceAction + ".DoAction", []any{uint32(0)}, atspi.ErrInvalidArgs},
		{ok, atspi.IfaceAction + ".DoAction", []any{int32(0), int32(0)}, atspi.ErrInvalidArgs},
		{ok, atspi.IfaceAction + ".DoAction", nil, atspi.ErrInvalidArgs},
		{ok, atspi.IfaceAction + ".DoAction", []any{int32(5)}, atspi.ErrInvalidArgs},
		{ok, atspi.IfaceAction + ".DoAction", []any{dbus.MakeVariant(int32(0))}, atspi.ErrInvalidArgs},
		{ok, atspi.IfaceText + ".GetText", []any{int32(0), int32(1)}, "org.freedesktop.DBus.Error.UnknownInterface"},
		{atspi.PathPrefix + "4242", atspi.IfaceAction + ".DoAction", []any{int32(0)}, "org.freedesktop.DBus.Error.NoSuchObject"},
		{ok, atspi.IfaceAction + ".Explode", nil, "org.freedesktop.DBus.Error.UnknownMethod"},
		{ok, "org.freedesktop.DBus.Properties.Set", []any{atspi.IfaceAccessible, "Name", dbus.MakeVariant("x")}, atspi.ErrPropertyReadOnly},
	}
	for _, c := range cases {
		err := s.reader.call(c.path, c.member, c.args...).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != c.err {
			t.Errorf("%s%v: %v, want %s", c.member, c.args, err, c.err)
		}
	}
	if acts := s.target.list(); len(acts) != 0 {
		t.Errorf("a refused call acted: %+v", acts)
	}
	if v := s.reader.get(t, ok, atspi.IfaceAccessible, "Name"); v != "OK" {
		t.Errorf("name %v", v)
	}
}

func TestActsPastTheBoundAreRefused(t *testing.T) {
	s := start(t)
	s.show(question(0))
	ok := s.reader.find(t, atspi.RootPath, atspi.RoleButton, "OK")
	s.target.mu.Lock()
	s.target.hold, s.target.started = make(chan struct{}), make(chan struct{}, MaxActs)
	s.target.mu.Unlock()
	calls := make([]*dbus.Call, MaxActs)
	for i := range calls {
		calls[i] = s.reader.conn.Object(s.reader.app, dbus.ObjectPath(ok)).Go(atspi.IfaceAction+".DoAction", 0, nil, int32(0))
	}
	for range MaxActs {
		<-s.target.started
	}
	var done bool
	if err := s.reader.call(ok, atspi.IfaceAction+".DoAction", int32(0)).Store(&done); err != nil || done {
		t.Errorf("one act too many: %v %v", done, err)
	}
	close(s.target.hold)
	for _, c := range calls {
		<-c.Done
		if err := c.Store(&done); err != nil || !done {
			t.Errorf("a held act: %v %v", done, err)
		}
	}
}
