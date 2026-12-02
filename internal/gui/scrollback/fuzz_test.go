package scrollback

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

// source turns fuzz bytes into choices; 0 once they run out.
type source struct{ b []byte }

func (s *source) n(n int) int {
	if len(s.b) == 0 || n <= 1 {
		return 0
	}
	v := int(s.b[0])
	s.b = s.b[1:]
	return v % n
}

// alphabet is small, so that searches find things. It has letters that
// fold, a space, a cluster with a combining mark, a wide character, and a
// character whose fold changes its length in bytes (K, the Kelvin sign,
// folds to k).
var alphabet = []screen.Cell{
	{Text: "a", Width: 1}, {Text: "A", Width: 1}, {Text: "b", Width: 1},
	{Width: 1}, {Text: "é", Width: 1}, {Text: "語", Width: 2},
	{Text: "K", Width: 1}, {Text: "k", Width: 1}, {Text: "�", Width: 1},
}

// cells is up to max cells from the alphabet, a wide character followed
// by the cell it covers.
func (s *source) cells(max int) []screen.Cell {
	var out []screen.Cell
	for range s.n(max + 1) {
		c := alphabet[s.n(len(alphabet))]
		switch {
		case len(out)+int(c.Width) > max:
		case c.Width == 2:
			out = append(out, c, screen.Cell{})
		default:
			out = append(out, c)
		}
	}
	return out
}

// query is a few cells' text from the alphabet, or a byte that is not
// UTF-8.
func (s *source) query() Query {
	var b strings.Builder
	for range 1 + s.n(3) {
		if s.n(16) == 0 {
			b.WriteByte(0xff)
			continue
		}
		c := alphabet[s.n(len(alphabet))]
		if c.Text == "" {
			b.WriteByte(' ')
		}
		b.WriteString(c.Text)
	}
	return Query{Text: b.String(), IgnoreCase: s.n(2) == 1}
}

// numberedLine is line n of the server's history: "n:" then some cells.
func numberedLine(src *source, n uint64) []screen.Cell {
	var cells []screen.Cell
	for _, r := range strconv.FormatUint(n, 10) + ":" {
		cells = append(cells, screen.Cell{Text: string(r), Width: 1})
	}
	return append(cells, src.cells(6)...)
}

// lineNumber reads the number numberedLine wrote.
func lineNumber(t *testing.T, cells []screen.Cell) uint64 {
	text := cellText(cells)
	n, err := strconv.ParseUint(text[:strings.IndexByte(text, ':')], 10, 64)
	if err != nil {
		t.Fatalf("row %q has no number", text)
	}
	return n
}

// FuzzScrollback runs random frames, scrolls and searches, and checks
// after each step that the bounds hold, that each history line is added
// once and in order, that the view is in range, and that a search points
// at text that matches.
func FuzzScrollback(f *testing.F) {
	f.Add([]byte{0, 5, 0, 3, 2, 1, 6, 0, 1, 1, 7, 0})
	f.Add([]byte{0, 200, 0, 0, 0, 255, 1, 4, 1, 3, 3, 1, 5, 9, 0, 0, 0})
	f.Add([]byte{3, 4, 0, 40, 0, 2, 1, 2, 9, 6, 3, 0, 2, 3, 1, 1, 5})
	f.Fuzz(func(t *testing.T, b []byte) {
		src := &source{b: b}
		s := Scrollback{maxLines: 1 + src.n(40), maxCells: 1 + src.n(400)}
		g := screen.NewGrid(1+src.n(8), 1+src.n(4))
		cols, rows := g.Size()
		var srv screen.History
		next, started := uint64(0), false
		for step := 0; len(src.b) > 0 && step < 200; step++ {
			// frame gives the scrollback a frame's history and checks
			// what it added. A Next that goes back resets the next line to
			// add, as an Add after it does too, so next is always h.Next.
			frame := func(h screen.History) {
				last := s.First() + uint64(s.Len())
				top, bottom := s.Top(), s.Offset() == 0 && s.Frac() == 0
				added := s.Add(h)
				checkAdded(t, &s, h, last, added, next, started)
				checkStayed(t, &s, top, bottom)
				next, started = h.Next, true
			}
			switch src.n(9) {
			case 0, 1: // The server scrolls lines, and a frame may bring them.
				k := uint64(src.n(64))
				var lines [][]screen.Cell
				for n := srv.Next; n < srv.Next+k; n++ {
					lines = append(lines, numberedLine(src, n))
				}
				srv = srv.Add(srv.Next+k, lines)
				if src.n(3) == 0 {
					continue
				}
				// A frame holds the newest lines of the window: fewer
				// than all of them models a window that dropped some.
				frame(screen.History{Next: srv.Next, Lines: srv.Lines[src.n(len(srv.Lines)+1):]})
			case 2: // A frame that numbers backwards, from a dishonest server.
				back := uint64(src.n(int(min(srv.Next, 64)) + 1))
				srv = screen.History{Next: srv.Next - back}
				frame(srv)
			case 3:
				s.Scroll(src.n(41) - 20)
			case 4:
				s.Page(src.n(2) == 0, src.n(30))
			case 5:
				// A row height of 0 changes nothing; a large distance
				// stops at an end.
				rowH := float64(src.n(30))
				d := float64(src.n(201)-100) * math.Pow(10, float64(src.n(8)))
				switch src.n(3) {
				case 0:
					s.ScrollPixels(d, rowH)
				default:
					// A glide, ticked until it ends or for a while.
					now := time.Unix(0, 0)
					s.Glide(d, now, rowH)
					for range src.n(20) {
						now = now.Add(time.Duration(src.n(2000)) * time.Millisecond)
						s.Tick(now, rowH)
					}
				}
			case 6:
				n := s.First() + uint64(src.n(s.Len()+rows+4))
				if src.n(4) == 0 {
					// Row numbers near the end of uint64, such as
					// Find's bottom, Pos{Row: ^uint64(0)}.
					n = ^uint64(0) - uint64(src.n(4))
				}
				view := 1 + src.n(10)
				s.Reveal(n, view)
				checkRevealed(t, &s, n, view)
			case 7:
				// A whole row is written, so a wide character always
				// has the cell it covers: the grid stays valid.
				y := src.n(rows)
				for x := range cols {
					g.SetCell(x, y, screen.Cell{Width: 1})
				}
				for x, c := range src.cells(cols) {
					g.SetCell(x, y, c)
				}
			case 8:
				if err := g.Valid(); err != nil {
					t.Fatalf("the test made a grid that is not valid: %v", err)
				}
				checkFind(t, &s, g, src)
			}
			checkBounds(t, &s)
		}
	})
}

