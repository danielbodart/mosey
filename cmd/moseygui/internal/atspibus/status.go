package atspibus

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/atspi"
	"github.com/danielbodart/mosey/internal/gui/driver"
)

// Controller holds the bridge while it is on. moseygui gives it each
// window's tree from each frame, and it passes them on to the bridge, if
// there is one. Its methods may be called from any goroutine.
type Controller struct {
	target        Target
	name, version string
	// changed is called when a bridge starts or ends: a new bridge needs
	// each window's tree, so the windows draw a frame.
	changed func(on bool)
	// logf says what went wrong.
	logf func(format string, args ...any)

	mu     sync.Mutex
	bridge *Bridge
}

// NewController is a controller with no bridge yet.
func NewController(target Target, name, version string, changed func(on bool), logf func(string, ...any)) *Controller {
	return &Controller{target: target, name: name, version: version, changed: changed, logf: logf}
}

// On says whether a bridge is on: only then do the windows build their
// trees for it.
func (c *Controller) On() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bridge != nil
}

// SetWindow gives the bridge, if it is on, a window's newest tree.
func (c *Controller) SetWindow(w driver.Window) {
	c.mu.Lock()
	b := c.bridge
	c.mu.Unlock()
	if b != nil {
		b.SetWindow(w)
	}
}

// RemoveWindow says that a window closed.
func (c *Controller) RemoveWindow(name string) {
	c.mu.Lock()
	b := c.bridge
	c.mu.Unlock()
	if b != nil {
		b.RemoveWindow(name)
	}
}

// Start connects a bridge to the accessibility bus at address, unless
// one is on.
func (c *Controller) Start(address string) error {
	c.mu.Lock()
	on := c.bridge != nil
	c.mu.Unlock()
	if on {
		return nil
	}
	b, err := Connect(address, c.target, c.name, c.version)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.bridge = b
	c.mu.Unlock()
	go func() {
		<-b.done
		c.mu.Lock()
		ended := c.bridge == b
		if ended {
			c.bridge = nil
		}
		c.mu.Unlock()
		if ended {
			c.changed(false)
		}
	}()
	c.changed(true)
	return nil
}

// Stop ends the bridge, if one is on.
func (c *Controller) Stop() {
	c.mu.Lock()
	b := c.bridge
	c.mu.Unlock()
	if b != nil {
		b.Close()
	}
}

// status is what org.a11y.Status says.
type status struct{ enabled, reader bool }

func (s status) on() bool { return s.enabled || s.reader }

// Watch follows the accessibility status on the session bus, for as long
// as session is open: the bridge is on while IsEnabled or
// ScreenReaderEnabled is true, as Qt has it [D: Claude, 2026-12-27,
// docs/spec/accessibility.md §2]. It returns an error at once when the
// session bus has no org.a11y.Bus, and else when the session bus closes.
func Watch(session *dbus.Conn, c *Controller) error {
	// Watch before the reads, so that no change falls between them.
	signals := make(chan *dbus.Signal, 16)
	session.Signal(signals)
	defer session.RemoveSignal(signals)
	if err := session.AddMatchSignal(
		dbus.WithMatchObjectPath(atspi.A11yBusPath),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"),
	); err != nil {
		return fmt.Errorf("watching the accessibility status: %w", describe(err))
	}
	bus := session.Object(atspi.A11yBus, atspi.A11yBusPath)
	var st status
	var err1, err2 error
	st.enabled, err1 = readBool(bus, "IsEnabled")
	st.reader, err2 = readBool(bus, "ScreenReaderEnabled")
	if err1 != nil && err2 != nil {
		return fmt.Errorf("reading the accessibility status: %w", describe(err1))
	}
	apply := func() {
		if !st.on() {
			c.Stop()
			return
		}
		if c.On() {
			return
		}
		address, err := busAddress(bus)
		if err == nil {
			err = c.Start(address)
		}
		if err != nil {
			c.logf("accessibility: %v", err)
		}
	}
	apply()
	for s := range signals {
		if s.Path != atspi.A11yBusPath || s.Name != "org.freedesktop.DBus.Properties.PropertiesChanged" {
			continue
		}
		iface, ok1 := arg[string](s.Body, 0)
		changed, ok2 := arg[map[string]dbus.Variant](s.Body, 1)
		if !ok1 || !ok2 || iface != atspi.IfaceStatus {
			continue
		}
		if v, ok := changed["IsEnabled"].Value().(bool); ok {
			st.enabled = v
		}
		if v, ok := changed["ScreenReaderEnabled"].Value().(bool); ok {
			st.reader = v
		}
		apply()
	}
	return errors.New("the session bus closed")
}

// arg is the argument at index of a signal's body, if it is a T: a
// signal is whatever its sender made it (gokit's dbusx.Arg).
func arg[T any](body []any, index int) (T, bool) {
	var zero T
	if index < 0 || index >= len(body) {
		return zero, false
	}
	v, ok := body[index].(T)
	return v, ok
}

func readBool(bus dbus.BusObject, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var v dbus.Variant
	if err := bus.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, atspi.IfaceStatus, name).Store(&v); err != nil {
		return false, err
	}
	b, ok := v.Value().(bool)
	if !ok {
		return false, fmt.Errorf("%s is a %s, not a boolean", name, v.Signature())
	}
	return b, nil
}

// busAddress asks org.a11y.Bus for the accessibility bus's address.
func busAddress(bus dbus.BusObject) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var address string
	if err := bus.CallWithContext(ctx, atspi.IfaceA11yBus+".GetAddress", 0).Store(&address); err != nil {
		return "", fmt.Errorf("asking for the accessibility bus's address: %w", describe(err))
	}
	return address, nil
}
