// Package a2ui is the UI model of G20 (docs/spec/ui.md §4 to §7): the
// values, the components, catalog v1 as a Go table, the checks of an A2UI
// JSON line, and the two SSP objects of the UI channel (ui.md §3.1): the
// UI state, Surfaces, which the server sends, and the UI event stream,
// Events, which the client sends.
//
// The UI is its own SSP instance on its own channel of the connection, not
// a part of the terminal's, so that a key echo never waits behind a large
// UI version (ui.md §3.1, spike S14). That is why these are objects of
// their own, and why the package imports nothing from the terminal side:
// not screen, not userinput, not ssp (G20 (2)). Each type satisfies
// ssp.State structurally.
//
// A program sends data from a fixed catalog, never code (PLAN §1 reason
// 4). So every line from the session socket is hostile: CheckJSONLine
// checks it in full against the grammar, the catalog and the bounds
// before anything changes, and NewSurface and Surface.Apply check the
// whole surface that results on a copy (ui.md §5.3). A surface is never
// changed in place (ui.md §4.4, copy on write). The model is spike S13's
// (spikes/s13-a2ui/a2ui), written again here.
//
// Surfaces writes and reads the TLV records of ui.md §4.2 (wire.go). Its
// Apply reads a diff from the server, which is hostile, in full against
// the bounds and the catalog, applies it to a copy, checks the result
// (each changed surface within MaxSurface, at most MaxSurfaces), and
// commits all of it or nothing. A part of a later release is skipped, or
// makes only its surface unreadable, so an older client does not end the
// session on a newer server's diff (versioning.md §8). Step 22 (e) gives
// Events the action event (ui.md §6). Events has the shape of the
// terminal's input stream, written again here because the package
// imports nothing from the terminal side.
package a2ui
