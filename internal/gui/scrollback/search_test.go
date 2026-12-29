package scrollback

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// searchable is a history of three rows and a screen of two.
func searchable(t *testing.T) (*Scrollback, *screen.Grid) {
	t.Helper()
	var s Scrollback
	s.Add(history(3, [][]screen.Cell{line("make all"), line("error: x"), line("Error two")}))
	g := screen.NewGrid(10, 2)
	for x, c := range line("$ error") {
		g.SetCell(x, 1, c)
	}
	return &s, g
}

var top = Pos{Row: 0, Col: -1}

func TestSearchForwardFindsEachMatchInTurnThenStops(t *testing.T) {
	s, g := searchable(t)
	q := Query{Text: "error"}
	want := []Match{{Row: 1, Start: 0, End: 5}, {Row: 4, Start: 2, End: 7}}
	from := top
	for _, w := range want {
		m, ok := s.Find(g, q, from, false)
		if !ok || m != w {
			t.Fatalf("found %+v, %v; want %+v", m, ok, w)
		}
		from = Pos{Row: m.Row, Col: m.Start}
	}
	if m, ok := s.Find(g, q, from, false); ok {
		t.Errorf("found %+v after the last match", m)
	}
}

func TestSearchBackwardFindsEachMatchInTurnThenStops(t *testing.T) {
	s, g := searchable(t)
	q := Query{Text: "ERROR", IgnoreCase: true}
	want := []Match{{Row: 4, Start: 2, End: 7}, {Row: 2, Start: 0, End: 5}, {Row: 1, Start: 0, End: 5}}
	from := Pos{Row: ^uint64(0)}
	for _, w := range want {
		m, ok := s.Find(g, q, from, true)
		if !ok || m != w {
			t.Fatalf("found %+v, %v; want %+v", m, ok, w)
		}
		from = Pos{Row: m.Row, Col: m.Start}
	}
	if m, ok := s.Find(g, q, from, true); ok {
		t.Errorf("found %+v before the first match", m)
	}
}

func TestOverlappingMatchesAreEachFound(t *testing.T) {
	var s Scrollback
	s.Add(history(1, [][]screen.Cell{line("aaa")}))
	q := Query{Text: "aa"}
	m, _ := s.Find(nil, q, top, false)
	m, ok := s.Find(nil, q, Pos{Row: m.Row, Col: m.Start}, false)
	if !ok || m.Start != 1 {
		t.Errorf("second match %+v, %v; want one at column 1", m, ok)
	}
}

func TestABlankCellMatchesASpace(t *testing.T) {
	var s Scrollback
	s.Add(history(1, [][]screen.Cell{line("a  b")}))
	if m, ok := s.Find(nil, Query{Text: "a  b"}, top, false); !ok || m.End != 4 {
		t.Errorf("found %+v, %v; want columns 0 to 4", m, ok)
	}
}

func TestAMatchCoversTheWholeWideCharacter(t *testing.T) {
	var s Scrollback
	cells := []screen.Cell{{Text: "a", Width: 1}, {Text: "語", Width: 2}, {Width: 0}, {Text: "b", Width: 1}}
	s.Add(history(1, [][]screen.Cell{cells}))
	m, ok := s.Find(nil, Query{Text: "語"}, top, false)
	if !ok || m.Start != 1 || m.End != 3 {
		t.Errorf("found %+v, %v; want columns 1 to 3", m, ok)
	}
	m, ok = s.Find(nil, Query{Text: "語b"}, top, false)
	if !ok || m.Start != 1 || m.End != 4 {
		t.Errorf("found %+v, %v; want columns 1 to 4", m, ok)
	}
}

func TestAQueryNeverMatchesPartOfACluster(t *testing.T) {
	var s Scrollback
	// e and a combining acute accent are one cell.
	cells := []screen.Cell{{Text: "é", Width: 1}, {Text: "x", Width: 1}}
	s.Add(history(1, [][]screen.Cell{cells}))
	if m, ok := s.Find(nil, Query{Text: "e"}, top, false); ok {
		t.Errorf("found %+v inside the cluster", m)
	}
	if _, ok := s.Find(nil, Query{Text: "éx"}, top, false); !ok {
		t.Error("the whole cluster and the next cell did not match")
	}
}

