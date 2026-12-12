// Package a2ui holds the two SSP objects of the UI channel (G20,
// docs/spec/ui.md §3.1): the UI state, Surfaces, which the server sends,
// and the UI event stream, Events, which the client sends.
//
// The UI is its own SSP instance on its own channel of the connection, not
// a part of the terminal's, so that a key echo never waits behind a large
// UI version (ui.md §3.1, spike S14). That is why these are objects of
// their own, and why the package imports nothing from the terminal side:
// not screen, not userinput, not ssp (G20 (2)). Each type satisfies
// ssp.State structurally.
//
// Slice A (ui.md §1) gives the channel only, so both objects are empty
// for now: the only diff is the empty one, and Apply refuses any byte.
// Slice B (ui.md §4, §6) gives them their content: the surfaces, their
// TLV form and their diff, and the action event.
package a2ui
