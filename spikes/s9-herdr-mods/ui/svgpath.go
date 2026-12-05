package ui

import (
	"regexp"
	"strings"
)

// oksvg cannot read an arc whose two flags are packed against the next
// number ("a.998.998 0 00-.998 0"), which SVG allows (SVG 2 §9.3.9: a flag
// is one character) and which minified icon sets use throughout. These
// spell every arc's numbers out, separated by spaces.

var pathAttr = regexp.MustCompile(`\sd="([^"]*)"`)

func spellArcs(svg []byte) []byte {
	return pathAttr.ReplaceAllFunc(svg, func(m []byte) []byte {
		d := pathAttr.FindSubmatch(m)[1]
		return []byte(` d="` + spellPath(string(d)) + `"`)
	})
}

func isNumStart(c byte) bool { return c >= '0' && c <= '9' || c == '.' || c == '-' || c == '+' }

// number reads one number at s[i:], as SVG's grammar does: a second '.'
// or a sign ends it.
func number(s string, i int) (string, int) {
	j := i
	if j < len(s) && (s[j] == '-' || s[j] == '+') {
		j++
	}
	dot, exp := false, false
	for j < len(s) {
		c := s[j]
		switch {
		case c >= '0' && c <= '9':
		case c == '.' && !dot && !exp:
			dot = true
		case (c == 'e' || c == 'E') && !exp:
			exp = true
			if j+1 < len(s) && (s[j+1] == '-' || s[j+1] == '+') {
				j++
			}
		default:
			return s[i:j], j
		}
		j++
	}
	return s[i:j], j
}

func spellPath(d string) string {
	var b strings.Builder
	cmd := byte(0)
	argN := 0
	for i := 0; i < len(d); {
		c := d[i]
		switch {
		case c == ' ' || c == ',' || c == '\n' || c == '\t' || c == '\r':
			i++
		case (c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') && c != 'e' && c != 'E':
			cmd, argN = c, 0
			b.WriteByte(' ')
			b.WriteByte(c)
			i++
		default:
			arc := cmd == 'a' || cmd == 'A'
			if arc && (argN%7 == 3 || argN%7 == 4) && (c == '0' || c == '1') {
				// A flag: exactly one character.
				b.WriteByte(' ')
				b.WriteByte(c)
				i++
				argN++
				continue
			}
			if !isNumStart(c) {
				b.WriteByte(c)
				i++
				continue
			}
			n, j := number(d, i)
			b.WriteByte(' ')
			b.WriteString(n)
			i = j
			argN++
		}
	}
	return strings.TrimSpace(b.String())
}
