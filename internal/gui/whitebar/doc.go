// Package whitebar is moseygui's white bar: the top row of the terminal
// in reverse video, as the terminal client's status line is
// (docs/spec/ui.md §2). The terminal client draws R3's reconnect notice
// there. moseygui also shows there why it refused a file that it watches,
// the layout file (ui.md §11) and the theme file (§7.2).
//
// moseygui draws the bar itself, rather than the client over the screen,
// so that its own notices and R3's share the row: neither covers the
// other (client.Noticer). The text is printable ASCII, one cell a byte,
// as the client's statusLine is: an error may quote a file, and the bar
// draws no control character and needs no width table.
package whitebar
