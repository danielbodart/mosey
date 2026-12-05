package main

import (
	"context"
	"fmt"

	"github.com/godbus/dbus/v5"

	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/screen"
)

// The notification server on the session bus (Desktop Notifications
// Specification, "D-BUS Protocol").
const (
	notesName  = "org.freedesktop.Notifications"
	notesPath  = dbus.ObjectPath("/org/freedesktop/Notifications")
	notesIface = "org.freedesktop.Notifications"
)

// What a note says of the program that sends it: the desktop entry's name
// and icon (moseygui.desktop), so the desktop shows the note as
// moseygui's.
const (
	notesApp   = "Mosey Terminal"
	notesIcon  = "mosey"
	notesEntry = "moseygui"
)

// busNotes sends the window's notes on the session bus, one at a time,
// on its own goroutine. It connects at the first note, so a window that
// sends none never touches the bus.
type busNotes struct {
	g    guienv.Env
	work chan func()
	// conn and id belong to the goroutine: the connection, and the id of
	// the window's last note, which the next one replaces.
	conn *dbus.Conn
	id   uint32
}

func newNoteSender(g guienv.Env) (noteSender, error) {
	n := &busNotes{g: g, work: make(chan func(), 4)}
	go func() {
		for f := range n.work {
			f()
		}
	}()
	return n, nil
}

// do queues f. A full queue drops it: the rate limit allows one note in
// each 10 s, so only a bus that does not answer fills it.
func (n *busNotes) do(f func()) {
	select {
	case n.work <- f:
	default:
		keylogf("notify: the queue is full; dropped")
	}
}

func (n *busNotes) send(note statusmark.Note) {
	n.do(func() {
		if err := n.notify(note); err != nil {
			keylogf("notify: %v", err)
		}
	})
}

func (n *busNotes) close() {
	n.do(func() {
		if n.conn == nil || n.id == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), portalWait)
		defer cancel()
		if err := n.conn.Object(notesName, notesPath).CallWithContext(ctx, notesIface+".CloseNotification", 0, n.id).Err; err != nil {
			keylogf("notify: closing the note: %v", err)
		}
		n.id = 0
	})
}

func (n *busNotes) notify(note statusmark.Note) error {
	if n.conn == nil {
		conn, err := sessionBus(n.g)
		if err != nil {
			return err
		}
		n.conn = conn
	}
	// Normal urgency (1) for every state: critical (2) stays on the
	// screen until the user closes it, which is too much for a program
	// that waits.
	urgency := byte(1)
	if note.State == screen.StatusDone {
		urgency = 0
	}
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant(notesEntry),
		"urgency":       dbus.MakeVariant(urgency),
	}
	ctx, cancel := context.WithTimeout(context.Background(), portalWait)
	defer cancel()
	var id uint32
	// -1: the server's own timeout.
	err := n.conn.Object(notesName, notesPath).CallWithContext(ctx, notesIface+".Notify", 0,
		notesApp, n.id, notesIcon, note.Summary, note.Body, []string{}, hints, int32(-1)).Store(&id)
	if err != nil {
		return fmt.Errorf("sending the note: %w", err)
	}
	n.id = id
	keylogf("notify sent id=%d", id)
	return nil
}
