// Command moseygui is mosey in its own window, built with Gio
// (docs/plans/gui-and-platforms.md). It runs internal/app, the code of
// the mosey command, with the window as its frontend (G5): the command
// line, the bootstrap and the session are mosey's own, and this command
// only opens the window, draws the screens the session gives it, and
// turns the window's keys into the bytes a terminal sends.
//
// It is a Go module of its own because Gio needs cgo (G2): the root
// module stays CGO_ENABLED=0, and Gio is not in its go.sum. The logic is
// in the root module's internal/gui packages, with their tests (§3.8).
// What is here is the Gio glue.
//
// MOSEYGUI_KEYLOG=1 logs every focus change and key event the window
// gets, to find where keys stop if the input freeze of 2026-11-30 comes
// back (GO3). Its line "keys ready=true" says that a frame has run
// with the keyboard focus on the window and on the terminal's input
// handler, so a key that comes from then on is not lost. The headless
// harness waits for it before it types (GO6).
// It also logs every pointer event with its modifiers, and the size of
// one cell, so that the harness can find the cell under a pixel and see
// when Shift reached the window. It logs the title bar's height, what
// the bar shows, the window's mode and each window button's action
// (bar.go). The cells start under the bar.
//
// MOSEYGUI_SCREEN=PATH is a test aid: on each new screen, moseygui writes
// the screen's text rows to PATH. The headless harness
// (scripts/gui-harness.sh) waits on it, for example until the prompt
// shows, rather than wait for a fixed time (GO6).
package main

import (
	"os"

	gioapp "gioui.org/app"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/userenv"
)

// version is set at build time (scripts/build-gui.sh); a plain go build
// says so rather than claim a release.
var version = "dev"

// main reads the environment and the arguments, as only a main does
// (CLAUDE.md, Style), and gives them to the window and to app.Main, which
// parse them.
func main() {
	environ := os.Environ()
	w := newWindow(guienv.Parse(userenv.New(environ)))
	go func() {
		os.Exit(app.Main(os.Args, environ, app.Options{Version: version, Frontend: w, Server: serverBinary()}))
	}()
	// Gio's event loop must own the main goroutine.
	gioapp.Main()
}
