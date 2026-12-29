// Package links finds the link under the pointer in moseygui, and says
// whether the window may open it (docs/spec/terminal.md §6).
//
// G15: "Links: http and https only in v1. Ctrl+click opens a link. The URL
// shows when the pointer is on it. Other schemes do nothing."
//
// A cell has a link in one of two ways. The program can set an OSC 8
// hyperlink, which the screen package already checks (screen.SanitizeLink
// lets http, https and mailto through). Or the cell text can contain a
// plain http or https URL, which Detect finds. An OSC 8 link wins over a
// detected URL, because the program said what the link is.
//
// The remote program controls all of this text (gui-and-platforms.md §3.8),
// so Openable is the last gate before the desktop opens a URL. It is
// stricter than the screen package: http and https only, with a host, no
// userinfo, and printable ASCII only. Detect gives only URLs that Openable
// accepts, so the window never underlines a link that a click cannot open.
//
// The package is pure Go with no Gio, so the root module's tests and fuzz
// targets cover it (gui-and-platforms.md §3.8).
package links
