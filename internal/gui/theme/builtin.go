package theme

import (
	"image/color"
	"strconv"
	"time"
)

// builtin is the built-in theme (ui.md §7.2): a set of tokens of the same
// structure as a theme file, which the file overrides token by token. It
// holds the Dracula colours (MIT licence), from Dracula's terminal
// specification, Dan's standard (G6), for the terminal, and the look of
// direction B, "Shell", for the surfaces (ui.md §7.2, §7.3).
//
// It is in two parts. The palettes (palette.go) are raw values with the
// names of their sources: Dracula's colours and Shell's own. The look
// (shell.go) is the tokens that moseygui draws with, which point into the
// palettes and into one scale, spacing.1 to spacing.4, as herdr's and
// GPUI's Tailwind-like scale does (S9 FINDINGS §3.1). So a file can
// change one Dracula colour, or one step of the scale, and each token
// that names it follows. A later look, such as a native one (B14), is
// another look over the same palettes, or over palettes of its own.
func builtin() Tokens {
	b := tokens{Tokens{}}
	palettes(b)
	shell(b)
	return b.t
}

// tokens adds the built-in tokens, one call for each.
type tokens struct{ t Tokens }

// c is a colour from 0xrrggbb, opaque.
func (b tokens) c(path string, v uint32) { b.t[path] = Token{Type: Color, Value: rgb(v)} }

// rgba is a colour with an alpha.
func (b tokens) rgba(path string, v color.NRGBA) { b.t[path] = Token{Type: Color, Value: v} }

// ref is a token of type typ that names the token to.
func (b tokens) ref(path string, typ Type, to string) { b.t[path] = Token{Type: typ, Ref: to} }

// px is a dimension in px.
func (b tokens) px(path string, v float64) { b.t[path] = Token{Type: Dimension, Value: v} }

// num is a number.
func (b tokens) num(path string, v float64) { b.t[path] = Token{Type: Number, Value: v} }

// shape is a shape.
func (b tokens) shape(path string, v string) { b.t[path] = Token{Type: Shape, Value: v} }

// ms is a duration.
func (b tokens) ms(path string, v time.Duration) { b.t[path] = Token{Type: Duration, Value: v} }

// fam is a font family.
func (b tokens) fam(path string, v string) { b.t[path] = Token{Type: FontFamily, Value: v} }

// wt is a font weight.
func (b tokens) wt(path string, v int) { b.t[path] = Token{Type: FontWeight, Value: v} }

func ansiPath(i int) string { return "terminal.ansi." + strconv.Itoa(i) }

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}
