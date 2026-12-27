package atspibus

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/atspi"
	"github.com/danielbodart/mosey/internal/gui/driver"
)

// Target is the window that an act goes to: moseygui's window, the
// driver's Target. Act goes through the handler that a click reaches.
type Target interface {
	Act(r driver.Request) error
}

// The bounds of the bridge [D: Claude, 2026-12-27].
const (
	// MaxActs bounds the acts that wait for a frame at once. An act
	// waits up to 5 s for its window's frame (driver.md §8), and each
	// call has a goroutine of its own, so a flood of DoAction calls
	// would hold that many goroutines: an act past the bound is refused
	// (DoAction gives false). A person, or a screen reader, does one at
	// a time.
	MaxActs = 4
	// callWait bounds the connect and the registry's Embed.
	callWait = 5 * time.Second
)

// Bridge is moseygui on one accessibility bus.
type Bridge struct {
	model  *atspi.Model
	conn   *dbus.Conn
	target Target
	acts   chan struct{}

	mu sync.Mutex
	// pending is each window's newest tree, and gone each window that
	// closed, for run to apply: a frame never waits for the bus.
	pending map[string]driver.Window
	gone    map[string]bool
	wake    chan struct{}
	done    chan struct{}
	closed  bool
}

// ref is a Ref as the wire has it: (so).
type ref struct {
	Name string
	Path dbus.ObjectPath
}

// Connect connects to the accessibility bus at address, embeds the
// application with the registry there, and answers calls from then on.
// name and version are the application's.
func Connect(address string, target Target, name, version string) (*Bridge, error) {
	b := &Bridge{
		model: atspi.New(name, version), target: target, acts: make(chan struct{}, MaxActs),
		pending: map[string]driver.Window{}, gone: map[string]bool{},
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	// godbus closes the connection when its context ends, so the
	// context must outlive the connect: it ends only if the connect takes
	// longer than callWait (as cmd/moseygui's sessionBus).
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(callWait, cancel)
	conn, err := dbus.Connect(address, dbus.WithContext(ctx), dbus.WithHandler(handler{b}),
		dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if !timer.Stop() {
		if err == nil {
			conn.Close()
		}
		return nil, fmt.Errorf("connecting to the accessibility bus: no answer in %v", callWait)
	}
	if err != nil {
		cancel()
		return nil, fmt.Errorf("connecting to the accessibility bus at %s: %w", address, err)
	}
	b.conn = conn
	names := conn.Names()
	if len(names) == 0 {
		conn.Close()
		return nil, errors.New("the accessibility bus gave no name")
	}
	b.model.SetBus(names[0])
	callCtx, cancelCall := context.WithTimeout(context.Background(), callWait)
	defer cancelCall()
	var parent ref
	err = conn.Object(atspi.Registry, atspi.RootPath).CallWithContext(callCtx, atspi.IfaceSocket+".Embed", 0,
		ref{Name: names[0], Path: atspi.RootPath}).Store(&parent)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("embedding moseygui with the accessibility registry: %w", describe(err))
	}
	b.model.SetParent(atspi.Ref{Name: parent.Name, Path: string(parent.Path)})
	go b.run()
	return b, nil
}

// describe adds a D-Bus error's name to it, as gokit's dbusx.Describe.
func describe(err error) error {
	var named dbus.Error
	if errors.As(err, &named) {
		return fmt.Errorf("%s: %w", named.Name, err)
	}
	var pointer *dbus.Error
	if errors.As(err, &pointer) && pointer != nil {
		return fmt.Errorf("%s: %w", pointer.Name, err)
	}
	return err
}

// SetWindow gives the bridge a window's newest tree. It does not wait
// for the bus.
func (b *Bridge) SetWindow(w driver.Window) {
	b.mu.Lock()
	b.pending[w.Name] = w
	delete(b.gone, w.Name)
	b.mu.Unlock()
	b.poke()
}

// RemoveWindow says that the window closed.
func (b *Bridge) RemoveWindow(name string) {
	b.mu.Lock()
	delete(b.pending, name)
	b.gone[name] = true
	b.mu.Unlock()
	b.poke()
}

func (b *Bridge) poke() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// Close leaves the bus. The registry sees the name go and drops the
// application.
func (b *Bridge) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	b.mu.Unlock()
	close(b.done)
	b.conn.Close()
}

// run applies the trees that came, and sends the events of each change.
func (b *Bridge) run() {
	for {
		select {
		case <-b.done:
			return
		case <-b.conn.Context().Done():
			// The bus closed the connection.
			b.Close()
			return
		case <-b.wake:
		}
		b.mu.Lock()
		pending, gone := b.pending, b.gone
		b.pending, b.gone = map[string]driver.Window{}, map[string]bool{}
		b.mu.Unlock()
		var events []atspi.Event
		for name := range gone {
			events = append(events, b.model.RemoveWindow(name)...)
		}
		for _, w := range pending {
			events = append(events, b.model.SetWindow(w)...)
		}
		for _, e := range events {
			b.emit(e)
		}
	}
}