// checkAdded checks one Add against the terminal client's rules
// (docs/spec/screen.md §8.7): last is the number of the row after the
// newest before it, next the next line number it expected.
func checkAdded(t *testing.T, s *Scrollback, h screen.History, last uint64, added int, next uint64, started bool) {
	t.Helper()
	var wantMissed, from uint64
	switch {
	case started && h.Next < next:
		if added != 0 {
			t.Fatalf("a Next that goes back added %d rows", added)
		}
		return
	case !started:
		from = h.First()
	case h.First() > next:
		wantMissed, from = h.First()-next, h.First()
	default:
		from = next
	}
	want := int(h.Next - from)
	if wantMissed > 0 {
		want++
	}
	if added != want {
		t.Fatalf("added %d rows, want %d", added, want)
	}
	// The new rows are those numbered from last on, of those still held.
	n := max(last, s.First())
	end := s.First() + uint64(s.Len())
	if end-last != uint64(added) {
		t.Fatalf("row numbers moved by %d for %d rows added", end-last, added)
	}
	// From the newest back: lines h.Next-1, h.Next-2, ..., then the
	// marker, if any, on the first new row.
	line := h.Next
	for i := end; i > n; i-- {
		r := s.Row(i - 1)
		if r.Missed > 0 {
			if i-1 != last || r.Missed != wantMissed {
				t.Fatalf("marker of %d at row %d; want %d at row %d", r.Missed, i-1, wantMissed, last)
			}
			continue
		}
		line--
		if got := lineNumber(t, r.Cells); got != line {
			t.Fatalf("row %d is line %d, want line %d", i-1, got, line)
		}
	}
}

// checkStayed checks that new output leaves a view at the bottom there,
// and a view up in the history on the row that was at its top, top,
// unless that row went.
func checkStayed(t *testing.T, s *Scrollback, top uint64, bottom bool) {
	t.Helper()
	if bottom {
		if s.Offset() != 0 || s.Frac() != 0 {
			t.Fatalf("a view at the bottom is at offset %d+%v after new output", s.Offset(), s.Frac())
		}
		return
	}
	if want := max(top, s.First()); s.Top() != want {
		t.Fatalf("the view's top is row %d after new output, want %d", s.Top(), want)
	}
}

// checkRevealed checks that row n is in a view of rows rows after
// Reveal(n, rows). A row below the last row a view can show keeps the
// view at the bottom, and a dropped row puts the oldest row in view.
func checkRevealed(t *testing.T, s *Scrollback, n uint64, rows int) {
	t.Helper()
	end := s.First() + uint64(s.Len())
	top := end - uint64(s.Offset())
	switch {
	case n >= end+uint64(rows)-1:
		if s.Offset() != 0 {
			t.Fatalf("Reveal(%d, %d) of a row past the screen: offset %d, want 0", n, rows, s.Offset())
		}
	case max(n, s.First()) < top || max(n, s.First())-top >= uint64(rows):
		t.Fatalf("Reveal(%d, %d): the view starts at row %d", n, rows, top)
	}
}

