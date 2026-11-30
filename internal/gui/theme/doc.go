// Package theme is moseygui's colours: the Dracula theme, built in (G6 in
// docs/plans/gui-and-platforms.md: no colour choice in v1), and the rule
// that turns a screen.Color into the colour a pixel gets.
//
// The theme's foreground, background and 16 colours are also what the
// client sends to the server, so that the emulator answers OSC 10, 11 and
// 4 with what the user sees (G7). Thus they are screen.Color values too.
package theme
