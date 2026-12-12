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
// Step 22 (b) gives the model and the JSON checks, and step 22 (e) gives
// Events the action event (ui.md §6). Events has the shape of the
// terminal's input stream, written again here because the package
// imports nothing from the terminal side. Surfaces is still empty: its
// only diff is the empty one, and Apply refuses any byte. Step 22 (d)
// gives it its TLV form and its diff (ui.md §4.2, §4.4).
package a2ui
