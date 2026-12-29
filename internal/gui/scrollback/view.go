package scrollback

import (
	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
)

// End is the number of the screen's first row. The history's rows come
// before it, and the screen's row y is End()+y.
func (s *Scrollback) End() uint64 { return s.dropped + uint64(len(s.rows)) }

// Top is the number of the row at the top of the view.
func (s *Scrollback) Top() uint64 { return s.End() - uint64(s.offset) }

// Line is row n of the history and then of g's screen. It is false for a
// number that neither holds. A g of nil holds no screen rows.
func (s *Scrollback) Line(g *screen.Grid, n uint64) (Row, bool) {
	if n < s.dropped {
		return Row{}, false
	}
	i := n - s.dropped
	if i < uint64(len(s.rows)) {
		return s.rows[i], true
	}
	i -= uint64(len(s.rows))
	if g == nil {
		return Row{}, false
	}
	if _, rows := g.Size(); i < uint64(rows) {
		return Row{Cells: g.Row(int(i)), Wrap: g.Wrap(int(i))}, true
	}
	return Row{}, false
}

// Source is the history and a screen as one selection.Source, by the
// history's row numbers. Thus a selection can cover history rows and
// screen rows (terminal.md §2, §3). selection.FromScreen numbers the rows by the
// screen state's History instead. That window holds only the newest
// lines, and its numbers do not count the marker rows.
type Source struct {
	S *Scrollback
	G *screen.Grid
}

// Bounds is the first row number held and one past the last.
func (src Source) Bounds() (first, end uint64) {
	end = src.S.End()
	if src.G != nil {
		_, rows := src.G.Size()
		end += uint64(rows)
	}
	return src.S.First(), end
}

// Row is row n. A marker row has no cells, so a selection copies it as
// an empty line. A row ends as the emulator said (Row.Wrap): a
// soft-wrapped row runs on into the next, so a copy, a double click and
// a triple click take the line across the wrap, as in VTE
// [D: Dan, 2026-12-29]. It does not run on into a marker, which stands
// for lines not held, as the screen reader's text does not
// (cmd/moseygui terminalScreen).
func (src Source) Row(n uint64) selection.Row {
	r, _ := src.S.Line(src.G, n)
	w := r.Wrap
	if w != 0 {
		if next, ok := src.S.Line(src.G, n+1); !ok || next.Missed > 0 {
			w = 0
		}
	}
	return selection.NewRow(r.Cells, w)
}
