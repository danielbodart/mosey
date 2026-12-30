package oklch

import "image/color"

// HexLen is the length of a "#rrggbb" colour.
const HexLen = 7

// ParseHex reads s as "#rrggbb": "#" and exactly six hex digits, in
// either case (CSS Color 4 §5.2). It takes no short form, no alpha and
// no name, so it reads a value only in the one form that the ColorPicker
// writes (docs/plans/base-catalog-and-themes.md §3.1). It checks the
// length before it reads a byte, and its colour is opaque.
func ParseHex(s string) (color.NRGBA, bool) {
	if len(s) != HexLen || s[0] != '#' {
		return color.NRGBA{}, false
	}
	var v [3]uint8
	for i := range v {
		hi, ok1 := hexDigit(s[1+2*i])
		lo, ok2 := hexDigit(s[2+2*i])
		if !ok1 || !ok2 {
			return color.NRGBA{}, false
		}
		v[i] = hi<<4 | lo
	}
	return color.NRGBA{R: v[0], G: v[1], B: v[2], A: 0xff}, true
}

// FormatHex writes c as "#rrggbb" in lower case. It ignores alpha.
func FormatHex(c color.NRGBA) string {
	const digits = "0123456789abcdef"
	return string([]byte{'#',
		digits[c.R>>4], digits[c.R&0xf],
		digits[c.G>>4], digits[c.G&0xf],
		digits[c.B>>4], digits[c.B&0xf]})
}

// NormalHex is s in lower case when ParseHex takes it, so that the same
// colour is always the same text.
func NormalHex(s string) (string, bool) {
	c, ok := ParseHex(s)
	if !ok {
		return "", false
	}
	return FormatHex(c), true
}

func hexDigit(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}
