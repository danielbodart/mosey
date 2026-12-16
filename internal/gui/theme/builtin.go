package theme

import (
	"image/color"
	"strconv"
)

// builtin is the built-in theme (ui.md §7.2): a set of tokens of the same
// structure as a theme file, which the file overrides token by token. It
// holds the Dracula colours (MIT licence), from Dracula's terminal
// specification, Dan's standard (G6), for the terminal, and the look of
// direction B, "Shell", for the surfaces (ui.md §7.2, §7.3).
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

	// Direction B, "Shell" (Dan, 2026-12-16, step 25 of
	// docs/plans/gui-and-platforms.md): a dark ink, a dark panel, light
	// text and a mint focus colour, from the mockup that Dan chose. The
	// terminal keeps Dracula (G6).
	c("shell.ink", 0x0d0f14)
	c("shell.text", 0xe4e6eb)
	c("shell.dim", 0x9aa0ab)
	c("shell.mint", 0x5fe3b8)

	// The surfaces, by Material Design 3's names. The focus colour is
	// never red, blue or purple: those are trust colours of the frame
	// (ui.md §13). So color.primary is the focus colour, not Dracula's
	// purple, which marks a remote session [D: Dan, 2026-12-16].
	ref("color.focus", Color, "shell.mint")
	ref("color.surface", Color, "shell.ink")
	// The panel is a little translucent: a window that the compositor
	// shows with its alpha lets the desktop through (ui.md §7.2).
	t["color.surface-container"] = Token{Type: Color, Value: color.NRGBA{R: 0x14, G: 0x16, B: 0x1d, A: 0xf0}}
	// A chip's fill: white at 8% over the panel, as in the mockup.
	t["color.surface-container-high"] = Token{Type: Color, Value: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}}
	ref("color.on-surface", Color, "shell.text")
	ref("color.on-surface-variant", Color, "shell.dim")
	ref("color.primary", Color, "color.focus")
	ref("color.on-primary", Color, "shell.ink")
	t["color.secondary-container"] = Token{Type: Color, Value: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0f}}
	ref("color.on-secondary-container", Color, "shell.text")
	// The edge of a default button, and the hairline edge of a surface
	// without the focus: white at 14% and at 7%.
	t["color.outline"] = Token{Type: Color, Value: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x24}}
	t["color.outline-variant"] = Token{Type: Color, Value: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x12}}

	// The scale, in steps of 4 px, as Tailwind's.
	px("spacing.1", 4)
	px("spacing.2", 8)
	px("spacing.3", 12)
	px("spacing.4", 16)
	ref("spacing.pad", Dimension, "spacing.1")
	ref("spacing.gap", Dimension, "spacing.3")
	// The sizes of the mockup.
	px("size.row", 44)
	px("radius.window", 14)
	px("radius.row", 10)
	px("radius.button", 9)
	px("radius.chip", 6)
	px("border.focus", 2)
	px("border.edge", 1)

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
