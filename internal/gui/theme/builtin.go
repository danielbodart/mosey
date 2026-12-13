package theme

import (
	"image/color"
	"strconv"
)

// builtin is the built-in theme (ui.md §7.2): a set of tokens of the same
// structure as a theme file, which the file overrides token by token. It
// holds the Dracula colours (MIT licence), from Dracula's terminal
// specification, Dan's standard (G6), with the look that moseygui drew
// before the theme (ui.md §7.3).
//
// Its colour tokens have Material Design 3's names, and its sizes stand on
// one scale, spacing.1 to spacing.4, as herdr's and GPUI's Tailwind-like
// scale does (S9 FINDINGS §3.1). The named tokens point into the palette
// and the scale, so a file can change one Dracula colour, or one step of
// the scale, and each token that names it follows.
func builtin() Tokens {
	t := Tokens{}
	c := func(path string, v uint32) { t[path] = Token{Type: Color, Value: rgb(v)} }
	ref := func(path string, typ Type, to string) { t[path] = Token{Type: typ, Ref: to} }
	px := func(path string, v float64) { t[path] = Token{Type: Dimension, Value: v} }
	wt := func(path string, v int) { t[path] = Token{Type: FontWeight, Value: v} }

	// Dracula's palette, by Dracula's names.
	c("dracula.background", 0x282a36)
	c("dracula.current-line", 0x44475a)
	c("dracula.foreground", 0xf8f8f2)
	c("dracula.comment", 0x6272a4)
	c("dracula.orange", 0xffb86c)
	c("dracula.purple", 0xbd93f9)
	for i, v := range ansi {
		c(ansiPath(i), v)
	}

	// The terminal (G6, G7).
	ref("terminal.foreground", Color, "dracula.foreground")
	ref("terminal.background", Color, "dracula.background")
	// The cursor is drawn over its cell, so it is translucent.
	t["terminal.cursor"] = Token{Type: Color, Value: color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0xa0}}
	// The background of selected cells (§3.3): Dracula's "Current Line /
	// Selection". The text keeps its colour.
	ref("terminal.selection", Color, "dracula.current-line")
	// The background of a search match (§3.2): orange, so that it shows
	// apart from a selection. Its text takes the terminal's background.
	ref("terminal.match", Color, "dracula.orange")

	// The surfaces, by Material Design 3's names.
	ref("color.surface", Color, "dracula.background")
	ref("color.surface-container", Color, "dracula.current-line")
	ref("color.on-surface", Color, "dracula.foreground")
	t["color.on-surface-variant"] = Token{Type: Color, Value: color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0x8c}}
	ref("color.primary", Color, "dracula.purple")
	ref("color.on-primary", Color, "dracula.foreground")
	ref("color.secondary-container", Color, "dracula.comment")
	ref("color.on-secondary-container", Color, "dracula.foreground")

	// The scale, in steps of 4 px, as Tailwind's.
	px("spacing.1", 4)
	px("spacing.2", 8)
	px("spacing.3", 12)
	px("spacing.4", 16)
	ref("spacing.pad", Dimension, "spacing.1")
	ref("radius.button", Dimension, "spacing.1")

	// The text: the terminal's size (FontSize) for the body, and the
	// sizes that moseygui drew before the theme for the others.
	px("typography.body.size", FontSize)
	wt("typography.body.weight", 400)
	px("typography.caption.size", FontSize*0.85)
	wt("typography.caption.weight", 400)
	px("typography.title.size", FontSize*1.25)
	wt("typography.title.weight", 700)
	return t
}

// ansi is Dracula's 16 ANSI colours: black, red, green, yellow, blue,
// magenta, cyan, white, then the bright eight.
var ansi = [16]uint32{
	0x21222c, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xff79c6, 0x8be9fd, 0xf8f8f2,
	0x6272a4, 0xff6e6e, 0x69ff94, 0xffffa5, 0xd6acff, 0xff92df, 0xa4ffff, 0xffffff,
}

func ansiPath(i int) string { return "terminal.ansi." + strconv.Itoa(i) }

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}
