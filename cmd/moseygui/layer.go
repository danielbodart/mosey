package main

import (
	"time"

	gioapp "gioui.org/app"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/bell"
	"github.com/danielbodart/mosey/internal/gui/clipwrite"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/screen"
)

// The window's stack (jump.md §14.3): a hand-up puts B on top of A in the
// same window, and A comes back when B ends. The client runs the stack
// and tells the window which session is the top (client.Layered). Each
// session draws on a layer of its own, and keeps its own grid,
// scrollback, search, title and marks: sessionView. The window shows the
// top's layer. The view that shows is the window's own, embedded in it,
// so the code that draws, scrolls and selects reads it as before; Show
// swaps the new top's view in and keeps the old top's in its layer.

// sessionView is what each session of the window keeps of its own. The
// window's shows; a layer that does not show keeps its own in saved.
// Both are under the window's mu.
type sessionView struct {
	// grid is the newest screen.
	grid *screen.Grid
	// title is the window's name that the program set (Render).
	title string
	// history is the session's own scrollback (terminal.md §2). find is the
	// search in it, and wrapUntil when the search bar stops showing
	// "wrapped".
	history   scrollback.Scrollback
	find      scrollback.Finder
	wrapUntil time.Time
	// remote is the client's own remote fact: the host as the user typed
	// it, or "" for this machine. here is this machine's name, and homes
	// the homes that the directory line knows (SetRemote in bar.go).
	// jump is the chain that the session is reached through, or the
	// zero Jump (SetJump): the bar shows "jump › host" (jump.md §7.6),
	// and a new window goes through it (§14.4).
	remote, here string
	jump         client.Jump
	homes        map[string]string
	// status is the program status (status.go). Its focus is the
	// window's, and Show keeps it.
	status statusState
	// notice is R3's reconnect notice for the session, or "" (Notice).
	notice string
}

// take makes g the newest screen of v. It says whether g differs from the
// screen before.
func (v *sessionView) take(g *screen.Grid) bool {
	changed := v.grid == nil || !v.grid.Equal(g)
	v.grid = g.Clone()
	// Each history line goes into the history once, by number (terminal.md §2).
	// The clone's lines are the screen state's, which it never writes
	// again.
	v.history.Update(v.grid)
	if v.grid.Modes.AltScreen {
		// The alternate screen has no history to scroll back to.
		v.history.Bottom()
	}
	// The window's name is the bar's top line, made safe to draw: the
	// remote program sets it (gui-and-platforms.md §3.8).
	v.title = titlebar.Text(g.Title)
	return changed
}

// layer is the painter of one session on the window's stack. A session
// that is not the top draws into its layer's saved view, so its screen
// and scrollback stay new, and Show draws it whole at once.
type layer struct {
	w *window
	// n numbers the layer for the key log: the session that the user
	// started is 1, and each layer that Layer makes has the next number.
	n int
	// saved is the session's view while another layer shows, under w.mu.
	saved sessionView
	// clip is the session's count of clipboard writes (OSC 52), under
	// w.mu: each session has its own count (internal/gui/clipwrite).
	clip clipwrite.Writes
	// bells is the session's count of bells, under w.mu
	// (internal/gui/bell).
	bells bell.Counter
}

var (
	_ client.Painter      = (*layer)(nil)
	_ client.Layered      = (*layer)(nil)
	_ client.RemoteMarker = (*layer)(nil)
	_ client.JumpMarker   = (*layer)(nil)
	_ client.Noticer      = (*layer)(nil)
)

// view is the session's view: the window's while it shows. The caller
// holds w.mu.
func (l *layer) view() *sessionView {
	if l.w.shown == l {
		return &l.w.sessionView
	}
	return &l.saved
}

// Layer is a new layer of the same window, for a session that a hand-up
// puts on top. It shows nothing until Show.
func (l *layer) Layer() client.Layered {
	w := l.w
	w.mu.Lock()
	defer w.mu.Unlock()
	w.layers++
	return &layer{w: w, n: w.layers}
}

// Show makes l the layer the window shows: its session is the top of the
// stack now (jump.md §14.3). The old top keeps its view in its layer.
func (l *layer) Show() {
	w := l.w
	w.mu.Lock()
	if w.shown == l {
		w.mu.Unlock()
		return
	}
	focus := w.status.focus
	if w.shown != nil {
		w.shown.saved = w.sessionView
	}
	w.sessionView, l.saved = l.saved, sessionView{}
	w.status.focus = focus
	w.shown = l
	// The selection, the menu and the drag were on the screen before
	// (followShown).
	w.shownSeq++
	w.active = time.Now()
	g, title := w.grid, w.title
	w.mu.Unlock()
	// The harness waits for it (scripts/gui-smoke.sh).
	keylogf("session shown layer=%d", l.n)
	w.shownChanged(g, title)
}

