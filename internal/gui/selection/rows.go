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
// it scrolls into the history (docs/spec/screen.md §2.5).
//
// No row wraps: package screen does not say which rows the emulator
// broke at the right edge.
func FromScreen(g *screen.Grid) Rows {
	h := g.History
	_, rows := g.Size()
	r := Rows{First: h.First(), Lines: make([]Row, 0, len(h.Lines)+rows)}
	for _, l := range h.Lines {
		r.Lines = append(r.Lines, Row{Cells: l})
	}
	for y := range rows {
		r.Lines = append(r.Lines, Row{Cells: g.Row(y)})
	}
	return r
}
