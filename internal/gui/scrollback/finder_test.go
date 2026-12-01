package scrollback

import (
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

func TestOlderAndNewerStepThroughTheMatchesAndStopAtTheEnds(t *testing.T) {
	s, g := finding(t)
	var f Finder
	f.Open()
	f.Type(s, g, "needle")
	for _, want := range []uint64{5, 3, 1} {
		if !f.Older(s, g) {
			t.Fatalf("no older match than row %d", want)
		}
		if m, _ := f.Match(s); m.Row != want {
			t.Fatalf("older match on row %d, want %d", m.Row, want)
		}
	}
	if f.Older(s, g) {
		t.Error("found a match older than the oldest")
	}
	if m, _ := f.Match(s); m.Row != 1 {
		t.Errorf("match on row %d after the oldest, want it to stay on 1", m.Row)
	}
	if !f.Newer(s, g) {
		t.Fatal("no newer match")
	}
	if m, _ := f.Match(s); m.Row != 3 || m.Start != 2 {
		t.Errorf("newer match %+v, want row 3 at column 2", m)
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
	if f.Older(s, g) || f.Newer(s, g) {
		t.Error("a case-sensitive search found a second match")
	}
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
