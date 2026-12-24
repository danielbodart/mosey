// S15 is a module of its own, as every spike is (AGENTS.md). cmd/probe
// runs on Windows and needs only golang.org/x/sys; cmd/analyze runs on
// Linux and feeds probe's captures into tuios.dev/vt, the emulator mosey
// pins (D23).
module mosey.spike/s15-conpty

go 1.27

require (
	golang.org/x/sys v0.50.0
	tuios.dev/vt v0.3.2
)

require (
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20260812204455-68fa937c71be // indirect
	github.com/charmbracelet/x/ansi v0.11.8 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.28 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	go.mitchellh.com/libghostty v0.0.0-20260920220152-31b65cdc24cf // indirect
	golang.org/x/sync v0.22.0 // indirect
	tuios.dev/progstatus v0.1.0 // indirect
)
