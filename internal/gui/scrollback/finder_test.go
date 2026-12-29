package scrollback

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// finding is a history with "needle" on rows 1, 3 and 5, and a screen
// with it on its second row, number 8.
func finding(t *testing.T) (*Scrollback, *screen.Grid) {
	t.Helper()
	var s Scrollback
	s.Add(history(7, [][]screen.Cell{
		line("a"), line("needle 1"), line("b"), line("x needle 3"),
		line("c"), line("Needle 5"), line("d"),
	}))
	return &s, screenOf(t, 12, "$ ls", "needle 8")
}

func TestTypingFindsTheNewestMatch(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	for _, r := range "needle" {
		f.Type(s, g, string(r))
	}
	m, ok := f.Match(s)
	if !ok || m != (Match{Row: 8, Start: 0, End: 6}) {
		t.Errorf("match %+v, %v; want row 8", m, ok)
	}
}

// at is the finder's match row, its place and whether the last step
// wrapped.
type at struct {
	row      uint64
	n, total int
	wrapped  bool
}

func position(s *Scrollback, g *screen.Grid, f *Finder) at {
	m, _ := f.Match(s)
	n, total := f.Position(s, g)
	return at{m.Row, n, total, f.Wrapped()}
}

func TestOlderAndNewerStepThroughTheMatchesAndWrapRoundAtTheEnds(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "needle")
	if got, want := position(s, g, &f), (at{8, 1, 4, false}); got != want {
		t.Fatalf("after typing: %+v, want %+v", got, want)
	}
	steps := []struct {
		older bool
		want  at
	}{
		{true, at{5, 2, 4, false}},
		{true, at{3, 3, 4, false}},
		{true, at{1, 4, 4, false}},
		// At the oldest, Enter goes round to the newest.
		{true, at{8, 1, 4, true}},
		// At the newest, Shift+Enter goes round to the oldest.
		{false, at{1, 4, 4, true}},
		{false, at{3, 3, 4, false}},
		{false, at{5, 2, 4, false}},
		{false, at{8, 1, 4, false}},
		{false, at{1, 4, 4, true}},
	}
	for i, st := range steps {
		var ok bool
		if st.older {
			ok = f.Older(s, g)
		} else {
			ok = f.Newer(s, g)
		}
		if got := position(s, g, &f); !ok || got != st.want {
			t.Fatalf("step %d (older %v): %+v, %v; want %+v", i, st.older, got, ok, st.want)
		}
	}
	if m, _ := f.Match(s); m.Row != 1 || m.Start != 0 {
		t.Errorf("match %+v, want row 1 at column 0", m)
	}
	f.Type(s, g, " ")
	if f.Wrapped() {
		t.Error("typing kept the wrapped mark")
	}
}

func TestOneMatchWrapsRoundToItself(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "Needle")
	if got, want := position(s, g, &f), (at{5, 1, 1, false}); got != want {
		t.Fatalf("after typing: %+v, want %+v", got, want)
	}
	if !f.Older(s, g) || position(s, g, &f) != (at{5, 1, 1, true}) {
		t.Errorf("Older gives %+v, want the same match, wrapped", position(s, g, &f))
	}
	if !f.Newer(s, g) || position(s, g, &f) != (at{5, 1, 1, true}) {
		t.Errorf("Newer gives %+v, want the same match, wrapped", position(s, g, &f))
	}
}

func TestACapitalLetterMakesTheSearchCaseSensitive(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "Needle")
	if m, ok := f.Match(s); !ok || m.Row != 5 {
		t.Errorf("match %+v, %v; want only row 5", m, ok)
	}
	if _, total := f.Position(s, g); total != 1 {
		t.Errorf("a case-sensitive search counts %d matches, want 1", total)
	}
}

func TestNoMatchIsZeroOfZero(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "absent")
	if n, total := f.Position(s, g); n != 0 || total != 0 {
		t.Errorf("no match is %d of %d, want 0 of 0", n, total)
	}
	if f.Older(s, g) || f.Newer(s, g) || f.Wrapped() {
		t.Error("a step with no match found one or wrapped")
	}
}

