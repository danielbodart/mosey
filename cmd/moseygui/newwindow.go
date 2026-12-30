package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/newwindow"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// openWindow starts a new moseygui for the launch that newwindow.For
// gives from the newest screen, where the shell is, as in GNOME Console
// (terminal.md §7.1). The local action newWindow comes here (keymap.go); the
// built-in layouts bind it to Ctrl+Shift+N (ui.md §12). The window does
// not wait for it.
func (w *window) openWindow() {
	w.mu.Lock()
	f := newwindow.Facts{Remote: w.remote, Here: w.here}
	if w.grid != nil {
		f.Cwd, f.Container, f.FarRemote, f.Server = w.grid.Cwd, w.grid.Container.Name, w.grid.FarRemote, w.grid.Host
	}
	j := w.jump
	if j.Mark != "" {
		// The top is B, reached through the jump host A, and its name
		// is the one A's DNS resolves (G21 (2)): the new window goes
		// through the same chain (jump.md §14.4).
		f.Jump = &newwindow.Chain{Hop: j.Hop, Options: j.Options, Destination: j.Destination}
	}
	w.mu.Unlock()
	l := newwindow.For(f)
	if l.Args == nil {
		keylogf("new window refused jump=%q", j.Mark)
		log.Printf("moseygui: opening a new window through the jump host: %s", l.Refused)
		return
	}
	w.start(l)
}

// openSessionsWindow starts a new moseygui for a press on the sessions
// list of host: a window that attaches to the session that the press
// names, or one with a new session on host (ui.md §7.1) [D: Dan,
// 2026-12-16, option C]. It makes its own SSH login and its own agent
// approval, as a start from the desktop does. A press whose name or host
// is not in its grammar opens no window, and the log says why.
func (w *window) openSessionsWindow(host, action, session string) {
	l := newwindow.ForSessionsPress(host, action, session)
	if l.Args == nil {
		keylogf("sessions window refused host=%s action=%s session=%q", host, a2ui.LogID(action), session)
		log.Printf("moseygui: opening a window from the sessions list of %s: %s", host, l.Refused)
		return
	}
	w.start(l)
}

// start starts the new moseygui process of l, and does not wait for it.
func (w *window) start(l newwindow.Launch) {
	exe := w.host.Executable
	if exe == "" {
		log.Printf("moseygui: opening a new window: this program's own file is not known")
		return
	}
	cmd := exec.Command(exe, l.Args...)
	if st, err := os.Stat(l.Dir); l.Dir != "" && err == nil && st.IsDir() {
		// exec sets PWD to Dir too, so the new main's os.Getwd keeps the
		// shell's path through a symlink (§9.2.4).
		cmd.Dir = l.Dir
	}
	// The environment main read, less MOSEY_FROM; exec adds PWD to an
	// environment only when it reads this process's own, so it is added
	// here, as exec would.
	cmd.Env = w.env.Environ.List()
	if pwd, err := filepath.Abs(cmd.Dir); cmd.Dir != "" && err == nil {
		cmd.Env = append(cmd.Env, "PWD="+pwd)
	}
	if l.From != "" {
		cmd.Env = append(cmd.Env, bootstrap.FromVar+"="+l.From)
	}
	// Errors from the new window go where this window's go.
	cmd.Stderr = os.Stderr
	// mosey reads MOSEY_FROM only in the leader of a session, as a
	// terminal starts its command (§9.2.4).
	ownSession(cmd)
	keylogf("new window args=%q from=%q dir=%q", l.Args, l.From, cmd.Dir)
	if err := cmd.Start(); err != nil {
		log.Printf("moseygui: opening a new window: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}
