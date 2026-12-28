package atspi

import (
	"math"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/screen"
)

// The terminal's Text interface (accessibility.md §4). It follows VTE,
// the terminal that Orca's terminal script is made for: the text is the
// rows that the window draws, a line feed after each row that ends hard,
// and none after a row that the program's text soft-wrapped into the
// next [D: Dan, 2026-12-28]. A line is still one drawn row, as VTE's is:
// rowStart is the table of where each row starts. The caret is the
// cursor. Offsets count characters (Unicode code points): a wide
// character is one, and the cell that it covers on its right adds
// nothing.

// termText is what the model keeps of the terminal's text, besides the
// text itself: where each character is, for the extents, and the caret.
type termText struct {
	// rowStart is the offset of each row's first character.
	rowStart []int
	// soft is set for each row that carries on in the next with no line
	// feed between them.
	soft []bool
	// col and width are the cell column of each character and the cells
	// that it covers. A line feed is at the column after its row's text,
	// and covers no cell.
	col   []int
	width []int
	// caret is the cursor's offset in the text.
	caret int
	// top is the scrollback's number of the first row
	// (driver.TerminalScreen.Top).
	top uint64
	// geom is the terminal's place and cell size, for the extents.
	geom driver.Terminal
}

// buildTerminal is the text of the screen s, and where each of its
// characters is. A row that ends hard loses its trailing blanks, and a
// line feed follows it. A soft-wrapped row keeps every cell, as the
// program wrote up to its last column, but for a padded row's last cell:
// the padding that a wide character left when it did not fit
// [D: Dan, 2026-12-28, as VTE]. The cursor's row keeps the blanks before
// the cursor, so that the caret is in the text [D: Claude, as VTE].
// With the cursor out of the view, the caret is the text's end
// [D: Claude].
func buildTerminal(s *driver.TerminalScreen, geom driver.Terminal) (string, *termText) {
	geom.Screen = nil
	tt := &termText{top: s.Top, geom: geom}
	var text []rune
	tt.caret = -1
	wrap := func(y int) screen.Wrap {
		if y < len(s.Wraps) {
			return s.Wraps[y]
		}
		return 0
	}
	for y, cells := range s.Rows {
		if y > 0 && !tt.soft[y-1] {
			end := 0
			if n := len(tt.col); n > 0 && tt.rowStart[y-1] < n {
				end = tt.col[n-1] + tt.width[n-1]
			}
			text = append(text, '\n')
			tt.col, tt.width = append(tt.col, end), append(tt.width, 0)
		}
		start := len(text)
		tt.rowStart = append(tt.rowStart, start)
		w := wrap(y)
		soft := w&screen.WrapSoft != 0 && y+1 < len(s.Rows)
		tt.soft = append(tt.soft, soft)
		if n := len(cells); w&screen.WrapPadded != 0 && n > 0 && cells[n-1].Width == 1 && cells[n-1].Text == "" {
			cells = cells[:n-1]
		}
		// keep is how many characters the row keeps at least: on the
		// cursor's row, each one before the cursor's cell.
		keep := 0
		for x, c := range cells {
			if c.Width == 0 {
				continue // the right half of a wide character
			}
			w := int(c.Width)
			str := c.Text
			if str == "" {
				str = " "
			}
			for len(str) > 0 {
				r, size := utf8.DecodeRuneInString(str)
				str = str[size:]
				if r < 0x20 || (r >= 0x7f && r < 0xa0) {
					// The screen has no controls; a line feed here would
					// make a row of its own.
					r = utf8.RuneError
				}
				text = append(text, r)
				tt.col, tt.width = append(tt.col, x), append(tt.width, w)
			}
			if y == s.CursorY && x+w <= s.CursorX {
				keep = len(text) - start
			}
		}
		end := len(text)
		if !soft {
			for end > start+keep && text[end-1] == ' ' {
				end--
			}
		}
		text, tt.col, tt.width = text[:end], tt.col[:end], tt.width[:end]
		if y == s.CursorY {
			tt.caret = start + keep
		}
	}
	if tt.caret < 0 {
		tt.caret = len(text)
	}
	if len(tt.rowStart) == 0 {
		tt.rowStart, tt.soft = []int{0}, []bool{false}
	}
	return string(text), tt
}

// rowEnd is the offset just after the characters of row r, before its
// line feed, in a text of n characters.
func (tt *termText) rowEnd(r, n int) int {
	if r+1 >= len(tt.rowStart) {
		return n
	}
	if tt.soft[r] {
		return tt.rowStart[r+1]
	}
	return tt.rowStart[r+1] - 1
}