func checkBounds(t *testing.T, s *Scrollback) {
	t.Helper()
	cells := 0
	for i := range s.Len() {
		cells += len(s.Row(s.First() + uint64(i)).Cells)
	}
	if s.Len() > s.maxLines || cells > s.maxCells || cells != s.cells {
		t.Fatalf("%d rows and %d cells (counted %d), over %d and %d", s.Len(), cells, s.cells, s.maxLines, s.maxCells)
	}
	if s.Offset() < 0 || s.Offset() > s.Len() {
		t.Fatalf("offset %d outside 0..%d", s.Offset(), s.Len())
	}
	if !(s.Frac() >= 0 && s.Frac() < 1) || (s.Offset() == s.Len() && s.Frac() != 0) {
		t.Fatalf("part of a row %v at offset %d of %d", s.Frac(), s.Offset(), s.Len())
	}
}

// checkFind searches from a random place and checks that what it finds
// matches, lies on the right side of the start, and agrees with the
// reference search.
func checkFind(t *testing.T, s *Scrollback, g *screen.Grid, src *source) {
	t.Helper()
	q := src.query()
	_, rows := g.Size()
	end := s.First() + uint64(s.Len()+rows)
	from := Pos{Row: s.First() + uint64(src.n(s.Len()+rows+2)), Col: src.n(12) - 1}
	if src.n(8) == 0 && s.First() > 0 {
		from.Row = s.First() - 1
	}
	backward := src.n(2) == 1
	m, ok := s.Find(g, q, from, backward)
	want, wantOK := referenceFind(s, g, q, from, backward)
	if ok != wantOK || m != want {
		t.Fatalf("Find(%q, %+v, backward %v) = %+v, %v; the reference finds %+v, %v", q.Text, from, backward, m, ok, want, wantOK)
	}
	// Count agrees with the reference's list of every match.
	newer, total := s.Count(g, q, from)
	all := referenceMatches(s, g, q)
	wantNewer := 0
	for _, m := range all {
		if m.Row > from.Row || m.Row == from.Row && m.Start >= from.Col {
			wantNewer++
		}
	}
	if total != len(all) || newer != wantNewer {
		t.Fatalf("Count(%q, %+v) = %d of %d; the reference counts %d of %d", q.Text, from, newer, total, wantNewer, len(all))
	}
	if !ok {
		return
	}
	if m.Row < s.First() || m.Row >= end || m.Start >= m.End {
		t.Fatalf("match %+v outside rows %d..%d", m, s.First(), end)
	}
	got := cellText(rowOf(s, g, m.Row)[m.Start:m.End])
	if q.IgnoreCase {
		got, q.Text = fold(got), fold(q.Text)
	}
	if got != q.Text {
		t.Fatalf("match %+v reads %q, not %q", m, got, q.Text)
	}
}

func rowOf(s *Scrollback, g *screen.Grid, n uint64) []screen.Cell {
	if i := n - s.First(); i < uint64(s.Len()) {
		return s.Row(n).Cells
	}
	return g.Row(int(n - s.First() - uint64(s.Len())))
}

// referenceFind is a slow search by another route: it lists every run of
// whole cells in every row, in order, and compares the run's text with
// the query.
func referenceFind(s *Scrollback, g *screen.Grid, q Query, from Pos, backward bool) (Match, bool) {
	all := referenceMatches(s, g, q)
	before := func(m Match) bool { return m.Row < from.Row || m.Row == from.Row && m.Start < from.Col }
	after := func(m Match) bool { return m.Row > from.Row || m.Row == from.Row && m.Start > from.Col }
	if backward {
		for i := len(all) - 1; i >= 0; i-- {
			if before(all[i]) {
				return all[i], true
			}
		}
		return Match{}, false
	}
	for _, m := range all {
		if after(m) {
			return m, true
		}
	}
	return Match{}, false
}

// referenceMatches is every match of q, in order: every run of whole
// cells in every row whose text is the query.
func referenceMatches(s *Scrollback, g *screen.Grid, q Query) []Match {
	if q.Text == "" {
		return nil
	}
	want := q.Text
	if q.IgnoreCase {
		want = fold(want)
	}
	_, rows := g.Size()
	var all []Match
	for n := s.First(); n < s.First()+uint64(s.Len()+rows); n++ {
		cells := rowOf(s, g, n)
		for i := range cells {
			if cells[i].Width == 0 {
				continue
			}
			for j := i + 1; j <= len(cells); j++ {
				if j < len(cells) && cells[j].Width == 0 {
					continue
				}
				text := cellText(cells[i:j])
				if q.IgnoreCase {
					text = fold(text)
				}
				if text == want {
					all = append(all, Match{Row: n, Start: i, End: j})
				}
			}
		}
	}
	return all
}
