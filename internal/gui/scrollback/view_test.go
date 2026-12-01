package scrollback

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
)

// screenOf is a grid with one row for each of texts.
func screenOf(t *testing.T, cols int, texts ...string) *screen.Grid {
	t.Helper()
	g := screen.NewGrid(cols, len(texts))
	for y, s := range texts {
		for x, c := range line(s) {
			g.SetCell(x, y, c)
		}
	}
	return g
}

func TestTheScreenRowsFollowTheHistoryRows(t *testing.T) {
	var s Scrollback
	s.Add(history(3, numbered(0, 3)))
	g := screenOf(t, 4, "s0", "s1")
	if s.End() != 3 || s.Top() != 3 {
		t.Fatalf("end %d, top %d; want 3, 3", s.End(), s.Top())
	}
	want := []string{"L0", "L1", "L2", "s0  ", "s1  "}
	for n, w := range want {
		r, ok := s.Line(g, uint64(n))
		if !ok || cellText(r.Cells) != w {
			t.Errorf("row %d is %q, %v; want %q", n, cellText(r.Cells), ok, w)
		}
	}
	if _, ok := s.Line(g, 5); ok {
		t.Error("row 5 below the screen is held")
	}
	if _, ok := s.Line(nil, 3); ok {
		t.Error("a screen row is held with no screen")
	}
}

func TestTheTopOfTheViewMovesWithTheOffset(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(4)
	if s.Top() != 6 {
		t.Errorf("top %d, want 6", s.Top())
	}
}

func TestDroppedRowsAreNotHeld(t *testing.T) {
	s := Scrollback{maxLines: 2, maxCells: 1000}
	s.Add(history(5, numbered(0, 5)))
	if _, ok := s.Line(nil, 2); ok {
		t.Error("dropped row 2 is held")
	}
	if r, ok := s.Line(nil, 3); !ok || cellText(r.Cells) != "L3" {
		t.Errorf("row 3 is %q, %v; want L3", cellText(r.Cells), ok)
	}
}

func TestASelectionCopiesFromTheHistoryAndTheScreen(t *testing.T) {
	var s Scrollback
	s.Add(history(3, numbered(0, 3)))
	src := Source{S: &s, G: screenOf(t, 4, "s0", "s1")}
	if first, end := src.Bounds(); first != 0 || end != 5 {
		t.Fatalf("bounds %d..%d, want 0..5", first, end)
	}
	var sel selection.Selection
	sel.Start(selection.Pos{Row: 1, Col: 0}, 1)
	sel.Extend(selection.Pos{Row: 3, Col: 1})
	if got, want := sel.Text(src), "L1\nL2\ns0"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

func TestASelectionOnAHistoryRowStaysWhileOutputScrolls(t *testing.T) {
	var s Scrollback
	s.Add(history(3, numbered(0, 3)))
	g := screenOf(t, 4, "L3")
	var sel selection.Selection
	sel.Start(selection.Pos{Row: 1, Col: 0}, 2)
	if _, ok := sel.Span(Source{S: &s, G: g}); !ok {
		t.Fatal("no span for a double-click on a history row")
	}
	// The screen's row scrolls into the history, and a new row shows.
	s.Add(history(4, numbered(0, 4)))
	src := Source{S: &s, G: screenOf(t, 4, "L4")}
	if got := sel.Text(src); got != "L1" {
		t.Errorf("copied %q after the output scrolled, want L1", got)
	}
}

func TestAMarkerRowCopiesAsAnEmptyLine(t *testing.T) {
	var s Scrollback
	s.Add(history(2, numbered(0, 2)))
	s.Add(history(10, numbered(8, 10)))
	src := Source{S: &s}
	var sel selection.Selection
	sel.Start(selection.Pos{Row: 1, Col: 0}, 1)
	sel.Extend(selection.Pos{Row: 3, Col: 1})
	if got, want := sel.Text(src), "L1\n\nL8"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	if got := strings.Join(texts(&s), ","); got != "L0,L1,-6,L8,L9" {
		t.Errorf("history %q", got)
	}
}
