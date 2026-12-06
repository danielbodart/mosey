// Package guiload loads into a test binary what the Gio GUI loads into
// every mosey on macOS. Only tests import it.
//
// G1 wants one binary on macOS that is both the GUI and the sandboxed
// server. GO2 asks if that works (docs/plans/gui-and-platforms.md). Gio
// needs cgo, links AppKit, QuartzCore and Metal, and at package start in
// every role locks the main thread and adds an NSNotificationCenter
// observer (S8 §7). This package does the same, with no Gio.
//
// The tests of internal/sandbox, internal/server and internal/spawn import
// it when they build for darwin with cgo. Then their sandboxed copies of
// the test binary carry the frameworks as a GUI binary does. CI runs them
// so in the macos job.
//
// It is a package, not a _test.go file, because go test does not allow
// cgo in a test file.
package guiload
