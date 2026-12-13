package theme

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/screen"
)

// Cell is what moseygui draws a terminal cell with: its colours and the
// attributes that change the glyph or add a line. It is comparable, so
// that neighbouring cells of one style join into one run.
type Cell struct {
	Fg, Bg       color.NRGBA
	Bold, Italic bool
	Underline    bool
}

// Cell is how a cell of style s is drawn. An RGB colour is drawn as it
// is, never mapped to the palette: the server's shell has
// COLORTERM=truecolor whatever the client [D: Dan, 2026-12-13; server.md
// §2.5], and moseygui is the client that can show every colour. It is
// here, not in cmd/moseygui, so that `mise run check` tests it.
func (t *Theme) Cell(s screen.Style) Cell {
	c := Cell{
		Fg:        t.Resolve(s.Fg, t.Foreground),
		Bg:        t.Resolve(s.Bg, t.Background),
		Bold:      s.Attrs&screen.Bold != 0,
		Italic:    s.Attrs&screen.Italic != 0,
		Underline: s.Attrs&(screen.Underlined|screen.DoubleUnderline|screen.CurlyUnderline) != 0,
	}
	if s.Attrs&screen.Reverse != 0 {
		c.Fg, c.Bg = c.Bg, c.Fg
	}
	if s.Attrs&screen.Faint != 0 {
		c.Fg.A = 0xa0
	}
	if s.Attrs&screen.Invisible != 0 {
		c.Fg = c.Bg
	}
	return c
}
