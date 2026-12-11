// S14 is a module of its own, as every spike is. Its path is under mosey's,
// so that it can import mosey's internal packages (pty, terminal) for the
// keygaps recorder.
module github.com/danielbodart/mosey/spikes/s14-key-echo

go 1.27

replace github.com/danielbodart/mosey => ../..

require github.com/danielbodart/mosey v0.0.0-00010101000000-000000000000

require (
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
)
