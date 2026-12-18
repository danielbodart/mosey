// Package testkit holds the packages that only tests use: netsim (the
// simulated network of D18), screentest (screen.Grids from fuzz bytes),
// sshdtest (the far side of a throwaway sshd), guiload (what the GUI
// loads, for darwin tests), uiowner (a test owner on the session
// socket, a program that the GUI harness runs; ui.md §16) and fakegalley
// (a stand-in for galley that answers the UI grant, also run by the GUI
// harness; ui.md §3.4).
//
// Their code is in non-test files, because other packages' tests import
// it and go test does not allow cgo in a _test.go file. So the tree must
// say what the file names do not: none of it ships. Everything under this
// folder is test support, and its guard test fails if a non-test file
// outside it imports any of it.
package testkit