func TestIgnoreCaseFoldsBeyondASCII(t *testing.T) {
	var s Scrollback
	s.Add(history(1, [][]screen.Cell{line("ΣΊΣΥΦΟΣ")}))
	if _, ok := s.Find(nil, Query{Text: "σίσυφος", IgnoreCase: true}, top, false); !ok {
		t.Error("lower-case Greek did not find upper-case Greek")
	}
	if _, ok := s.Find(nil, Query{Text: "σίσυφος"}, top, false); ok {
		t.Error("a search that minds case found a different case")
	}
}

func TestMarkerRowsMatchNothing(t *testing.T) {
	var s Scrollback
	s.Add(history(1, numbered(0, 1)))
	s.Add(screen.History{Next: 10, Lines: numbered(9, 10)})
	m, ok := s.Find(nil, Query{Text: "L"}, Pos{Row: 1, Col: -1}, false)
	if !ok || m.Row != 2 {
		t.Errorf("found %+v, %v; want row 2, after the marker", m, ok)
	}
}

func TestAnEmptyQueryOrEmptyHistoryFindsNothing(t *testing.T) {
	var s Scrollback
	if _, ok := s.Find(nil, Query{Text: "a"}, top, false); ok {
		t.Error("found text in nothing")
	}
	s.Add(history(1, [][]screen.Cell{line("a")}))
	if _, ok := s.Find(nil, Query{}, top, false); ok {
		t.Error("an empty query found something")
	}
}

func TestRowNumbersStayTheSameWhenOldRowsGo(t *testing.T) {
	s := Scrollback{maxLines: 3, maxCells: 100}
	s.Add(history(3, numbered(0, 3)))
	m, _ := s.Find(nil, Query{Text: "L2"}, top, false)
	s.Add(history(5, numbered(0, 5)))
	again, ok := s.Find(nil, Query{Text: "L2"}, top, false)
	if !ok || again != m {
		t.Errorf("after two rows went, L2 is at %+v, %v; it was at %+v", again, ok, m)
	}
	if got := cellText(s.Row(m.Row).Cells); got != "L2" {
		t.Errorf("row %d reads %q", m.Row, got)
	}
}

// remoteFilled is a history of rows rows of cols cells, each cell an e
// with 21 combining acute accents: 64 bytes, the most a cell holds.
func remoteFilled(rows, cols int) *Scrollback {
	cluster := "e" + strings.Repeat("́", 21)
	row := make([]screen.Cell, cols)
	for i := range row {
		row[i] = screen.Cell{Text: cluster, Width: 1}
	}
	lines := make([][]screen.Cell, rows)
	for i := range lines {
		lines[i] = row
	}
	var s Scrollback
	s.Add(history(uint64(rows), lines))
	return &s
}

func TestASearchAllocatesNothingForEachRowItReads(t *testing.T) {
	// The remote program controls the history, so a search must do no
	// work for each row beyond reading its cells: Ctrl+Shift+F searches
	// on the window's goroutine (terminal.md §2).
	s := remoteFilled(500, 200)
	for _, q := range []Query{{Text: "zz"}, {Text: "ZZ", IgnoreCase: true}, {Text: "ée", IgnoreCase: true}} {
		allocs := testing.AllocsPerRun(5, func() {
			s.Find(nil, q, top, false)
			s.Find(nil, q, Pos{Row: ^uint64(0)}, true)
		})
		if allocs > 2 {
			t.Errorf("searching %d rows for %q allocated %v times, want at most 2", s.Len(), q.Text, allocs)
		}
	}
}

// BenchmarkFindInAFullHistory searches a history that the remote filled
// to the caps with the longest clusters, and finds nothing.
func BenchmarkFindInAFullHistory(b *testing.B) {
	s := remoteFilled(MaxLines, MaxCells/MaxLines)
	q := Query{Text: "zz", IgnoreCase: true}
	for b.Loop() {
		s.Find(nil, q, top, false)
	}
}

func TestASearchFromADroppedRowStartsAtTheOldest(t *testing.T) {
	s := Scrollback{maxLines: 2, maxCells: 100}
	s.Add(history(4, numbered(0, 4)))
	m, ok := s.Find(nil, Query{Text: "L"}, Pos{Row: 1, Col: 99}, false)
	if !ok || m.Row != 2 {
		t.Errorf("found %+v, %v; want row 2, the oldest held", m, ok)
	}
	if m, ok := s.Find(nil, Query{Text: "L"}, Pos{Row: 1, Col: 99}, true); ok {
		t.Errorf("backward from a dropped row found %+v", m)
	}
}
