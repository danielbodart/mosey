// Command moseygui is mosey in its own window, built with Gio
// (docs/plans/gui-and-platforms.md). It runs internal/app, the code of
// the mosey command, with the window as its frontend (G5): the command
// line, the bootstrap and the session are mosey's own, and this command
// only opens the window, draws the screens the session gives it, and
// turns the window's keys into the bytes a terminal sends.
//
// It is a Go module of its own because Gio needs cgo (G2): the root
// module stays CGO_ENABLED=0, and Gio is not in its go.sum. The logic is
// in the root module's internal/gui packages, with their tests
// (gui-and-platforms.md §3.8). What is here is the Gio glue.
//
// MOSEYGUI_DRIVER=1 turns the driver on (docs/spec/driver.md,
// internal/gui/driver): a socket of this user's alone, through which a
// program reads what the windows show and acts as the user does. Its
// event log is the key log (keylogf): every focus change, key event and
// pointer event, what the bar and each surface show, and the line "keys
// ready=true", which says that a frame has run with the keyboard focus
// on the window and on the terminal's input handler, so a key that comes
// from then on is not lost. The headless harness waits on the log and
// on the screen's rows rather than for a fixed time (GO6).
// moseygui -driver is the driver's client.
package main

import (
	"fmt"
	"os"
	"os/user"
	"runtime"
	"time"

	gioapp "gioui.org/app"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/userenv"
)

// version is set at build time (scripts/build-gui.sh); a plain go build
// says so rather than claim a release.
var version = "dev"

// main reads the environment, the arguments and the host facts, as only
// a main does (AGENTS.md, Style), and gives them to the window and to
// app.Main, which parse them.
func main() {
	attachConsole()
	environ, host := os.Environ(), readHost()
	g := guienv.Parse(userenv.New(environ))
	if len(os.Args) > 1 && os.Args[1] == "-driver" {
		// The driver's client opens no window (docs/spec/driver.md §3).
		os.Exit(driver.Main(os.Args[2:], g.Dirs, os.Stdin, os.Stdout, os.Stderr))
	}
	// The driver is off unless the user turns it on: then any process
	// of this user has the user's authority in the windows
	// (threat-model.md).
	var d driver.Sink = driver.Off{}
	var srv *driver.Server
	if g.Driver {
		var err error
		if srv, err = driver.Listen(g.Dirs, os.Getpid()); err != nil {
			fmt.Fprintf(os.Stderr, "moseygui: %v\n", err)
			os.Exit(1)
		}
		d = srv
	}
	w := newWindow(g, host, terminal.IsTerminal(os.Stdin), d)
	if srv != nil {
		go srv.Serve(w)
	}
	go func() {
		status := app.Main(os.Args, environ, host, app.Options{Version: version, Frontend: w, Server: serverBinary(host.Executable)})
		// Each sessions list sends END before the process exits, so its
		// sessions session ends at once (ui.md §3.7, §7.1).
		w.closeLists()
		// The driver's readers get the rest of the log first.
		d.Close()
		os.Exit(status)
	}()
	// Gio's event loop must own the main goroutine.
	gioapp.Main()
}

// readHost reads each host fact once, as cmd/mosey's main does. A fact
// that it cannot read stays at its zero value.
func readHost() userenv.Host {
	h := userenv.Host{UID: os.Getuid(), Zone: time.Local}
	if name, err := os.Hostname(); err == nil {
		h.Name = name
	}
	if dir, err := os.Getwd(); err == nil {
		h.Dir = dir
	}
	if exe, err := os.Executable(); err == nil {
		h.Executable = exe
	}
	if u, err := user.Current(); err == nil {
		// On Windows os/user gives DOMAIN\name; ssh's default User is
		// the name alone, as for cmd/mosey.
		h.User = userenv.LoginName(runtime.GOOS, u.Username)
	}
	return h
}
