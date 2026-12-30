// Package guienv is what moseygui takes from the environment its main
// read: whether its driver is on, how it reaches the desktop's session
// bus and the accessibility bus, the home the title bar shows as "~", and the
// environment of the programs it starts.
//
// It is in the root module, not in cmd/moseygui, so that mise run check
// tests and fuzzes its parse: cmd/moseygui is a module of its own that
// needs cgo (G2 in docs/plans/gui-and-platforms.md).
package guienv

import (
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// DriverVar turns the driver on when it is 1.
const DriverVar = "MOSEYGUI_DRIVER"

// Env is moseygui's part of the environment, parsed once.
type Env struct {
	// Driver is MOSEYGUI_DRIVER=1: the driver's socket is on
	// (docs/spec/driver.md). It is an environment variable, not a flag,
	// because moseygui's flags are mosey's own, which app.Main parses,
	// and a desktop launcher sets no environment, so the driver is off
	// unless the user turns it on [D: Claude, 2026-12-23].
	Driver bool
	// BusAddress is $DBUS_SESSION_BUS_ADDRESS, or "": then the bus is the
	// socket "bus" in Dirs.Runtime, if it is there.
	BusAddress string
	// ATSPIBus is $AT_SPI_BUS_ADDRESS: the accessibility bus's address,
	// which turns the AT-SPI bridge on (docs/spec/accessibility.md), or
	// "": then the session bus's org.a11y.Bus gives it.
	ATSPIBus string
	// Dirs are the user's directories: Home for the bar's "~", Runtime
	// for the session bus.
	Dirs userenv.Dirs
	// Environ is what a new window and a link opener inherit: the whole
	// environment less MOSEY_FROM, which only the mosey that a terminal
	// started may read (bootstrap.md §9.2.4). A new window is given its
	// own.
	Environ userenv.Environ
	// Locale is the user's locale for the formats of A2UI's functions
	// (userenv.ParseLocale): every window's surfaces evaluate in it.
	Locale userenv.Locale
}

// Parse is the Env that e gives.
func Parse(e userenv.Environ) Env {
	return Env{
		Driver:     e.Get(DriverVar) == "1",
		BusAddress: e.Get("DBUS_SESSION_BUS_ADDRESS"),
		ATSPIBus:   e.Get("AT_SPI_BUS_ADDRESS"),
		Dirs:       userenv.ParseDirs(e),
		Environ:    e.Without(bootstrap.FromVar),
		Locale:     userenv.ParseLocale(e),
	}
}
