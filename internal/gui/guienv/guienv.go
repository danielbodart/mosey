// Package guienv is what moseygui takes from the environment its main
// read: the settings the headless harness gives it, how it reaches the
// desktop's session bus, the home the title bar shows as "~", where the
// user's galley listens, and the environment of the programs it starts.
//
// It is in the root module, not in cmd/moseygui, so that mise run check
// tests and fuzzes its parse: cmd/moseygui is a module of its own that
// needs cgo (G2 in docs/plans/gui-and-platforms.md).
package guienv

import (
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/galleyask"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Env is moseygui's part of the environment, parsed once.
type Env struct {
	// Screen is MOSEYGUI_SCREEN: a file that gets the screen's text on
	// each new screen, so the harness can wait for a prompt (GO6); "" is
	// none.
	Screen string
	// Keylog is MOSEYGUI_KEYLOG=1: log every key, focus and pointer
	// event (GO3, GO6).
	Keylog bool
	// Buttons, if ButtonsSet, is MOSEYGUI_BUTTONS: a button layout in
	// GNOME's form that wins over the desktop's. The harness's headless
	// sway has no settings portal.
	Buttons    string
	ButtonsSet bool
	// BusAddress is $DBUS_SESSION_BUS_ADDRESS, or "": then the bus is the
	// socket "bus" in Dirs.Runtime, if it is there.
	BusAddress string
	// Galley is the socket of the user's galley, which asks the UI grant
	// when it is there (ui.md §3.4): $GALLEY_SOCKET, else galley/sock in
	// Dirs.Runtime, as galley's own client finds it, or "" for none.
	Galley string
	// Dirs are the user's directories: Home for the bar's "~", Runtime
	// for the session bus.
	Dirs userenv.Dirs
	// Environ is what a new window and a link opener inherit: the whole
	// environment less MOSEY_FROM, which only the mosey that a terminal
	// started may read (bootstrap.md §9.2.4). A new window is given its
	// own.
	Environ userenv.Environ
}

// Parse is the Env that e gives.
func Parse(e userenv.Environ) Env {
	buttons, set := e.Lookup("MOSEYGUI_BUTTONS")
	dirs := userenv.ParseDirs(e)
	return Env{
		Screen:     e.Get("MOSEYGUI_SCREEN"),
		Keylog:     e.Get("MOSEYGUI_KEYLOG") == "1",
		Buttons:    buttons,
		ButtonsSet: set,
		BusAddress: e.Get("DBUS_SESSION_BUS_ADDRESS"),
		Galley:     galleyask.Socket(e.Get("GALLEY_SOCKET"), dirs.Runtime),
		Dirs:       dirs,
		Environ:    e.Without(bootstrap.FromVar),
	}
}
