package sim

import (
	"strconv"

	"github.com/danielbodart/mosey/internal/screen"
)

// Term is the echo server's terminal: a toy in place of the shell, the pty
// and the emulator, which writes into the real screen.Grid that SSP
// carries. A printable byte goes at the cursor, CR starts a new line, DEL
// erases the byte before the cursor, and a line that scrolls off the top
// enters the grid's History, as the emulator's scrollback does
// (screen.md §2.5).
//
// It keeps its own rows of bytes and writes only the rows that changed
// into the grid, at Sync, so a flood of many lines costs one pass.
type Term struct {
	g          *screen.Grid
	cols, rows int
	text       [][]byte
	dirty      []bool
	x, y       int
	// scrolled are the lines that left the top since the last Sync.
	scrolled [][]screen.Cell
	seq      int
}

// NewTerm is a blank cols × rows terminal. Its grid carries the host fact,
// as the server's first screen does (screen.md §5.8).
func NewTerm(cols, rows int) *Term {
	t := &Term{g: screen.NewGrid(cols, rows), cols: cols, rows: rows}
	t.g.Host = "server"
	t.g.Cursor.Visible = true
	t.text = make([][]byte, rows)
	t.dirty = make([]bool, rows)
	for y := range t.text {
		t.text[y] = make([]byte, cols)
	}
	return t
}

// Grid is the terminal's grid, which Sync brings up to date.
func (t *Term) Grid() *screen.Grid { return t.g }

// Write writes keys as the shell echoes them.
func (t *Term) Write(keys []byte) {
	for _, b := range keys {
		switch {
		case b == keyEnter:
			t.newline()
		case b == keyBackspace:
			if t.x > 0 {
				t.x--
				t.text[t.y][t.x] = 0
				t.dirty[t.y] = true
			}
		case b >= 0x20 && b < 0x7f:
			if t.x == t.cols {
				t.newline()
			}
			t.text[t.y][t.x] = b
			t.dirty[t.y] = true
			t.x++
		}
	}
}

// Seq writes n lines of a running count, as `seq` prints.
func (t *Term) Seq(n int) {
	var b []byte
	for range n {
		t.seq++
		b = strconv.AppendInt(b[:0], int64(t.seq), 10)
		t.Write(b)
		t.newline()
	}
}

// SeqLineBytes is the bytes of the next n lines Seq writes, line feeds
// included, so a reader can take a byte budget.
func (t *Term) SeqLineBytes(n int) int {
	total := 0
	for i := 1; i <= n; i++ {
		total += len(strconv.Itoa(t.seq+i)) + 1
	}
	return total
}

func (t *Term) newline() {
	t.x = 0
	if t.y < t.rows-1 {
		t.y++
		return
	}
	top := t.text[0]
	t.scrolled = append(t.scrolled, t.cells(top))
	copy(t.text, t.text[1:])
	clear(top)
	t.text[t.rows-1] = top
	for y := range t.dirty {
		t.dirty[y] = true
	}
}

func (t *Term) cells(row []byte) []screen.Cell {
	c := make([]screen.Cell, t.cols)
	for x, b := range row {
		c[x] = cell(b)
	}
	return c
}

func cell(b byte) screen.Cell {
	if b == 0 || b == ' ' {
		return screen.Cell{Width: 1}
	}
	return screen.Cell{Text: string(rune(b)), Width: 1}
}

// Sync writes the rows that changed, the cursor and the scrolled lines
// into the grid.
func (t *Term) Sync() {
	for y, d := range t.dirty {
		if !d {
			continue
		}
		for x, b := range t.text[y] {
			t.g.SetCell(x, y, cell(b))
		}
		t.dirty[y] = false
	}
	if len(t.scrolled) > 0 {
		h := t.g.History
		t.g.History = h.Add(h.Next+uint64(len(t.scrolled)), t.scrolled)
		t.scrolled = nil
	}
	t.g.Cursor.X, t.g.Cursor.Y = min(t.x, t.cols-1), t.y
}
