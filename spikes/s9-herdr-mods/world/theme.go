package world

import (
	"fmt"
	"strconv"
	"strings"
)

// deriveTheme makes herdr's named colours from a terminal palette. herdr
// derives its chrome colours in Rust (src/settings.rs); this is S9's own
// mix, close enough to judge the mods' layout, not herdr's exact look.
func deriveTheme(bg, fg, selection string, ansi []string) map[string]string {
	at := func(i int, def string) string {
		if i < len(ansi) {
			return ansi[i]
		}
		return def
	}
	chrome := mix(bg, "#000000", 0.18)
	t := map[string]string{
		"background":        bg,
		"canvas":            mix(bg, "#000000", 0.3),
		"chrome":            chrome,
		"surface":           bg,
		"popover":           mix(bg, fg, 0.06),
		"raised":            mix(bg, fg, 0.07),
		"hover":             mix(chrome, fg, 0.09),
		"selected":          mix(chrome, fg, 0.13),
		"border":            mix(chrome, fg, 0.12),
		"input":             mix(chrome, fg, 0.25),
		"foreground":        mix(fg, "#ffffff", 0.25),
		"muted":             mix(fg, chrome, 0.15),
		"dim":               mix(fg, chrome, 0.45),
		"accent":            at(4, fg),
		"accent_foreground": bg,
		"solid":             at(4, fg),
		"solid_foreground":  bg,
		"selection":         selection,
		"working":           at(4, fg),
		"blocked":           at(1, fg),
		"done":              at(2, fg),
		"idle":              mix(fg, chrome, 0.45),
		"unknown":           mix(fg, chrome, 0.45),
	}
	for i, c := range ansi {
		t[fmt.Sprintf("ansi%d", i)] = c
	}
	return t
}

func rgb(s string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#")[:6], 16, 32)
	return float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)
}

// mix is a + (b - a) * f, per channel.
func mix(a, b string, f float64) string {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	c := func(x, y float64) int { return int(x + (y-x)*f + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x", c(ar, br), c(ag, bg), c(ab, bb))
}
