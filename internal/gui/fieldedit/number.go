package fieldedit

import (
	"math"
	"strconv"
)

// A TextField's variant number (ui.md §7) takes only the characters of a
// number, and writes its text, a string as A2UI's DynamicString value
// is, only while the text is a number (IsNumber) or empty [§4.1 of
// docs/plans/base-catalog-and-themes.md: "an invalid value gets an error
// edge and no write"]. A2UI's web renderer draws the field as HTML's
// <input type=number>, so the grammar is HTML's [HTML §2.3.4.3, "valid
// floating-point number"].

// NumberText says whether each character of s is one that a number field
// takes: a digit, '-', '+', '.', 'e' or 'E', the characters of HTML's
// grammar. A field refuses all of a text or a paste that holds another
// [D: Claude, 2026-12-29: as secret.Entry refuses all of a text with a
// control character].
func NumberText[T string | []byte](s T) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9', c == '-', c == '+', c == '.', c == 'e', c == 'E':
		default:
			return false
		}
	}
	return true
}

// IsNumber says whether b is a valid floating-point number of HTML
// [HTML §2.3.4.3]: an optional '-', then digits, or digits, a '.' and
// digits, or a '.' and digits, then an optional exponent: 'e' or 'E', an
// optional '-' or '+', and digits. Its value must be finite: HTML's rules
// for parsing a floating-point number refuse one that overflows, as the
// data model cannot hold an infinity (ui.md §4.2). The empty text is no
// number; a field writes it all the same (Copy.EditNumber).
func IsNumber(b []byte) bool {
	i := 0
	if i < len(b) && b[i] == '-' {
		i++
	}
	whole := digits(b, i)
	i += whole
	frac := 0
	if i < len(b) && b[i] == '.' {
		frac = digits(b, i+1)
		if frac == 0 {
			return false
		}
		i += 1 + frac
	}
	if whole == 0 && frac == 0 {
		return false
	}
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < len(b) && (b[i] == '-' || b[i] == '+') {
			i++
		}
		exp := digits(b, i)
		if exp == 0 {
			return false
		}
		i += exp
	}
	if i != len(b) {
		return false
	}
	// The grammar holds, so ParseFloat reads it; only its range is
	// left to check. Its error for a number out of range is
	// strconv.ErrRange, with an infinity.
	f, err := strconv.ParseFloat(string(b), 64)
	return err == nil && !math.IsInf(f, 0)
}

// digits is the number of ASCII digits in b from i.
func digits(b []byte, i int) int {
	n := 0
	for i+n < len(b) && b[i+n] >= '0' && b[i+n] <= '9' {
		n++
	}
	return n
}
