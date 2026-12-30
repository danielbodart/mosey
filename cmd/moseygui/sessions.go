package main

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/sessionsui"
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
	// cancel ends the list's connection, with END to the server, so that
	// its sessions session ends at once and does not wait JumpIdle
	// (ui.md §3.7). done closes when the connection's goroutine ends.
	cancel context.CancelFunc
	done   chan struct{}
	// names is the key log's line of the list's session names, so that
	// the harness checks the rows, not only that a row shows. Only
	// Surfaces uses it.
	names string
	// dropped says that Surfaces dropped a surface that is not the
	// sessions list's shape and logged it: the log says it once. Only
	// Surfaces uses it.
	dropped bool
}

// Surfaces takes the connection's newest UI state (client.SurfacePainter):
// its first surface, the list, with the list's own seq. moseygui draws it
// only if it has the sessions list's shape (sessionsui.Check, ui.md
// §7.1), and with no mosey_keys: the connection gets ui with no grant,
// also from a host whose MoseyForwardUI is refuse, so a compromised host
// must not draw a surface of its own choice there (ui.md §3.4) [D:
// Claude, 2026-12-16, Dan's standing call: refuse means that the host
// shows no window of its own]. Anything else is dropped, and the first
// drop of each list is logged.
func (l *sessionsList) Surfaces(s *a2ui.Surfaces) {
	var shown *a2ui.Surface
	var remote uint64
	for x := range s.All() {
		c, err := sessionsui.Check(x)
		if err != nil {
			if !l.dropped {
				l.dropped = true
				uilogf("sessions list of %s dropped: %v", l.host, err)
			}
			break
		}
		remote, c.Seq = x.Seq, l.seq
		shown = c
		break
	}
	if names := rowNames(shown); names != l.names {
		l.names = names
		keylogf("sessions list host=%s names=%s", l.host, names)
	}
	w := l.w
	w.mu.Lock()
	l.surface, l.remote = shown, remote
	wins := w.syncWindows()
	w.mu.Unlock()
	w.invalidateAll(wins)
}

// rowNames is the session names of the list s, each quoted, in the
// order of its rows: the "name" of each entry of /sessions (ui.md §7.1).
// It is for the key log only.
func rowNames(s *a2ui.Surface) string {
	if s == nil {
		return ""
	}
	var names []string
	for _, m := range s.Data.O {
		if m.K != "sessions" || m.V.Kind != a2ui.Array {
			continue
		}
		for _, r := range m.V.A {
			names = append(names, strconv.Quote(member(r, "name")))
		}
	}
	return strings.Join(names, " ")
}

// member is the string k of the object v, or "".
func member(v a2ui.Value, k string) string {
	for _, m := range v.O {
		if m.K == k && m.V.Kind == a2ui.String {
			return m.V.S
		}
	}
	return ""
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
	ctx, cancel := context.WithCancel(context.Background())
	l := &sessionsList{w: w, host: host, seq: sessionsSeqTop - uint64(w.ui.listsOpened),
		path: frame.Path{Here: w.host.Name, Remote: remote}, presses: make(chan a2ui.ActionEvent, maxPresses),
		cancel: cancel, done: make(chan struct{})}
	w.ui.listsOpened++
	w.ui.lists = append(w.ui.lists, l)
	w.mu.Unlock()
	keylogf("sessions open host=%s id=%d", host, l.seq)
	go func() {
		defer close(l.done)
		defer cancel()
		// The connection's log goes where moseygui's own lines go.
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
		err := app.Sessions(ctx, w.env.Environ.List(), w.host,
			app.Options{Version: version, Server: serverBinary(w.host.Executable)}, nil, host, l, os.Stderr, w.Ask, w.Passphrase, log)
		uilogf("sessions list of %s closed: %v", host, err)
		w.mu.Lock()
		w.ui.lists = slices.DeleteFunc(w.ui.lists, func(o *sessionsList) bool { return o == l })
		wins := w.syncWindows()
		w.mu.Unlock()
		keylogf("sessions closed host=%s id=%d", host, l.seq)
		w.invalidateAll(wins)
	}()
}

// closeLists ends every sessions list's connection and waits for each
// to end, so that END reaches each server before moseygui exits (ui.md
// §3.7). The session's window calls it when it ends, and main before
// the exit. The copy question that shows gets no (ui.md §7.4).
func (w *window) closeLists() {
	// A list that waits for the copy question's answer gets no: it ends
	// all the same.
	w.endQuestions()
	w.mu.Lock()
	lists := slices.Clone(w.ui.lists)
	w.mu.Unlock()
	for _, l := range lists {
		l.cancel()
	}
	for _, l := range lists {
		<-l.done
	}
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
	session := member(ev.Context, "session")
	select {
	case l.presses <- ev:
		keylogf("sessions press host=%s source=%s action=%s session=%q", l.host, a2ui.LogID(source), a2ui.LogID(ev.Name), session)
	default:
		uilogf("sessions press host=%s action=%s dropped: %d presses wait", l.host, a2ui.LogID(ev.Name), maxPresses)
	}
	// moseygui acts on the press itself: a new window, with its own
	// login, attaches to the session or starts a new one (ui.md §7.1)
	// [D: Dan, 2026-12-16]. proto only logs the press, which still goes
	// to it, so the server's log shows what the user did.
	w.openSessionsWindow(l.host, ev.Name, session)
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