// shownChanged tells the harness and the compositor what the window shows
// now: the screen g and the program's title, after a Render or a Show.
func (w *window) shownChanged(g *screen.Grid, title string) {
	if g != nil && drv.On() {
		drv.Screen(screenRows(g))
	}
	w.mu.Lock()
	named := title == w.named
	w.named = title
	w.mu.Unlock()
	if !named {
		name := "mosey"
		if title != "" {
			name = title
		}
		w.w.Option(gioapp.Title(name))
	}
	// The program status mark (status.go).
	w.statusUpdate()
	w.w.Invalidate()
}

// followShown drops what the event loop holds of the screen before a Show:
// the selection, a drag and the menu, which were on another session's
// rows. Only the event loop's goroutine calls it, at each frame.
func (w *window) followShown() {
	w.mu.Lock()
	seq := w.shownSeq
	w.mu.Unlock()
	if seq == w.followed {
		return
	}
	w.followed = seq
	w.selecting.sel.Clear()
	w.selecting.dragging = false
	w.linking.open = false
}

// The painter: what the session draws with.

// Render takes a new screen, and asks for a frame if the layer shows.
func (l *layer) Render(g *screen.Grid) error {
	w := l.w
	w.mu.Lock()
	v := l.view()
	changed := v.take(g)
	if text, ok := l.clip.Take(g.Clipboard, w.shown == l); ok {
		// The frame writes it: Gio's clipboard is the event loop's.
		w.progClip, w.progClipWant = text, true
	}
	// A bell flashes the title bar (bar.go). The harness waits for the
	// log line (scripts/gui-smoke.sh).
	if l.bells.Rang(g.Bell, w.shown == l) && w.flash.Ring(time.Now()) {
		keylogf("bell flash")
	}
	if w.shown != l {
		// The session's own program status goes on while it is under
		// the top: it is not seen, so it has no focus (status.go).
		v.updateStatus(false)
		w.mu.Unlock()
		return nil
	}
	if changed {
		// New output starts the cursor's blink again, as a key does.
		w.active = time.Now()
	}
	title := v.title
	w.mu.Unlock()
	w.shownChanged(g, title)
	return nil
}

// Notice takes R3's notice (client.Noticer): the window draws the white
// bar itself, so that a refused layout file and R3's notice share it
// (whitebar, ui.md §11).
func (l *layer) Notice(text string) {
	w := l.w
	w.mu.Lock()
	l.view().notice = text
	shown := w.shown == l
	w.mu.Unlock()
	if shown {
		w.w.Invalidate()
	}
}

func (l *layer) Invalidate()     {} // every frame draws everything
func (l *layer) Enter() error    { return nil }
func (l *layer) Leave() error    { return nil }
func (l *layer) Resize(int, int) {}

// SetRemote takes the client's own remote fact (client.RemoteMarker):
// the bar is purple for a remote session (terminal.md §1.2). The directory line
// writes the far home as "~", from the grid's Home, which the server
// measures (docs/spec/screen.md §4.9). For a server that does not, a
// local session falls back to this user's home; in a remote one the path
// shows in full. The host and this machine's name are also what the bar
// shows as the host before the first screen (frame.TerminalFacts), and where
// a new window opens (newwindow.go).
func (l *layer) SetRemote(host string) {
	w := l.w
	home, name := w.env.Dirs.Home, w.host.Name
	w.mu.Lock()
	v := l.view()
	v.remote, v.here = host, name
	v.homes = titlebar.Homes(host != "", home, name)
	shown := w.shown == l
	w.mu.Unlock()
	if shown {
		// The bar's kind and host change with it.
		w.w.Invalidate()
	}
}

// SetJump takes the chain that the client reached the session through
// (client.JumpMarker): the bar shows its jump host before the session's
// host, "A › B" (jump.md §7.6, §14.3), and Ctrl+Shift+N opens a new
// window through it (§14.4, newwindow.go).
func (l *layer) SetJump(j client.Jump) {
	w := l.w
	w.mu.Lock()
	v := l.view()
	v.jump = j
	shown := w.shown == l
	w.mu.Unlock()
	if shown {
		w.w.Invalidate()
	}
}
