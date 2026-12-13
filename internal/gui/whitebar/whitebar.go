package whitebar

import (
	"strings"

	"github.com/danielbodart/mosey/internal/screen"
)

// MaxText bounds the bar's text in bytes [choice: wider than any window's
// row; the log has each error whole].
const MaxText = 512

// Text is the bar's text: the first line of each part that is not empty,
// in order, joined by " | ". Each byte outside printable ASCII becomes
// '?', and the text is cut at MaxText. "" is no bar.
func Text(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		p, _, _ = strings.Cut(p, "\n")
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" | ")
		}
		for _, r := range p {
			if b.Len() >= MaxText {
				break
			}
			if r < 0x20 || r >= 0x7f {
				r = '?'
			}
			b.WriteRune(r)
		}
	}
	s := b.String()
	return s[:min(len(s), MaxText)]
}

// Cells is the bar's row: text over cols cells in reverse video, cut or
// padded to cols. text is Text's, so each byte is one cell.
func Cells(text string, cols int) []screen.Cell {
	row := make([]screen.Cell, max(cols, 0))
	st := screen.Style{Attrs: screen.Reverse}
	for x := range row {
		row[x] = screen.Cell{Width: 1, Style: st}
		if x < len(text) {
			row[x].Text = text[x : x+1]
		}
	}
	return row
}
