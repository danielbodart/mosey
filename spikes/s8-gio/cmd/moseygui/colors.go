package main

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/screen"
)

// The colours are the Dracula theme (MIT licence), its terminal
// specification: Dan's choice for the spike, as in his Termux.
var (
	defaultFg   = rgb(0xf8f8f2)
	defaultBg   = rgb(0x282a36)
	cursorColor = color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0xa0}
)

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

// cellStyle is what the painter needs of a cell's style: comparable, so
// that runs of one style can be joined.
type cellStyle struct {
	fg, bg       color.NRGBA
	bold, italic bool
	underline    bool
}

func styleOf(s screen.Style) cellStyle {
	st := cellStyle{
		fg:        resolve(s.Fg, defaultFg),
		bg:        resolve(s.Bg, defaultBg),
		bold:      s.Attrs&screen.Bold != 0,
		italic:    s.Attrs&screen.Italic != 0,
		underline: s.Attrs&(screen.Underlined|screen.DoubleUnderline|screen.CurlyUnderline) != 0,
	}
	if s.Attrs&screen.Reverse != 0 {
		st.fg, st.bg = st.bg, st.fg
	}
	if s.Attrs&screen.Faint != 0 {
		st.fg.A = 0xa0
	}
	if s.Attrs&screen.Invisible != 0 {
		st.fg = st.bg
	}
	return st
}

func resolve(c screen.Color, def color.NRGBA) color.NRGBA {
	if i, ok := c.IsPalette(); ok {
		return palette[i]
	}
	if r, g, b, ok := c.IsRGB(); ok {
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}
	}
	return def
}

// palette is 256 colours: Dracula's 16 ANSI colours, then xterm's 6x6x6
// cube and grey ramp, which a theme does not change.
var palette = func() (p [256]color.NRGBA) {
	base := [16]uint32{
		0x21222c, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xff79c6, 0x8be9fd, 0xf8f8f2,
		0x6272a4, 0xff6e6e, 0x69ff94, 0xffffa5, 0xd6acff, 0xff92df, 0xa4ffff, 0xffffff,
	}
	for i, c := range base {
		p[i] = rgb(c)
	}
	level := func(i int) uint8 {
		if i == 0 {
			return 0
		}
		return uint8(55 + 40*i)
	}
	for i := range 216 {
		p[16+i] = color.NRGBA{R: level(i / 36), G: level(i / 6 % 6), B: level(i % 6), A: 0xff}
	}
	for i := range 24 {
		v := uint8(8 + 10*i)
		p[232+i] = color.NRGBA{R: v, G: v, B: v, A: 0xff}
	}
	return p
}()
