package theme

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/gui/decor"
	"github.com/danielbodart/mosey/internal/screen"
)

// Cell is what moseygui draws a terminal cell with: its colours and the
// attributes that change the glyph or add a line. It is comparable, so
// that neighbouring cells of one style join into one run.
type Cell struct {
	Fg, Bg       color.NRGBA
	Bold, Italic bool
	// Underline is the underline's style, and UnderlineColor its colour:
	// the one SGR 58 set, else the text's (decor).
	Underline      decor.Underline
	UnderlineColor color.NRGBA
	// Strike is a line through the text (SGR 9), in the text's colour.
	Strike bool
}

// Cell is how a cell of style s is drawn. An RGB colour is drawn as it
// is, never mapped to the palette: the server's shell has
// COLORTERM=truecolor whatever the client [D: Dan, 2026-12-13; server.md
// §2.5], and moseygui is the client that can show every colour. It is
// here, not in cmd/moseygui, so that `mise run check` tests it.
func (t *Theme) Cell(s screen.Style) Cell {
	c := Cell{
		Fg:     t.Resolve(s.Fg, t.Foreground),
		Bg:     t.Resolve(s.Bg, t.Background),
		Bold:   s.Attrs&screen.Bold != 0,
		Italic: s.Attrs&screen.Italic != 0,
		Strike: s.Attrs&screen.Strikethrough != 0,
	}
	// The grid keeps one underline style at most (G6), but the order
	// still picks one if a forged grid had two.
	switch {
	case s.Attrs&screen.CurlyUnderline != 0:
		c.Underline = decor.Curly
	case s.Attrs&screen.DoubleUnderline != 0:
		c.Underline = decor.Double
	case s.Attrs&screen.Underlined != 0:
		c.Underline = decor.Single
	}
	if s.Attrs&screen.Reverse != 0 {
		c.Fg, c.Bg = c.Bg, c.Fg
	}
	if s.Attrs&screen.Faint != 0 {
		c.Fg.A = 0xa0
	}
	// An underline colour that the program set is drawn as it is set:
	// reverse and faint change the text, not it [D]. Without one, the
	// line is the text's colour.
	c.UnderlineColor = t.Resolve(s.Underline, c.Fg)
	if s.Attrs&screen.Invisible != 0 {
		// Concealed text hides its lines too.
		c.Fg = c.Bg
		c.Underline = decor.NoUnderline
		c.Strike = false
	}
	if c.Underline == decor.NoUnderline {
		// So that runs differ only by what is drawn.
		c.UnderlineColor = color.NRGBA{}
	}
	return c
}
