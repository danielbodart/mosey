// Package titlebar is what moseygui's title bar shows: two lines of text
// and one colour (docs/plans/gui-and-platforms.md §3.1).
//
// The top line is the title that the program sets. The second line is
// "host · ~/path": where the shell is, and the directory from OSC 7. Host
// tells how the bar finds the host. The colour
// shows what has the keyboard now, by the priority of the terminal
// indicator design (docs/spec/screen.md §8.8): root, then container, then
// remote, then local.
//
// GNOME Console makes each colour from an Adwaita accent colour. In dark
// mode, it sets the OKLCH lightness to 0.32 and the chroma to 32% of the
// accent's chroma (§3.1). This package does the same, so it has its own
// small sRGB to OKLCH conversion (oklch.go).
//
// The remote program controls the title, the directory, the host in the
// OSC 7 URI and the container name, so all of them are attacker input
// (§3.8). The server already
// applies the allow-list (docs/spec/screen.md §4). The window applies a
// stricter rule of its own: only printable text, cut to a fixed length.
// A name in the hop chain ("server › shell") has a stricter rule again:
// an allow-list of letters, digits, marks and ".-_:" (HopName). So a name
// cannot fake a hop, a separator or a tick. A fuzz target checks both
// rules.
//
// The package is pure Go, with no Gio and no cgo, so the root module's
// tests cover it (§3.8).
package titlebar