// lines is the terminal's text cut into its rows, end to end: each row
// with its line feed, if it has one. A row with no character and no line
// feed is no piece. This is VTE's line: one drawn row, whether or not the
// program's line goes on in the next.
func (tt *termText) lines(n int) []span {
	var out []span
	for r, start := range tt.rowStart {
		end := n
		if r+1 < len(tt.rowStart) {
			end = tt.rowStart[r+1]
		}
		if end > start {
			out = append(out, span{start, end})
		}
	}
	if len(out) == 0 {
		out = append(out, span{0, n})
	}
	return out
}

// row is the row that holds the character at off, which is 0 up to the
// text's length.
func (tt *termText) row(off int) int {
	lo, hi := 0, len(tt.rowStart)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if tt.rowStart[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// cells says whether the geometry gives each cell a place: a cell of no
// size, or one that is not a number, has none.
func (tt *termText) cells() bool {
	w := float64(tt.geom.Cell.W)
	return w > 0 && !math.IsInf(w, 0) && !math.IsNaN(w) && tt.geom.Cell.H > 0
}

// cellX is the window's x of the left edge of cell column col.
func (tt *termText) cellX(col int) int {
	return tt.geom.Rect.X + tt.geom.Side + int(float64(col)*float64(tt.geom.Cell.W))
}

// charRect is the place of the character at off, in the window's pixels.
// The text's end is a place of no width after the last character.
func (tt *termText) charRect(off, n int) driver.Rect {
	row := tt.row(off)
	col, w := 0, 0
	switch {
	case off < n:
		col, w = tt.col[off], tt.width[off]
	case n > 0:
		col = tt.col[n-1] + tt.width[n-1]
		if tt.rowStart[row] == n {
			col = 0 // an empty last row
		}
	}
	x0 := tt.cellX(col)
	return driver.Rect{
		X: x0, Y: tt.geom.Rect.Y + row*tt.geom.Cell.H,
		W: tt.cellX(col+w) - x0, H: tt.geom.Cell.H,
	}
}

// offsetAt is the offset of the character at the window's point (x, y):
// on the row at y, the character whose cells hold x, or else the row's
// end. It is -1 for a point outside the terminal.
func (tt *termText) offsetAt(x, y, n int) int {
	g := tt.geom
	if !contains(g.Rect, x, y) {
		return -1
	}
	row := min((y-g.Rect.Y)/g.Cell.H, len(tt.rowStart)-1)
	end := tt.rowEnd(row, n)
	col := int(math.Floor(float64(x-g.Rect.X-g.Side) / float64(g.Cell.W)))
	for off := tt.rowStart[row]; off < end; off++ {
		if col < tt.col[off]+tt.width[off] {
			return off
		}
	}
	if row+1 < len(tt.rowStart) && tt.soft[row] && end > tt.rowStart[row] {
		// Past a soft-wrapped row's text: its last character. The
		// offset after it is the next row's first [D: Claude].
		return end - 1
	}
	return end
}

// edit is one TextChanged event: the characters text deleted at off, or
// inserted there. An insert's off is in the text after the delete.
type edit struct {
	insert bool
	off    int
	text   []rune
}

// termEdits is the edits that take the terminal's text from old to now:
// at most one delete, then at most one insert, as VTE sends them. cut is
// the offset in old of the first row that did not scroll off the top
// between them, or 0 when none scrolled or every row did.
//
// Two ways are tried, and the one that moves fewer characters wins
// [D: Claude, as Ghostty chooses]: what went between the common start
// and the common end, then what came; or, when rows scrolled off, those
// rows deleted from the top and what came inserted, which is the new
// output only. Without the scroll a screen reader would hear the whole
// screen again for each line that scrolls.
func termEdits(old, now []rune, cut int) []edit {
	best := diffEdits(old, now)
	if cut <= 0 || cut > len(old) {
		return best
	}
	rest := diffEdits(old[cut:], now)
	if len(rest) > 1 || (len(rest) == 1 && !rest[0].insert) {
		// The rows that stayed changed too: that would need a second
		// delete.
		return best
	}
	scroll := append([]edit{{off: 0, text: old[:cut]}}, rest...)
	if cost(scroll) < cost(best) {
		return scroll
	}
	return best
}

// diffEdits is what went between old's and now's common start and common
// end, then what came.
func diffEdits(a, b []rune) []edit {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out []edit
	if gone := a[pre : len(a)-suf]; len(gone) > 0 {
		out = append(out, edit{off: pre, text: gone})
	}
	if came := b[pre : len(b)-suf]; len(came) > 0 {
		out = append(out, edit{insert: true, off: pre, text: came})
	}
	return out
}

func cost(es []edit) int {
	n := 0
	for _, e := range es {
		n += len(e.text)
	}
	return n
}
