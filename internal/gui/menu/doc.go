// Package menu is moseygui's right-click menu: its items, where it shows,
// and which item a click hits (docs/spec/terminal.md §3).
//
// terminal.md §3: "Right-click menu: Copy, Paste, and Open link when the
// pointer is on a link." Gio has no context menu, so the window draws this
// one itself. Each item shows its shortcut at the right, as GTK menus do.
// The window gives the pointer's position, the cell size and the window
// size. The menu gives back the rectangle to draw and the item under a
// point. The window does the drawing and the actions.
//
// The package is pure Go with no Gio, so the root module's tests cover
// it (gui-and-platforms.md §3.8).
package menu
