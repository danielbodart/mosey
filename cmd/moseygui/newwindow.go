package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"gioui.org/io/key"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/newwindow"
)

// newWindowKey takes Ctrl+Shift+N, which opens a new window where the
// shell is, as in GNOME Console (§3.6). It is true when the window took
// the key, which then does not go to the program. A held key opens one
// window: its repeats come while the press is still in w.eaten.
func (w *window) newWindowKey(e key.Event) bool {
	if e.State != key.Press || e.Modifiers.WithoutLocks() != key.ModCtrl|key.ModShift || e.Name != "N" {
		return false
	}
	if !w.eaten[e.Name] {
		w.openWindow()
	}
	return true
}

// openWindow starts a new moseygui for the launch that newwindow.For
// gives from the newest screen. The window does not wait for it.
func (w *window) openWindow() {
	w.mu.Lock()
	if jump := w.jump; jump != "" {
		w.mu.Unlock()
		// The top is B, reached through the jump host A, and its name
		// is the one A's DNS resolves (G21 (2)). A window that started
		// B straight from here could reach another machine of that
		// name. The new window through the chain is jump.md §14.4;
		// until it lands, the key opens no window.
		keylogf("new window refused jump=%q", jump)
		log.Printf("moseygui: opening a new window: the session is through the jump host %s, and a new window through a jump host is not done yet (jump.md §14.4)", jump)
		return
	}
	f := newwindow.Facts{Remote: w.remote, Here: w.here}
	if w.grid != nil {
		f.Cwd, f.Container, f.FarRemote, f.Server = w.grid.Cwd, w.grid.Container.Name, w.grid.FarRemote, w.grid.Host
	}
	w.mu.Unlock()
	l := newwindow.For(f)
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