// emit sends one event: (siiva{sv}), the detail, the two numbers, the
// data and no properties.
func (b *Bridge) emit(e atspi.Event) {
	err := b.conn.Emit(dbus.ObjectPath(e.Path), e.Interface+"."+e.Member,
		e.Detail, e.Detail1, e.Detail2, dbus.MakeVariant(wire(e.Data)), map[string]dbus.Variant{})
	if err != nil {
		b.Close()
	}
}

// act does one act on the window, if fewer than MaxActs wait now, and
// says whether it was done.
func (b *Bridge) act(r driver.Request) bool {
	select {
	case b.acts <- struct{}{}:
		defer func() { <-b.acts }()
		return b.target.Act(r) == nil
	default:
		return false
	}
}

// wire is a value of the model as godbus sends it.
func wire(v any) any {
	switch x := v.(type) {
	case atspi.Ref:
		return ref{Name: x.Name, Path: dbus.ObjectPath(x.Path)}
	case []atspi.Ref:
		out := make([]ref, len(x))
		for i, r := range x {
			out[i] = wire(r).(ref)
		}
		return out
	case []atspi.Relation:
		type relation struct {
			Type    uint32
			Targets []ref
		}
		out := make([]relation, len(x))
		for i, r := range x {
			out[i] = relation{Type: r.Type, Targets: wire(r.Targets).([]ref)}
		}
		return out
	case []atspi.CacheItem:
		type item struct {
			Self, App, Parent ref
			Index, Children   int32
			Interfaces        []string
			Name              string
			Role              uint32
			Description       string
			States            []uint32
		}
		out := make([]item, len(x))
		for i, it := range x {
			out[i] = item{
				Self: wire(it.Self).(ref), App: wire(it.App).(ref), Parent: wire(it.Parent).(ref),
				Index: it.Index, Children: it.Children, Interfaces: it.Interfaces, Name: it.Name,
				Role: it.Role, Description: it.Description, States: it.States,
			}
		}
		return out
	case atspi.Variant:
		return dbus.MakeVariant(wire(x.Value))
	case map[string]atspi.Variant:
		out := make(map[string]dbus.Variant, len(x))
		for k, val := range x {
			out[k] = dbus.MakeVariant(wire(val.Value))
		}
		return out
	}
	return v
}

// The handler: each object, interface and method that a call names is
// looked up in the model when the call comes.

type handler struct{ b *Bridge }

func (h handler) LookupObject(path dbus.ObjectPath) (dbus.ServerObject, bool) {
	if !h.b.model.Has(string(path)) {
		return nil, false
	}
	return object{h.b, string(path)}, true
}

type object struct {
	b    *Bridge
	path string
}

func (o object) LookupInterface(name string) (dbus.Interface, bool) {
	if !o.b.model.HasInterface(o.path, name) {
		return nil, false
	}
	return iface{o.b, o.path, name}, true
}

type iface struct {
	b          *Bridge
	path, name string
}

func (i iface) LookupMethod(member string) (dbus.Method, bool) {
	sig, ok := atspi.Signature(i.name, member)
	if !ok {
		return nil, false
	}
	return method{i.b, i.path, i.name, member, sig}, true
}

type method struct {
	b                         *Bridge
	path, iface, member, sign string
}

var _ dbus.ArgumentDecoder = method{}

// DecodeArguments takes the call's body only when its signature is the
// method's: godbus's own decode would convert what it can.
func (m method) DecodeArguments(_ *dbus.Conn, _ string, msg *dbus.Message, body []any) ([]any, error) {
	sig, _ := msg.Headers[dbus.FieldSignature].Value().(dbus.Signature)
	if sig.String() != m.sign {
		return nil, dbusError{&atspi.Error{Name: atspi.ErrInvalidArgs, Message: "the arguments must be (" + m.sign + ")"}}
	}
	args := make([]any, len(body))
	for i, a := range body {
		if v, ok := a.(dbus.Variant); ok {
			a = v.Value()
		}
		args[i] = a
	}
	return args, nil
}

func (m method) Call(args ...any) ([]any, error) {
	r, err := m.b.model.Call(m.path, m.iface, m.member, m.sign, args)
	if err != nil {
		var e *atspi.Error
		if errors.As(err, &e) {
			return nil, dbusError{e}
		}
		return nil, err
	}
	if r.Act != nil {
		r.Body[0] = m.b.act(*r.Act)
	}
	out := make([]any, len(r.Body))
	for i, v := range r.Body {
		out[i] = wire(v)
	}
	return out, nil
}

func (m method) NumArguments() int             { return len(m.sign) }
func (m method) NumReturns() int               { return 0 }
func (m method) ArgumentValue(int) any         { return nil }
func (m method) ReturnValue(int) any           { return nil }
func (e dbusError) Error() string              { return e.e.Error() }
func (e dbusError) DBusError() (string, []any) { return e.e.Name, []any{e.e.Message} }

// dbusError is a refused call as godbus sends it.
type dbusError struct{ e *atspi.Error }
