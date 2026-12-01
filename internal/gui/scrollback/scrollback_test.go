package scrollback

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"unsafe"

	"github.com/danielbodart/mosey/internal/screen"
)

// line is a history line with one cell per rune of s.
func line(s string) []screen.Cell {
	var cells []screen.Cell
	for _, r := range s {
		t := string(r)
		if r == ' ' {
			t = ""
		}
		cells = append(cells, screen.Cell{Text: t, Width: 1})
	}
	return cells
}

// numbered is the lines numbered from..to-1, each reading "L<n>".
func numbered(from, to uint64) [][]screen.Cell {
	var lines [][]screen.Cell
	for n := from; n < to; n++ {
		lines = append(lines, line(fmt.Sprintf("L%d", n)))
	}
	return lines
}

// texts is the text of each row held, with a marker as "-N".
func texts(s *Scrollback) []string {
	var out []string
	for i := range s.Len() {
		r := s.Row(s.First() + uint64(i))
		if r.Missed > 0 {
			out = append(out, fmt.Sprintf("-%d", r.Missed))
			continue
		}
		out = append(out, cellText(r.Cells))
	}
	return out
}

func cellText(cells []screen.Cell) string {
	var b strings.Builder
	for _, c := range cells {
		if c.Width == 0 {
			continue
		}
		if c.Text == "" {
			b.WriteByte(' ')
		}
		b.WriteString(c.Text)
	}
	return b.String()
}

func history(next uint64, lines [][]screen.Cell) screen.History {
	return screen.History{}.Add(next, lines)
}

func TestEachHistoryLineIsAddedOnceAcrossFrames(t *testing.T) {
	var s Scrollback
	s.Add(history(3, numbered(0, 3)))
	// The next frame still holds lines 1 and 2, and brings 3 and 4.
	s.Add(history(5, numbered(1, 5)))
	// A frame with nothing new adds nothing.
	if n := s.Add(history(5, numbered(2, 5))); n != 0 {
		t.Errorf("a repeated frame added %d rows, want 0", n)
	}
	got := strings.Join(texts(&s), ",")
	if want := "L0,L1,L2,L3,L4"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
}

func TestTheFirstFrameAddsTheWholeWindow(t *testing.T) {
	var s Scrollback
	// The server's window starts at line 10: lines 0 to 9 are gone, but
	// a new window has missed nothing it ever had, so there is no marker.
	s.Add(history(20, numbered(10, 20)))
	if got := len(texts(&s)); got != 10 {
		t.Errorf("first frame added %d rows, want the window's 10", got)
	}
	if s.Row(s.First()).Missed != 0 {
		t.Error("the first frame starts with a marker")
	}
}

func TestAGapAddsOneMarkerWithTheCountThenTheWholeWindow(t *testing.T) {
	var s Scrollback
	s.Add(history(2, numbered(0, 2)))
	// Lines 2 to 6 never arrive; the window now holds 7 to 9.
	s.Add(screen.History{Next: 10, Lines: numbered(7, 10)})
	got := strings.Join(texts(&s), ",")
	if want := "L0,L1,-5,L7,L8,L9"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
}

func TestANextThatGoesBackAddsNothingAndStartsAgainFromThere(t *testing.T) {
	var s Scrollback
	s.Add(history(5, numbered(0, 5)))
	if n := s.Add(history(3, numbered(0, 3))); n != 0 {
		t.Errorf("a Next that goes back added %d rows", n)
	}
	// From there, line 3 is new again, as in the terminal client.
	s.Add(history(4, numbered(0, 4)))
	got := strings.Join(texts(&s), ",")
	if want := "L0,L1,L2,L3,L4,L3"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
}

func TestAnInvalidHistoryAddsNothing(t *testing.T) {
	var s Scrollback
	if n := s.Add(screen.History{Next: 1, Lines: numbered(0, 2)}); n != 0 {
		t.Errorf("two lines with Next 1 added %d rows", n)
	}
}

func TestTheAlternateScreenAddsNoHistoryUntilItEnds(t *testing.T) {
	var s Scrollback
	g := screen.NewGrid(10, 3)
	g.History = history(2, numbered(0, 2))
	g.Modes.AltScreen = true
	if n := s.Update(g); n != 0 {
		t.Errorf("on the alternate screen, added %d rows", n)
	}
	g.Modes.AltScreen = false
	if n := s.Update(g); n != 2 {
		t.Errorf("after the alternate screen, added %d rows, want 2", n)
	}
}

