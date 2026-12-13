// Package theme is moseygui's look (docs/spec/ui.md §7.2): the built-in
// theme, the theme file's parser, and the map from each component and
// variant of catalog v1 to the theme's tokens.
//
// The built-in theme is Dracula (G6 in docs/plans/gui-and-platforms.md),
// as a set of tokens of the same structure as a theme file. The file,
// theme.json in the user's config directory, is in the W3C Design Tokens
// format, in a small subset, and overrides the built-in tokens one by
// one. Parse resolves the references over both and gives a Theme: each
// token that moseygui draws with, as a value. A Theme never changes in
// place, so a window draws a frame with one while the watch reads the
// next.
//
// The theme's terminal foreground, background and 16 colours are also
// what the client sends to the server, so that the emulator answers OSC
// 10, 11 and 4 with what the user sees (G7). Thus they are screen.Color
// values too (Theme.Reported).
//
// The package is pure Go in the root module, not in cmd/moseygui, which
// is a module of its own: so the parser has its tests and fuzz target
// where `mise run check` runs them (ui.md §1).
package theme
