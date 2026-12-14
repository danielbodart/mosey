package main

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The sessions lists (docs/spec/ui.md §3.7, §7.1): a click on a host of
// the hosts list opens that host's sessions connection, and its list
// shows as any surface of the group `sessions`. Each list has a seq of
// moseygui's own, below the hosts list's, because each connection's
// seqs start at 1 and the base session's seqs come from the wire [D:
// Claude, 2026-12-13, Dan's standing call: the far end of the seqs keeps
// the lists apart, as for the hosts list].

const (
	// maxSessionsLists is how many sessions lists one moseygui opens in
	// its life [choice: far more hosts than one person clicks in one
	// window; a seq is never given twice, so a list that closed does not
	// give its seq back].
	maxSessionsLists = 64
	// sessionsSeqTop is the first list's seq; each next list has one
	// less. proto gives seqs from 1 up (ui.md §4.1), so it never reaches
	// these, and shownSurfaces shows no remote surface with one.
	sessionsSeqTop = hosts.Seq - 1
	// sessionsSeqBottom is the lowest seq that a list can have.
	sessionsSeqBottom = sessionsSeqTop - maxSessionsLists + 1
)

var _ client.SurfacePainter = (*sessionsList)(nil)

// sessionsList is one host's sessions list: the painter of its
// connection (client.DialSessions). surface is the newest list, with
// the list's own seq, under the window's mu.
type sessionsList struct {
	w    *window
	host string
	seq  uint64
	// path is the list's connection: this machine, then the host as the
	// user clicked it. Its frame takes the server from it (ui.md §3.7).
	path frame.Path
	// surface is the newest list, and remote its seq on the wire, which
	// a press names (ui.md §6). Both under w.mu.
	surface *a2ui.Surface
	remote  uint64
	presses chan a2ui.ActionEvent
}

// Surfaces takes the connection's newest UI state (client.SurfacePainter):
// its first surface, the list, with the list's own seq.
func (l *sessionsList) Surfaces(s *a2ui.Surfaces) {
	var shown *a2ui.Surface
	var remote uint64
	for x := range s.All() {
		c := *x
		remote, c.Seq = x.Seq, l.seq
		shown = &c
		break
	}
	w := l.w
	w.mu.Lock()
	l.surface, l.remote = shown, remote
	wins := w.syncWindows()
	w.mu.Unlock()
	w.invalidateAll(wins)
}

// Actions is the presses on the list (client.SurfacePainter).
func (l *sessionsList) Actions() <-chan a2ui.ActionEvent { return l.presses }

// listBySeq is the sessions list with seq, or nil. The caller holds w.mu.
func (w *window) listBySeq(seq uint64) *sessionsList {
	if seq < sessionsSeqBottom || seq > sessionsSeqTop {
		return nil
	}
	for _, l := range w.ui.lists {
		if l.seq == seq {
			return l
		}
	}
	return nil
}

// openSessions opens host's sessions list, once: a second click while it
// is open or opening does nothing (ui.md §7.1). The connection runs in
// its own goroutine; when it ends, the list goes, and the log says why.
func (w *window) openSessions(host string) {
	w.mu.Lock()
	if slices.ContainsFunc(w.ui.lists, func(l *sessionsList) bool { return l.host == host }) {
		w.mu.Unlock()
		keylogf("sessions already open host=%s", host)
		return
	}
	if w.ui.listsOpened >= maxSessionsLists {
		w.mu.Unlock()
		uilogf("sessions list of %s not opened: %d lists were opened", host, maxSessionsLists)
		return
	}
	remote := host
	if strings.EqualFold(host, bootstrap.LocalDestination) {
		remote = ""
	}
	l := &sessionsList{w: w, host: host, seq: sessionsSeqTop - uint64(w.ui.listsOpened),
		path: frame.Path{Here: w.host.Name, Remote: remote}, presses: make(chan a2ui.ActionEvent, maxPresses)}
	w.ui.listsOpened++
	w.ui.lists = append(w.ui.lists, l)
	w.mu.Unlock()
	keylogf("sessions open host=%s id=%d", host, l.seq)
	go func() {
		// The connection's log goes where moseygui's own lines go.
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
		err := app.Sessions(context.Background(), w.env.Environ.List(), w.host,
			app.Options{Version: version, Server: serverBinary(w.host.Executable)}, host, l, os.Stderr, log)
		uilogf("sessions list of %s closed: %v", host, err)
		w.mu.Lock()
		w.ui.lists = slices.DeleteFunc(w.ui.lists, func(o *sessionsList) bool { return o == l })
		wins := w.syncWindows()
		w.mu.Unlock()
		keylogf("sessions closed host=%s id=%d", host, l.seq)
		w.invalidateAll(wins)
	}()
}

// pressList sends a press on the list seq to its connection, and says
// whether seq is a list's. The press names the list's seq on the wire.
func (w *window) pressList(seq uint64, ev a2ui.ActionEvent, source string) bool {
	w.mu.Lock()
	l := w.listBySeq(seq)
	var remote uint64
	if l != nil {
		remote = l.remote
	}
	w.mu.Unlock()
	if l == nil {
		return false
	}
	ev.Seq = remote
	select {
	case l.presses <- ev:
		keylogf("sessions press host=%s source=%s action=%s", l.host, source, ev.Name)
	default:
		uilogf("sessions press host=%s action=%s dropped: %d presses wait", l.host, ev.Name, maxPresses)
	}
	return true
}

// invalidateAll asks the session's window and each of wins for a frame.
func (w *window) invalidateAll(wins []*surfaceWin) {
	if w.w != nil {
		w.w.Invalidate()
	}
	for _, sw := range wins {
		sw.w.Invalidate()
	}
}
