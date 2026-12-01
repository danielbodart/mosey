package scrollback

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// Query is what Ctrl+Shift+F looks for (§3.2): plain text, not a pattern.
type Query struct {
	Text string
	// IgnoreCase matches with Unicode simple case folding, as
	// strings.EqualFold does.
	IgnoreCase bool
}

// Pos is a place in the history and screen: a row number (see First) and
// a column.
type Pos struct {
	Row uint64
	Col int
}

// Match is text that a search found: on row Row, the cells from column
// Start up to, not including, column End.
type Match struct {
	Row        uint64
	Start, End int
}

// Find looks for q in the history and then in g's rows, which follow it.
// Forward, it gives the first match that starts after from. Backward, it
// gives the last match that starts before from. It does not wrap round:
// at an end it gives false. A g of nil searches the history only.
//
// To search from the top, start forward from Pos{Row: First(), Col: -1}.
// To search from the bottom, start backward from Pos{Row: ^uint64(0)}.
//
// A match covers whole cells: it never starts or ends inside a cell's
// text, so a query never matches part of a grapheme cluster. A blank cell
// reads as a space. The cell a wide character covers reads as nothing.
func (s *Scrollback) Find(g *screen.Grid, q Query, from Pos, backward bool) (Match, bool) {
	if q.Text == "" {
		return Match{}, false
	}
	needle := q.Text
	if q.IgnoreCase {
		needle = fold(needle)
	}
	first := s.dropped
	end := first + uint64(len(s.rows))
	if g != nil {
		_, rows := g.Size()
		end += uint64(rows)
	}
	row := func(n uint64) []screen.Cell {
		if i := n - first; i < uint64(len(s.rows)) {
			return s.rows[i].Cells
		}
		return g.Row(int(n - first - uint64(len(s.rows))))
	}
	if end == first {
		return Match{}, false
	}
	if !backward {
		n := max(from.Row, first)
		col := from.Col
		if from.Row < first {
			col = -1
		}
		for ; n < end; n++ {
			if m, ok := findInRow(row(n), needle, q.IgnoreCase, col, false); ok {
				return Match{Row: n, Start: m.Start, End: m.End}, true
			}
			col = -1
		}
		return Match{}, false
	}
	if from.Row < first {
		return Match{}, false
	}
	n := min(from.Row, end-1)
	col := from.Col
	if from.Row >= end {
		col = int(^uint(0) >> 1)
	}
	for {
		if m, ok := findInRow(row(n), needle, q.IgnoreCase, col, true); ok {
			return Match{Row: n, Start: m.Start, End: m.End}, true
		}
		if n == first {
			return Match{}, false
		}
		n--
		col = int(^uint(0) >> 1)
	}
}

// findInRow gives the first match in cells that starts after column col,
// or, backward, the last that starts before it. needle is already folded
// if ignoreCase is set.
func findInRow(cells []screen.Cell, needle string, ignoreCase bool, col int, backward bool) (Match, bool) {
	t := rowText(cells, ignoreCase)
	found, ok := Match{}, false
	for i, start := range t.starts {
		c := t.cols[i]
		if backward && c >= col {
			break
		}
		if !backward && c <= col {
			continue
		}
		if !strings.HasPrefix(t.text[start:], needle) {
			continue
		}
		j, whole := t.cellAt(start + len(needle))
		if !whole {
			continue
		}
		m := Match{Start: c, End: t.endCol(j)}
		if !backward {
			return m, true
		}
		found, ok = m, true
	}
	return found, ok
}

// text is a row as one string, with where each cell starts in it.
type text struct {
	text string
	// starts[i] is the byte where cell i of the text starts, and cols[i]
	// its column. Cells a wide character covers are not in it.
	starts []int
	cols   []int
	widths []int
}

func rowText(cells []screen.Cell, ignoreCase bool) text {
	var b strings.Builder
	t := text{}
	for x, c := range cells {
		if c.Width == 0 {
			continue
		}
		t.starts = append(t.starts, b.Len())
		t.cols = append(t.cols, x)
		t.widths = append(t.widths, int(c.Width))
		s := c.Text
		if s == "" {
			s = " "
		}
		if ignoreCase {
			s = fold(s)
		}
		b.WriteString(s)
	}
	t.text = b.String()
	return t
}

// cellAt is the index of the cell that starts at byte off, or len(starts)
// at the end of the text; whole is false if off is inside a cell.
func (t text) cellAt(off int) (int, bool) {
	if off == len(t.text) {
		return len(t.starts), true
	}
	lo, hi := 0, len(t.starts)
	for lo < hi {
		m := (lo + hi) / 2
		if t.starts[m] < off {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo, lo < len(t.starts) && t.starts[lo] == off
}

// endCol is the column just after the cell before index j.
func (t text) endCol(j int) int {
	return t.cols[j-1] + t.widths[j-1]
}

// fold maps each rune to the smallest rune of its simple case folding
// orbit, so two strings fold the same exactly when strings.EqualFold says
// they are equal rune by rune. Bytes that are not UTF-8 stay as they are.
func fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n <= 1 {
			b.WriteString(s[:n])
		} else {
			b.WriteRune(foldRune(r))
		}
		s = s[n:]
	}
	return b.String()
}

func foldRune(r rune) rune {
	least := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		least = min(least, f)
	}
	return least
}
