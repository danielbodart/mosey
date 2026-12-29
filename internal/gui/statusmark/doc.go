// Package statusmark is what moseygui shows of the program status
// records (OSC 7501, docs/spec/screen.md §4.11): a mark and the app in
// the top line of the title bar, "● App · Title" (docs/spec/
// terminal.md §1.6, "Program status"). The window title carries
// no status.
//
// The aim is herdr's: the user never hunts for the stuck program. Each
// window says if its program works, waits for the user, or is done.
//
// The bar shows one record: the one that mosey -list shows (emu.Summary),
// so the two always agree. The mark comes from the record's state alone,
// and mosey draws it. The far side controls every record, so the package
// keeps the record's text out: only the app shows, held to its grammar
// and cut. A record never changes the bar's colour or its hop chain
// (internal/gui/titlebar): those show what has the keyboard, and a
// program cannot forge them.
//
// done and error are events, not states. Watch hides the mark of each
// one once the window has had the focus, as herdr does. The app stays
// while the program has any record, in every state, as herdr keeps a
// program's name while the program runs.
//
// The package is pure Go, with no Gio and no cgo, so the root module's
// tests and fuzz targets cover it (gui-and-platforms.md §3.8). cmd/moseygui
// draws the mark.
package statusmark