func TestTheOldestRowsGoAtTheLineCap(t *testing.T) {
	s := Scrollback{maxLines: 4, maxCells: 1000}
	s.Add(history(6, numbered(0, 6)))
	got := strings.Join(texts(&s), ",")
	if want := "L2,L3,L4,L5"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
	if s.First() != 2 {
		t.Errorf("First is %d after two rows went, want 2", s.First())
	}
}

func TestTheOldestRowsGoAtTheCellCap(t *testing.T) {
	s := Scrollback{maxLines: 100, maxCells: 5}
	s.Add(history(3, [][]screen.Cell{line("aaa"), line("bb"), line("ccc")}))
	got := strings.Join(texts(&s), ",")
	if want := "bb,ccc"; got != want {
		t.Errorf("history %q, want %q", got, want)
	}
}

func TestTheCapsHoldAtTheRealBounds(t *testing.T) {
	var s Scrollback
	wide := make([]screen.Cell, screen.MaxCols)
	for i := range wide {
		wide[i] = screen.Cell{Width: 1}
	}
	var next uint64
	for range 3 * MaxCells / screen.HistoryCells {
		lines := make([][]screen.Cell, screen.HistoryCells/screen.MaxCols)
		for i := range lines {
			lines[i] = wide
		}
		next += uint64(len(lines))
		s.Add(history(next, lines))
	}
	if s.Len() > MaxLines || s.cells > MaxCells {
		t.Errorf("held %d rows and %d cells, over %d and %d", s.Len(), s.cells, MaxLines, MaxCells)
	}
	if s.cells != MaxCells {
		t.Errorf("held %d cells, want the cap %d once it is reached", s.cells, MaxCells)
	}
}

func TestTheWorstCellBytesCountTheCellAndItsText(t *testing.T) {
	// Each cell's text is its own string on the heap, of up to
	// MaxCluster bytes, as well as the cell itself.
	if n := unsafe.Sizeof(screen.Cell{}) + screen.MaxCluster; n > worstCellBytes {
		t.Errorf("a cell and its text take %d bytes, over worstCellBytes %d: update it and MaxCells' comment", n, worstCellBytes)
	}
	// MaxCells' comment gives the worst case as about 240 MB.
	if mb := MaxCells * worstCellBytes / 1_000_000; mb != 240 {
		t.Errorf("the worst case is %d MB: update MaxCells' comment", mb)
	}
}

func TestNewOutputPutsTheViewBackAtTheBottom(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(4)
	s.Add(history(11, numbered(0, 11)))
	if s.Offset() != 0 {
		t.Errorf("offset %d after new output, want 0", s.Offset())
	}
}

func TestAFrameWithNoNewLinesLeavesTheViewWhereItIs(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(4)
	s.Add(history(10, numbered(0, 10)))
	if s.Offset() != 4 {
		t.Errorf("offset %d, want 4", s.Offset())
	}
}

func TestScrollStopsAtBothEnds(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(math.MaxInt)
	if s.Offset() != 10 {
		t.Errorf("offset %d after scrolling far up, want 10", s.Offset())
	}
	s.Scroll(math.MinInt)
	if s.Offset() != 0 {
		t.Errorf("offset %d after scrolling far down, want 0", s.Offset())
	}
}

func TestAPageMovesTheRowsTheWindowShows(t *testing.T) {
	var s Scrollback
	s.Add(history(100, numbered(0, 100)))
	s.Page(true, 24)
	s.Page(true, 24)
	s.Page(false, 24)
	if s.Offset() != 24 {
		t.Errorf("offset %d, want 24", s.Offset())
	}
}

func TestDroppingRowsKeepsTheOffsetInRange(t *testing.T) {
	s := Scrollback{maxLines: 5, maxCells: 1000}
	s.Add(history(5, numbered(0, 5)))
	s.Scroll(5)
	s.maxLines = 2
	s.push(Row{Cells: line("x")})
	if s.Offset() > s.Len() {
		t.Errorf("offset %d over the %d rows held", s.Offset(), s.Len())
	}
}

