// S9 is a module of its own, as every spike is. Its path is under mosey's,
// so that it can import mosey's internal packages (channel, netsim).
module github.com/danielbodart/mosey/spikes/s9-herdr-mods

go 1.27

replace github.com/danielbodart/mosey => ../..

// The same Gio as cmd/moseygui: Dan's fork (G14).
replace gioui.org => github.com/danielbodart/gio v0.10.4-0.20261202131513-6e2d8452c381

require (
	gioui.org v0.10.4-0.20261130100621-140e82ce989e
	github.com/danielbodart/mosey v0.0.0
	github.com/dop251/goja v0.0.0-20261203221755-2444fb574d84
	github.com/evanw/esbuild v0.28.2
	github.com/srwiley/oksvg v0.0.0-20261205032132-34f653cf59c4
	github.com/srwiley/rasterx v0.0.0-20261128054241-78f2104be592
)

require (
	gioui.org/shader v1.0.9 // indirect
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/exp/shiny v0.0.0-20250408133849-7e4ce0ab07d0 // indirect
	golang.org/x/image v0.26.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)
