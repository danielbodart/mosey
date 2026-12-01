package theme

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/screen"
)

// The Dracula theme (MIT licence), from its terminal specification: Dan's
// standard (G6).
var (
	Foreground = rgb(0xf8f8f2)
	Background = rgb(0x282a36)
	// Cursor is drawn over its cell, so it is translucent.
	Cursor = color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0xa0}
	// Selection is the background of selected cells (§3.3): Dracula's
	// "Current Line / Selection" colour. The text keeps its colour.
	Selection = rgb(0x44475a)
	// Match is the background of a search match (§3.2): Dracula's
	// orange, so that it shows apart from a selection. Its text takes
	// the theme's background colour.
	Match = rgb(0xffb86c)
)

// ansi is Dracula's 16 ANSI colours: black, red, green, yellow, blue,
// magenta, cyan, white, then the bright eight.
var ansi = [16]uint32{
	0x21222c, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xff79c6, 0x8be9fd, 0xf8f8f2,
	0x6272a4, 0xff6e6e, 0x69ff94, 0xffffa5, 0xd6acff, 0xff92df, 0xa4ffff, 0xffffff,
}

// Palette is the 256 colours of the indexed palette: the theme's 16 ANSI
// colours, then xterm's 6x6x6 cube and its grey ramp, which a theme does
// not change.
var Palette = func() (p [256]color.NRGBA) {
	for i, c := range ansi {
		p[i] = rgb(c)
	}
	// xterm's cube levels: 0, then 95 to 255 in steps of 40.
	level := func(i int) uint8 {
		if i == 0 {
			return 0
		}
		return uint8(55 + 40*i)
	}
	for i := range 216 {
		p[16+i] = color.NRGBA{R: level(i / 36), G: level(i / 6 % 6), B: level(i % 6), A: 0xff}
	}
	// xterm's grey ramp: 8 to 238 in steps of 10.
	for i := range 24 {
		v := uint8(8 + 10*i)
		p[232+i] = color.NRGBA{R: v, G: v, B: v, A: 0xff}
	}
	return p
}()

// Resolve is the colour a pixel gets for c, with def for DefaultColor.
func Resolve(c screen.Color, def color.NRGBA) color.NRGBA {
	if i, ok := c.IsPalette(); ok {
		return Palette[i]
	}
	if r, g, b, ok := c.IsRGB(); ok {
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}
	}
	return def
}

// Reported is the theme as screen colours: the foreground, the background
// and the 16 ANSI colours, as the client reports them to the server (G7),
// so that a program's OSC 10, 11 and 4 queries get what the window draws.
func Reported() screen.Colors {
	c := screen.Colors{Foreground: toScreen(Foreground), Background: toScreen(Background)}
	for i := range c.Palette {
		c.Palette[i] = toScreen(Palette[i])
	}
	return c
}

func toScreen(c color.NRGBA) screen.Color { return screen.RGB(c.R, c.G, c.B) }

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}