func TestTheWheelKeepsPartRowsUntilTheyMakeAWholeOne(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(5)
	// Up is a negative distance in Gio. Three moves of a third of a row
	// each make one row.
	for range 2 {
		if n := s.Wheel(-6, 20); n != 0 {
			t.Fatalf("part of a row moved the view %d rows", n)
		}
	}
	if n := s.Wheel(-8, 20); n != 1 {
		t.Errorf("the third part moved the view %d rows, want 1", n)
	}
	if n := s.Wheel(45, 20); n != -2 {
		t.Errorf("down 2.25 rows moved the view %d rows, want -2", n)
	}
}

func TestTheWheelForgetsTheRestWhenItTurns(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	s.Scroll(5)
	s.Wheel(-15, 20)
	if n := s.Wheel(10, 20); n != 0 {
		t.Errorf("turning down after part of a row up moved %d rows", n)
	}
}

func TestTheWheelIgnoresDistancesThatAreNotNumbers(t *testing.T) {
	var s Scrollback
	s.Add(history(10, numbered(0, 10)))
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	for _, c := range [][2]float32{{nan, 20}, {inf, 20}, {-inf, 20}, {5, 0}, {5, -1}, {5, nan}, {5, inf}} {
		if n := s.Wheel(c[0], c[1]); n != 0 || s.Offset() != 0 {
			t.Errorf("Wheel(%v, %v) moved %d rows", c[0], c[1], n)
		}
	}
	if n := s.Wheel(-math.MaxFloat32, 1e-30); n != 10 {
		t.Errorf("a huge distance moved %d rows, want the 10 held", n)
	}
}

func TestRevealScrollsOnlyAsFarAsItMust(t *testing.T) {
	var s Scrollback
	s.Add(history(100, numbered(0, 100)))
	// A row on the screen is already in view.
	s.Reveal(105, 24)
	if s.Offset() != 0 {
		t.Errorf("offset %d for a row on the screen, want 0", s.Offset())
	}
	// Row 50 above the view goes to the top.
	s.Reveal(50, 24)
	if s.Offset() != 50 {
		t.Errorf("offset %d for row 50, want 50", s.Offset())
	}
	// Row 80 below the view goes to the bottom row: the top is 57.
	s.Reveal(80, 24)
	if s.Offset() != 100-57 {
		t.Errorf("offset %d for row 80, want %d", s.Offset(), 100-57)
	}
}

func TestRevealOfARowFarBelowTheScreenStaysAtTheBottom(t *testing.T) {
	var s Scrollback
	s.Add(history(100, numbered(0, 100)))
	// Find takes Pos{Row: ^uint64(0)} as the bottom, so a caller can pass
	// that number on.
	s.Reveal(math.MaxUint64, 24)
	if s.Offset() != 0 {
		t.Errorf("offset %d for the last row number, want 0", s.Offset())
	}
	s.Scroll(50)
	s.Reveal(math.MaxUint64-1, 24)
	if s.Offset() != 0 {
		t.Errorf("offset %d for a row near the last number, want 0", s.Offset())
	}
}

// FuzzWheel checks that any wheel distance and row height keep the view
// in range and move it at most the rows held.
func FuzzWheel(f *testing.F) {
	f.Add(float32(-6), float32(20), float32(45), uint16(10))
	f.Add(float32(math.Inf(1)), float32(0), float32(math.NaN()), uint16(3))
	f.Add(float32(-math.MaxFloat32), float32(1e-38), float32(math.MaxFloat32), uint16(1000))
	f.Fuzz(func(t *testing.T, a, h, b float32, held uint16) {
		var s Scrollback
		n := uint64(held % 2000)
		s.Add(history(n, numbered(0, min(n, screen.HistoryLines))))
		for _, d := range []float32{a, b, a} {
			before := s.Offset()
			moved := s.Wheel(d, h)
			if s.Offset() < 0 || s.Offset() > s.Len() || moved != s.Offset()-before {
				t.Fatalf("Wheel(%v, %v): offset %d of %d, moved %d", d, h, s.Offset(), s.Len(), moved)
			}
			if math.IsNaN(s.wheel) || math.IsInf(s.wheel, 0) || (h > 0 && math.Abs(s.wheel) >= float64(h)) {
				t.Fatalf("Wheel(%v, %v) keeps %v, not part of a row", d, h, s.wheel)
			}
		}
	})
}