func TestThePositionCountsAgainWhenTheScreenChanges(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "needle")
	f.Older(s, g) // row 5
	if n, total := f.Position(s, g); n != 2 || total != 4 {
		t.Fatalf("%d of %d, want 2 of 4", n, total)
	}
	g2 := screenOf(t, 12, "needle a", "needle 8")
	if n, total := f.Position(s, g2); n != 3 || total != 5 {
		t.Errorf("with a second match on the screen: %d of %d, want 3 of 5", n, total)
	}
}

func TestCountingAThousandRowsAllocatesNothing(t *testing.T) {
	s, g := thousand()
	q := Query{Text: "needle-"}
	allocs := testing.AllocsPerRun(10, func() { s.Count(g, q, Pos{Row: 500}) })
	if allocs != 0 {
		t.Errorf("Count allocates %v times over 1000 rows, want 0", allocs)
	}
	if newer, total := s.Count(g, q, Pos{Row: 500}); total != 10 || newer != 5 {
		t.Errorf("Count gives %d of %d, want 5 of 10", newer, total)
	}
}

// thousand is a history of 1000 rows of 70 columns, with needle-N on
// every hundredth, and an empty screen after it.
func thousand() (*Scrollback, *screen.Grid) {
	var lines [][]screen.Cell
	for i := range 1000 {
		word := "row"
		if i%100 == 50 {
			word = "needle"
		}
		lines = append(lines, line(fmt.Sprintf("%s-%d %s", word, i, strings.Repeat("x", 60))))
	}
	var s Scrollback
	s.Add(history(1000, lines))
	return &s, screen.NewGrid(80, 24)
}

// BenchmarkCount is the count after a step of a search through 1000
// rows of history (terminal.md §2, step 7d), and through the history's cap.
func BenchmarkCount(b *testing.B) {
	s, g := thousand()
	q := Query{Text: "needle-", IgnoreCase: true}
	b.Run("1000 rows", func(b *testing.B) {
		for b.Loop() {
			s.Count(g, q, Pos{Row: 500})
		}
	})
	var full Scrollback
	for next := uint64(1000); full.Len() < MaxLines; next += 1000 {
		h := history(next, nil)
		for i := range 1000 {
			h.Lines = append(h.Lines, s.Row(uint64(i)).Cells)
		}
		full.Add(h)
	}
	b.Run("MaxLines rows", func(b *testing.B) {
		for b.Loop() {
			full.Count(g, q, Pos{Row: 500})
		}
	})
}

func TestBackspaceRemovesARuneAndSearchesAgain(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	if f.Type(s, g, "needle é") {
		t.Fatal("found text that is not there")
	}
	if !f.Backspace(s, g) || f.Text() != "needle " {
		t.Errorf("text %q after a backspace, want %q and a match", f.Text(), "needle ")
	}
}

func TestTheSearchTextStopsAtMaxQueryOnARuneBoundary(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, strings.Repeat("a", MaxQuery-1))
	f.Type(s, g, "éé")
	if len(f.Text()) != MaxQuery-1 || !utf8.ValidString(f.Text()) {
		t.Errorf("text of %d bytes, valid %v; want %d valid", len(f.Text()), utf8.ValidString(f.Text()), MaxQuery-1)
	}
}

func TestAClosedFinderShowsNoMatch(t *testing.T) {
	s, g := finding(t)
	var f Finder
	if f.Type(s, g, "needle") || f.Older(s, g) {
		t.Error("a closed finder searched")
	}
	f.Open()
	f.Type(s, g, "needle")
	f.Close()
	if _, ok := f.Match(s); ok || f.IsOpen() || f.Text() != "" {
		t.Error("a closed finder still shows its match")
	}
}

func TestAMatchOnADroppedRowNoLongerShows(t *testing.T) {
	s := &Scrollback{maxLines: 3, maxCells: 1000}
	s.Add(history(2, [][]screen.Cell{line("needle"), line("b")}))
	var f Finder
	f.Open()
	f.Type(s, nil, "needle")
	s.Add(history(4, [][]screen.Cell{line("b"), line("c"), line("d")}))
	if m, ok := f.Match(s); ok {
		t.Errorf("match %+v on a dropped row", m)
	}
}
