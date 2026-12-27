package atspibus

import (
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/atspi"
)

// launcher is a fake at-spi-bus-launcher on the session bus: it owns
// org.a11y.Bus, gives the accessibility bus's address, and holds the
// status.
type launcher struct {
	conn    *dbus.Conn
	address string
	enabled bool
}

func newLauncher(t *testing.T, session *fakeBus, address string, enabled bool) *launcher {
	conn, err := dbus.Connect(session.address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	l := &launcher{conn: conn, address: address, enabled: enabled}
	if _, err := conn.RequestName(atspi.A11yBus, 0); err != nil {
		t.Fatal(err)
	}
	must(t, conn.ExportMethodTable(map[string]any{
		"GetAddress": func() (string, *dbus.Error) { return l.address, nil },
	}, atspi.A11yBusPath, atspi.IfaceA11yBus))
	must(t, conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			switch name {
			case "IsEnabled":
				return dbus.MakeVariant(l.enabled), nil
			case "ScreenReaderEnabled":
				return dbus.MakeVariant(false), nil
			}
			return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
		},
	}, atspi.A11yBusPath, "org.freedesktop.DBus.Properties"))
	return l
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// set changes a status property, as the launcher does when the desktop's
// setting changes or a screen reader starts.
func (l *launcher) set(t *testing.T, name string, v bool) {
	must(t, l.conn.Emit(atspi.A11yBusPath, "org.freedesktop.DBus.Properties.PropertiesChanged",
		atspi.IfaceStatus, map[string]dbus.Variant{name: dbus.MakeVariant(v)}, []string{}))
}

func TestTheBridgeFollowsTheAccessibilityStatus(t *testing.T) {
	session := newFakeBus(t)
	a11y := newFakeBus(t)
	reg := newRegistry(t, a11y)
	l := newLauncher(t, session, a11y.address, false)
	conn, err := dbus.Connect(session.address, dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	changes := make(chan bool, 4)
	c := NewController(&target{}, "moseygui", "1", func(on bool) { changes <- on }, t.Logf)
	watched := make(chan error, 1)
	go func() { watched <- Watch(conn, c) }()

	// Off at the start: nothing embeds. A screen reader starts.
	l.set(t, "ScreenReaderEnabled", true)
	if on := <-changes; !on || !c.On() {
		t.Fatal("the bridge did not start")
	}
	<-reg.embeds
	c.SetWindow(question(0))

	l.set(t, "ScreenReaderEnabled", false)
	if on := <-changes; on || c.On() {
		t.Fatal("the bridge did not stop")
	}
	// A status change of another interface, or of a wrong shape,
	// changes nothing.
	must(t, l.conn.Emit(atspi.A11yBusPath, "org.freedesktop.DBus.Properties.PropertiesChanged",
		"org.example.Other", map[string]dbus.Variant{"IsEnabled": dbus.MakeVariant(true)}, []string{}))
	must(t, l.conn.Emit(atspi.A11yBusPath, "org.freedesktop.DBus.Properties.PropertiesChanged",
		atspi.IfaceStatus, map[string]dbus.Variant{"IsEnabled": dbus.MakeVariant("yes")}, []string{}))
	l.set(t, "IsEnabled", true)
	if on := <-changes; !on {
		t.Fatal("IsEnabled did not start the bridge")
	}
	<-reg.embeds
	conn.Close()
	if err := <-watched; err == nil {
		t.Error("Watch ended with no error")
	}
	c.Stop()
}

func TestABridgeStartsAtOnceWhenTheStatusIsOn(t *testing.T) {
	session := newFakeBus(t)
	a11y := newFakeBus(t)
	reg := newRegistry(t, a11y)
	newLauncher(t, session, a11y.address, true)
	conn, err := dbus.Connect(session.address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	changes := make(chan bool, 4)
	c := NewController(&target{}, "moseygui", "1", func(on bool) { changes <- on }, t.Logf)
	go Watch(conn, c)
	if !<-changes {
		t.Fatal("not on")
	}
	<-reg.embeds
	// The accessibility bus goes: the bridge ends by itself.
	a11y.closeAll()
	if <-changes {
		t.Fatal("still on")
	}
}

func TestWatchWithoutAnAccessibilityBusEndsAtOnce(t *testing.T) {
	session := newFakeBus(t)
	conn, err := dbus.Connect(session.address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := NewController(&target{}, "moseygui", "1", func(bool) { t.Error("changed") }, t.Logf)
	if err := Watch(conn, c); err == nil {
		t.Error("no error")
	}
}
