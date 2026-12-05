package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/desktop"
	"github.com/danielbodart/mosey/internal/gui/guienv"
)

// The XDG settings portal (xdg-desktop-portal's
// org.freedesktop.portal.Settings), which gives GNOME's settings to an
// app on the session bus.
const (
	portalName     = "org.freedesktop.portal.Desktop"
	portalPath     = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	settingsIface  = "org.freedesktop.portal.Settings"
	settingChanged = settingsIface + ".SettingChanged"
)

// portalWait bounds each call to the portal. The window does not wait for
// it: it draws with desktop.Default until the values come.
const portalWait = 5 * time.Second

// watchDesktop reads the desktop settings that moseygui follows from the
// settings portal, gives each one to set, and then gives each change
// that the portal signals, for as long as the process runs. It returns
// at once, and the work runs on its own goroutine. Without a session bus
// or a portal, set is never called, and the window keeps
// desktop.Default.
func watchDesktop(g guienv.Env, set func(namespace, name string, value any)) error {
	go func() {
		if err := portalSettings(g, set); err != nil {
			keylogf("desktop settings: %v", err)
		}
	}()
	return nil
}

func portalSettings(g guienv.Env, set func(namespace, name string, value any)) error {
	conn, err := sessionBus(g)
	if err != nil {
		return err
	}
	// Watch before the reads, so that no change falls between them.
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(portalPath),
		dbus.WithMatchInterface(settingsIface),
		dbus.WithMatchMember("SettingChanged"),
	); err != nil {
		return fmt.Errorf("watching the settings portal: %w", err)
	}
	portal := conn.Object(portalName, portalPath)
	for _, k := range desktop.Keys {
		v, err := readSetting(portal, k)
		if err != nil {
			keylogf("desktop settings: reading %s %s: %v", k.Namespace, k.Name, err)
			continue
		}
		set(k.Namespace, k.Name, v)
	}
	for s := range signals {
		if s.Name != settingChanged || len(s.Body) != 3 {
			continue
		}
		namespace, ok1 := s.Body[0].(string)
		name, ok2 := s.Body[1].(string)
		v, ok3 := s.Body[2].(dbus.Variant)
		if ok1 && ok2 && ok3 {
			set(namespace, name, unwrap(v))
		}
	}
	return errors.New("the session bus closed")
}

// sessionBus connects to the session bus at the address in the
// environment, or at the usual socket in XDG_RUNTIME_DIR, as g has them. It never
// starts a bus: godbus's own SessionBus may run dbus-launch, which would
// leave a bus behind.
func sessionBus(g guienv.Env) (*dbus.Conn, error) {
	addr := g.BusAddress
	if addr == "" {
		dir := g.Dirs.Runtime
		if dir == "" {
			return nil, errors.New("no session bus")
		}
		sock := filepath.Join(dir, "bus")
		if _, err := os.Stat(sock); err != nil {
			return nil, errors.New("no session bus")
		}
		addr = "unix:path=" + sock
	}
	// godbus closes the connection when its context ends, so the context
	// must outlive the connect: it ends only if the connect takes longer
	// than portalWait. A context that ended when this function returned
	// closed the connection at once, and every call on it failed.
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(portalWait, cancel)
	conn, err := dbus.Connect(addr, dbus.WithContext(ctx))
	if !timer.Stop() {
		if err == nil {
			conn.Close()
		}
		return nil, fmt.Errorf("connecting to the session bus: no answer in %v", portalWait)
	}
	if err != nil {
		cancel()
		return nil, fmt.Errorf("connecting to the session bus: %w", err)
	}
	return conn, nil
}

// readSetting reads one setting with ReadOne, which portals have had
// since version 2 of the interface, or else with the older Read, which
// wraps the value in a second variant.
func readSetting(portal dbus.BusObject, k desktop.Key) (any, error) {
	var v dbus.Variant
	err := call(portal, "ReadOne", k, &v)
	if err != nil {
		if err2 := call(portal, "Read", k, &v); err2 != nil {
			return nil, err
		}
	}
	return unwrap(v), nil
}

func call(portal dbus.BusObject, method string, k desktop.Key, v *dbus.Variant) error {
	ctx, cancel := context.WithTimeout(context.Background(), portalWait)
	defer cancel()
	return portal.CallWithContext(ctx, settingsIface+"."+method, 0, k.Namespace, k.Name).Store(v)
}

// unwrap takes the value out of a variant, and out of a second one,
// which the older Read adds.
func unwrap(v dbus.Variant) any {
	x := v.Value()
	if inner, ok := x.(dbus.Variant); ok {
		return inner.Value()
	}
	return x
}
