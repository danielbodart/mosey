package theme

import (
	"image/color"
	"time"

	"github.com/danielbodart/mosey/internal/gui/cursor"
	"github.com/danielbodart/mosey/internal/gui/decor"
)

// palettes adds the built-in palettes, and the terminal's tokens, which
// are Dracula's (G6, G7).
func palettes(b tokens) {
	// Dracula's palette, by Dracula's names.
	b.c("dracula.background", 0x282a36)
	b.c("dracula.current-line", 0x44475a)
	b.c("dracula.foreground", 0xf8f8f2)
	b.c("dracula.comment", 0x6272a4)
	b.c("dracula.orange", 0xffb86c)
	b.c("dracula.purple", 0xbd93f9)
	for i, v := range ansi {
		b.c(ansiPath(i), v)
	}

	// The terminal (G6, G7).
	b.ref("terminal.foreground", Color, "dracula.foreground")
	b.ref("terminal.background", Color, "dracula.background")
	// The cursor is drawn over its cell, so it is translucent.
	b.rgba("terminal.cursor", color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0xa0})
	// The background of selected cells (terminal.md §3): Dracula's "Current
	// Line / Selection". The text keeps its colour.
	b.ref("terminal.selection", Color, "dracula.current-line")
	// The background of a search match (terminal.md §2): orange, so that it
	// shows apart from a selection. Its text takes the terminal's
	// background.
	b.ref("terminal.match", Color, "dracula.orange")
	// JetBrains Mono, the font inside moseygui (G6): the family name
	// inside cmd/moseygui/fonts.
	b.fam("font.terminal.family", "JetBrains Mono")
	// The margin left and right of the cells. GNOME Console puts 6px
	// each side of its terminal and none above or below (src/style.css,
	// `.terminal-window vte-terminal`, at cc9628b), and mosey matches the
	// terminals people use beside it.
	b.px("terminal.side-pad", 6)
	// An underline, a strike and a line cursor: GTK's default
	// gtk-cursor-aspect-ratio, which VTE uses (internal/gui/cursor).
	b.num("terminal.line-ratio", cursor.AspectRatio)
	// A curly underline's height (internal/gui/decor).
	b.num("terminal.curl-height", decor.CurlHeight)
	// The search bar shows "wrapped" after a step that went round an
	// end long enough to read one word, short enough that it is gone by
	// the next step or so [D]. The next step or key clears it too.
	b.ms("history.wrap-show", 2*time.Second)

	// Direction B, "Shell" (Dan, 2026-12-16, step 25 of
	// docs/plans/gui-and-platforms.md): a dark ink, a dark panel, light
	// text and a mint focus colour, from the mockup that Dan chose. The
	// terminal keeps Dracula (G6).
	b.c("shell.ink", 0x0d0f14)
	b.c("shell.text", 0xe4e6eb)
	b.c("shell.dim", 0x9aa0ab)
	b.c("shell.mint", 0x5fe3b8)

	// libadwaita's colours, by its names: the accent colours that
	// Console uses, --accent-red, --accent-blue and --accent-purple, and
	// in dark mode --headerbar-bg-color; and green 3 of its palette
	// (libadwaita documentation, "CSS Variables" and "Named Colors").
	b.c("adwaita.red", 0xe62d42)
	b.c("adwaita.blue", 0x3584e4)
	b.c("adwaita.purple", 0x9141ac)
	b.c("adwaita.headerbar-dark", 0x2e2e32)
	b.c("adwaita.green-3", 0x33d17a)
}

// ansi is Dracula's 16 ANSI colours: black, red, green, yellow, blue,
// magenta, cyan, white, then the bright eight.
var ansi = [16]uint32{
	0x21222c, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xff79c6, 0x8be9fd, 0xf8f8f2,
	0x6272a4, 0xff6e6e, 0x69ff94, 0xffffa5, 0xd6acff, 0xff92df, 0xa4ffff, 0xffffff,
}
