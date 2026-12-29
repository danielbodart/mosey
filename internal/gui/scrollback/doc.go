// Package scrollback is moseygui's history: the lines that scrolled off
// the remote screen, the view that scrolls back through them, and search
// (docs/spec/terminal.md §2).
//
// Under a terminal, the mosey client prints each history line into the
// local terminal, and the terminal keeps the scrollback
// (docs/spec/screen.md §2.5). In moseygui the window is the terminal, so
// it must keep the lines itself. Add takes them from the screen state's
// History by number, with the same rules as the client's renderer (§8.7):
// each line once, one marker row for a gap, and nothing for a number that
// goes back.
//
// The view scrolls as GNOME Console's does (glide.go): in pixels, so it
// can stop between rows, with a glide after a flick on the touchpad.
// The glide is a pure function of the event times and the frame times
// that the window passes in, so its tests need no clock.
//
// The history's row numbers go on into the screen: the screen's row y is
// End()+y. Source gives these rows to a selection, so a selection can
// cover history rows and screen rows. Finder is the search that
// Ctrl+Shift+F opens: its text, and the match to show.
//
// It is pure Go with no GUI types, so it is tested here and not in the
// cgo module (gui-and-platforms.md §3.8). The remote program controls the
// text that search reads, so search has a fuzz target.
package scrollback
