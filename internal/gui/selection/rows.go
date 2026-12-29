package selection

import "github.com/danielbodart/mosey/internal/screen"

// Row is one row of cells.
type Row struct {
	Cells []screen.Cell
	// Wraps is set when the text of this row continues on the next row:
	// the program wrote past the right edge, and the terminal broke the
	// line there. Text joins such a row to the next with no newline.
	Wraps bool
}

// NewRow is the row of cells that ends as w says (screen.Wrap, the
// emulator's fact, docs/spec/screen.md §2.1): a soft-wrapped row runs on
// into the next. A padded row loses its last cell, the padding that a
// wide character left when it did not fit, so a copy has no blank there
// and a word runs on across it, as in VTE and as the screen reader reads
// it (accessibility.md §4.1) [D: Dan, 2026-12-29].
func NewRow(cells []screen.Cell, w screen.Wrap) Row {
	r := Row{Cells: cells, Wraps: w&screen.WrapSoft != 0}
	if n := len(cells); r.Wraps && w&screen.WrapPadded != 0 && n > 0 && cells[n-1].Width == 1 && cells[n-1].Text == "" {
		r.Cells = cells[:n-1]
	}
	return r
}

// Source is the rows a selection reads, by absolute number.
type Source interface {
	// Bounds is the number of the first row held and one past the last.
	Bounds() (first, end uint64)
	// Row is row n, for first <= n < end.
	Row(n uint64) Row
}

// Rows is a Source held as a slice: Lines[i] is row First+i.
type Rows struct {
	First uint64
	Lines []Row
}

// Bounds is the numbers Rows holds.
func (r Rows) Bounds() (first, end uint64) {
	return r.First, r.First + uint64(len(r.Lines))
}

// Row is row n, or an empty row if Rows does not hold it.
func (r Rows) Row(n uint64) Row {
	if n < r.First || n-r.First >= uint64(len(r.Lines)) {
		return Row{}
	}
	return r.Lines[n-r.First]
}

// FromScreen is the history lines of g, then the rows of g's screen. The
// screen row y is number g.History.Next+y, so a row keeps its number when
// it scrolls into the history (docs/spec/screen.md §2.5). Each row ends
// as the grid says (Grid.Wraps, History.Wraps): the newest history line
// runs on into the screen's first row.
func FromScreen(g *screen.Grid) Rows {
	h := g.History
	_, rows := g.Size()
	r := Rows{First: h.First(), Lines: make([]Row, 0, len(h.Lines)+rows)}
	for i, l := range h.Lines {
		r.Lines = append(r.Lines, NewRow(l, h.Wrap(i)))
	}
	for y := range rows {
		r.Lines = append(r.Lines, NewRow(g.Row(y), g.Wrap(y)))
	}
	return r
}
