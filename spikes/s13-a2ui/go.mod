// S13 is a module of its own, as every spike is. Its path is under mosey's,
// so that it can import mosey's internal packages (ssp, userinput,
// testkit/netsim) for the synced-state test.
module github.com/danielbodart/mosey/spikes/s13-a2ui

go 1.27

replace github.com/danielbodart/mosey => ../..

// The same Gio as cmd/moseygui: Dan's fork (G14).
replace gioui.org => github.com/danielbodart/gio v0.10.4-0.20261202131513-6e2d8452c381

require (
	gioui.org v0.10.4-0.20261130100621-140e82ce989e
	github.com/danielbodart/mosey v0.0.0
	github.com/fxamacker/cbor/v2 v2.10.0
)

require (
	gioui.org/shader v1.0.9 // indirect
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261125122737-8ed499892fb4 // indirect
	github.com/charmbracelet/x/ansi v0.12.0 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.31 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	github.com/xo/terminfo v1.3.1 // indirect
	go.mitchellh.com/libghostty v0.0.0-20260920220152-31b65cdc24cf // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/exp/shiny v0.0.0-20250408133849-7e4ce0ab07d0 // indirect
	golang.org/x/image v0.26.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	tuios.dev/progstatus v0.1.1 // indirect
	tuios.dev/vt v0.3.2 // indirect
)
