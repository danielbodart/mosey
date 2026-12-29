package scrollback

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// Query is what Ctrl+Shift+F looks for (terminal.md §2): plain text, not a
// pattern.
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

// Count counts the matches of q in the history and then in g's rows, as
// Find finds them one by one. total is all of them, and newer is the
// number that start at or after at. So the match at at is number newer
// of total, counted from the newest: the search bar's "3 of 17"
// (terminal.md §2).
//
// It reads each row once, in place, as Find does, and allocates nothing
// but the folded query, so the window can count again after each step
// and each new screen (BenchmarkCount).
func (s *Scrollback) Count(g *screen.Grid, q Query, at Pos) (newer, total int) {
	if q.Text == "" {
		return 0, 0
	}
	needle := q.Text
	if q.IgnoreCase {
		needle = fold(needle)
	}
	n := s.dropped
	count := func(cells []screen.Cell) {
		for col := -1; ; {
			m, ok := findInRow(cells, needle, q.IgnoreCase, col, false)
			if !ok {
				return
			}
			total++
			if n > at.Row || n == at.Row && m.Start >= at.Col {
				newer++
			}
			col = m.Start
		}
	}
	for i := range s.rows {
		count(s.rows[i].Cells)
		n++
	}
	if g != nil {
		_, rows := g.Size()
		for y := range rows {
			count(g.Row(y))
			n++
		}
	}
	return newer, total
}

// findInRow gives the first match in cells that starts after column col,
// or, backward, the last that starts before it. needle is already folded
// if ignoreCase is set.
//
// It reads the cells in place and allocates nothing. The remote program
// controls the history, and a search runs on the window's goroutine
// (terminal.md §2), so a search of a full history must not copy or fold each row
// first. Most cells fail on their first rune, so the work is about one
// rune per cell, and at most the needle's length per cell.
func findInRow(cells []screen.Cell, needle string, ignoreCase bool, col int, backward bool) (Match, bool) {
	if backward {
		// col can be any int: compare before subtracting.
		x := len(cells) - 1
		if col <= x {
			x = col - 1
		}
		for ; x >= 0; x-- {
			if end, ok := matchAt(cells, x, needle, ignoreCase); ok {
				return Match{Start: x, End: end}, true
			}
		}
		return Match{}, false
	}
	if col >= len(cells) {
		return Match{}, false
	}
	for x := max(col+1, 0); x < len(cells); x++ {
		if end, ok := matchAt(cells, x, needle, ignoreCase); ok {
			return Match{Start: x, End: end}, true
		}
	}
	return Match{}, false
}

// matchAt says whether the text of the cells from column x on starts with
// needle and needle ends where a cell ends. It gives the column after
// that cell. A blank cell reads as a space, and a cell that a wide
// character covers reads as nothing and starts no match. With ignoreCase,
// it folds each cell's text rune by rune, as fold does, and needle is
// already folded.
func matchAt(cells []screen.Cell, x int, needle string, ignoreCase bool) (int, bool) {
	if cells[x].Width == 0 {
		return 0, false
	}
	for ; x < len(cells); x++ {
		c := cells[x]
		if c.Width == 0 {
			continue
		}
		s := c.Text
		if s == "" {
			s = " "
		}
		var ok bool
		if needle, ok = consume(needle, s, ignoreCase); !ok {
			return 0, false
		}
		if needle == "" {
			return x + int(c.Width), true
		}
	}
	return 0, false
}

// consume takes the text s of one cell from the front of needle and gives
// the rest. It fails if needle does not start with s, or ends inside it.
func consume(needle, s string, ignoreCase bool) (string, bool) {
	if !ignoreCase {
		if !strings.HasPrefix(needle, s) {
			return "", false
		}
		return needle[len(s):], true
	}
	var buf [utf8.UTFMax]byte
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		b := buf[:0]
		if r == utf8.RuneError && n <= 1 {
			b = append(b, s[0])
		} else {
			b = utf8.AppendRune(b, foldRune(r))
		}
		if len(needle) < len(b) || needle[:len(b)] != string(b) {
			return "", false
		}
		needle, s = needle[len(b):], s[n:]
	}
	return needle, true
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
