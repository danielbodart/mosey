package selection_test

import (
	"math"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
)

// row makes a row from text, one cell per rune, padded with blanks to
// width. A rune in wide takes two cells.
func row(s string, width int) selection.Row {
	var cells []screen.Cell
	for _, r := range s {
		switch {
		case r == ' ':
			cells = append(cells, screen.Cell{Width: 1})
		case strings.ContainsRune(wide, r):
			cells = append(cells, screen.Cell{Text: string(r), Width: 2}, screen.Cell{Width: 0})
		default:
			cells = append(cells, screen.Cell{Text: string(r), Width: 1})
		}
	}
	for len(cells) < width {
		cells = append(cells, screen.Cell{Width: 1})
	}
	return selection.Row{Cells: cells}
}

const wide = "漢字"

// rows is a Source that starts at first, ten columns wide.
func rows(first uint64, lines ...string) selection.Rows {
	r := selection.Rows{First: first}
	for _, l := range lines {
		r.Lines = append(r.Lines, row(l, 10))
	}
	return r
}

func drag(from, to selection.Pos) *selection.Selection {
	var s selection.Selection
	s.Start(from, 1)
	s.Extend(to)
	return &s
}

func TestAClickWithNoDragSelectsNothing(t *testing.T) {
	src := rows(0, "hello")
	var s selection.Selection
	s.Start(selection.Pos{Col: 1}, 1)
	s.Extend(selection.Pos{Col: 1})
	if s.Active() || s.Text(src) != "" {
		t.Fatalf("active %v, text %q", s.Active(), s.Text(src))
	}
}

func TestADragSelectsTheCellsBetweenItsEndsInEitherDirection(t *testing.T) {
	src := rows(0, "hello world")
	for _, ends := range [][2]int{{1, 4}, {4, 1}} {
		s := drag(selection.Pos{Col: ends[0]}, selection.Pos{Col: ends[1]})
		if got := s.Text(src); got != "ello" {
			t.Errorf("drag %v: %q, want %q", ends, got, "ello")
		}
	}
}

func TestADragBackToItsAnchorSelectsOneCell(t *testing.T) {
	src := rows(0, "hello")
	s := drag(selection.Pos{Col: 1}, selection.Pos{Col: 3})
	s.Extend(selection.Pos{Col: 1})
	if got := s.Text(src); got != "e" {
		t.Fatalf("%q", got)
	}
}

func TestRowsAreJoinedWithANewlineAndLoseTheirTrailingBlanks(t *testing.T) {
	src := rows(5, "one", "two  x", "three")
	s := drag(selection.Pos{Row: 5, Col: 1}, selection.Pos{Row: 7, Col: 2})
	if got, want := s.Text(src), "ne\ntwo  x\nthr"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestAWrappedRowJoinsTheNextWithNoNewline(t *testing.T) {
	src := selection.Rows{Lines: []selection.Row{row("abcd", 4), row("ef", 4), row("gh", 4)}}
	src.Lines[0].Wraps = true
	s := drag(selection.Pos{Col: 2}, selection.Pos{Row: 2, Col: 9})
	if got, want := s.Text(src), "cdef\ngh"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestAWideCharacterCopiesOnceFromEitherOfItsCells(t *testing.T) {
	src := rows(0, "a漢b")
	for _, c := range []int{1, 2} {
		s := drag(selection.Pos{Col: c}, selection.Pos{Col: 3})
		if got := s.Text(src); got != "漢b" {
			t.Errorf("from column %d: %q", c, got)
		}
		span, _ := s.Span(src)
		if span.Start.Col != 1 {
			t.Errorf("from column %d: span starts at %d", c, span.Start.Col)
		}
	}
	s := drag(selection.Pos{Col: 0}, selection.Pos{Col: 1})
	if span, _ := s.Span(src); span.End.Col != 2 {
		t.Errorf("a span that ends on a wide character ends at %d, not on its second cell", span.End.Col)
	}
}

func TestADoubleClickSelectsAWord(t *testing.T) {
	src := selection.Rows{Lines: []selection.Row{row("ls ~/src/a-b.go:12 x", 30)}}
	cases := []struct {
		col  int
		want string
	}{
		{0, "ls"},
		{5, "~/src/a-b.go"},
		{15, ":"},
		{17, "12"},
		{2, ""},    // a single blank between words, which trims away
		{25, ""},   // the blanks after the text
		{99, ""},   // past the end of the row
		{19, "x"},  // the last word
		{16, "12"}, // the first cell of the word
		{11, "~/src/a-b.go"},
	}
	for _, c := range cases {
		var s selection.Selection
		s.Start(selection.Pos{Col: c.col}, 2)
		if got := s.Text(src); got != c.want {
			t.Errorf("column %d: %q, want %q", c.col, got, c.want)
		}
	}
}

func TestADoubleClickDragSelectsWholeWords(t *testing.T) {
	src := rows(0, "one two three")
	var s selection.Selection
	s.Start(selection.Pos{Col: 5}, 2)
	s.Extend(selection.Pos{Col: 9})
	if got := s.Text(src); got != "two three" {
		t.Fatalf("%q", got)
	}
}

func TestAWordRunsAcrossAWrappedRow(t *testing.T) {
	src := selection.Rows{Lines: []selection.Row{row("x abc", 5), row("def y", 5)}}
	src.Lines[0].Wraps = true
	var s selection.Selection
	s.Start(selection.Pos{Row: 1, Col: 0}, 2)
	if got := s.Text(src); got != "abcdef" {
		t.Fatalf("%q", got)
	}
}

func TestTheWordCharactersCanChange(t *testing.T) {
	src := rows(0, "a.b:c")
	s := selection.Selection{IsWord: selection.WordChars(":")}
	s.Start(selection.Pos{Col: 3}, 2)
	if got := s.Text(src); got != "b:c" {
		t.Fatalf("%q", got)
	}
}

func TestATripleClickSelectsTheLogicalLine(t *testing.T) {
	src := selection.Rows{Lines: []selection.Row{row("x", 4), row("abcd", 4), row("ef", 4), row("y", 4)}}
	src.Lines[1].Wraps = true
	var s selection.Selection
	s.Start(selection.Pos{Row: 2, Col: 3}, 3)
	if got := s.Text(src); got != "abcdef" {
		t.Fatalf("%q", got)
	}
	s.Extend(selection.Pos{Row: 3})
	if got := s.Text(src); got != "abcdef\ny" {
		t.Fatalf("after a drag: %q", got)
	}
}

func TestCopiedTextHasNoControlsFromACell(t *testing.T) {
	evil := selection.Row{Cells: []screen.Cell{
		{Text: "a\nrm -rf ~\r", Width: 1}, {Text: "\x1b[201~", Width: 1},
		{Text: "\u009b31m", Width: 1}, {Text: "‮b", Width: 1}, {Text: "\xff\t", Width: 1},
	}}
	src := selection.Rows{Lines: []selection.Row{evil}}
	s := drag(selection.Pos{}, selection.Pos{Col: 9})
	if got, want := s.Text(src), "arm -rf ~[201~31mb"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestASelectionStaysOnItsTextWhileHistoryGrows(t *testing.T) {
	src := rows(0, "one", "two", "three")
	s := drag(selection.Pos{Row: 1}, selection.Pos{Row: 1, Col: 2})
	// Two more lines scroll in, and the oldest drops at the cap.
	src = rows(1, "two", "three", "four", "five")
	s.Keep(src.Bounds())
	if got := s.Text(src); got != "two" {
		t.Fatalf("%q", got)
	}
}

func TestASelectionIsCutWhenItsFirstRowsScrollOut(t *testing.T) {
	src := rows(3, "three", "four")
	s := drag(selection.Pos{Row: 1, Col: 1}, selection.Pos{Row: 4, Col: 1})
	s.Keep(src.Bounds())
	if got := s.Text(src); got != "three\nfo" {
		t.Fatalf("%q", got)
	}
}

func TestASelectionIsClearedWhenAllItsRowsScrollOut(t *testing.T) {
	s := drag(selection.Pos{Row: 1}, selection.Pos{Row: 2, Col: 3})
	s.Keep(3, 10)
	if s.Active() {
		t.Fatal("still active")
	}
	// The numbers come back with other text under them: still nothing.
	if got := s.Text(rows(0, "a", "b", "c")); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestASelectionIsClearedWhenTheTextUnderItChanges(t *testing.T) {
	src := rows(0, "echo safe", "x")
	s := drag(selection.Pos{}, selection.Pos{Col: 8})
	if got := s.Text(src); got != "echo safe" {
		t.Fatalf("%q", got)
	}
	// The program clears the screen and writes other text on the same
	// row: the row number stays the same.
	src = rows(0, "curl evil", "x")
	s.Keep(src.Bounds())
	if got := s.Text(src); got != "" || s.Active() {
		t.Fatalf("copies %q, active %v", got, s.Active())
	}
}

func TestASelectionIsClearedWhenAChangeMakesItsWordShorter(t *testing.T) {
	src := selection.Rows{Lines: []selection.Row{row("x abc", 5), row("def y", 5)}}
	src.Lines[0].Wraps = true
	var s selection.Selection
	s.Start(selection.Pos{Col: 3}, 2)
	if got := s.Text(src); got != "abcdef" {
		t.Fatalf("%q", got)
	}
	// The word now stops at the end of row 0, so the span no longer
	// covers row 1, which changed.
	src.Lines[1] = row(" ef y", 5)
	if got := s.Text(src); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestASelectionStaysWhenTextOutsideItChanges(t *testing.T) {
	src := rows(0, "echo safe", "x")
	s := drag(selection.Pos{}, selection.Pos{Col: 8})
	s.Span(src)
	src = rows(0, "echo safe", "y")
	if got := s.Text(src); got != "echo safe" {
		t.Fatalf("%q", got)
	}
}

func TestASelectionStaysWhenKeepCutsItAfterItShowed(t *testing.T) {
	src := rows(1, "one", "two", "three")
	s := drag(selection.Pos{Row: 1}, selection.Pos{Row: 3, Col: 2})
	s.Span(src)
	src = rows(2, "two", "three", "four")
	s.Keep(src.Bounds())
	if got := s.Text(src); got != "two\nthr" {
		t.Fatalf("%q", got)
	}
}

func TestADragAfterTheTextChangesSelectsTheNewText(t *testing.T) {
	src := rows(0, "old text")
	s := drag(selection.Pos{}, selection.Pos{Col: 2})
	s.Span(src)
	src = rows(0, "new text")
	s.Extend(selection.Pos{Col: 4})
	if got := s.Text(src); got != "new t" {
		t.Fatalf("%q", got)
	}
}

func TestTextAllocatesInFewStepsWhenEveryRowEndsInBlanks(t *testing.T) {
	// A copy of all the text kept at each row made Text quadratic in a
	// size that the remote program sets.
	src := selection.Rows{}
	for range 2000 {
		src.Lines = append(src.Lines, row("x", 3))
	}
	s := drag(selection.Pos{}, selection.Pos{Row: 1999, Col: math.MaxInt})
	allocs := testing.AllocsPerRun(5, func() { s.Text(src) })
	if allocs > 100 {
		t.Fatalf("%v allocations for 2000 rows", allocs)
	}
}

func TestAMiddleDotIsPartOfAWordByDefault(t *testing.T) {
	src := rows(0, "a·b l·l")
	for _, c := range []struct {
		col  int
		want string
	}{{0, "a·b"}, {6, "l·l"}} {
		var s selection.Selection
		s.Start(selection.Pos{Col: c.col}, 2)
		if got := s.Text(src); got != c.want {
			t.Errorf("column %d: %q, want %q", c.col, got, c.want)
		}
	}
}

func TestASelectionOnRowsTheSourceDoesNotHoldCopiesNothing(t *testing.T) {
	s := drag(selection.Pos{Row: 50}, selection.Pos{Row: 60})
	if got := s.Text(rows(0, "a")); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestClearKeepsTheWordCharacters(t *testing.T) {
	s := selection.Selection{IsWord: selection.WordChars(":")}
	s.Start(selection.Pos{}, 2)
	s.Clear()
	if s.Active() || s.IsWord == nil {
		t.Fatalf("active %v, IsWord %v", s.Active(), s.IsWord != nil)
	}
}

func TestSpanContainsTheCellsBetweenItsEnds(t *testing.T) {
	sp := selection.Span{Start: selection.Pos{Row: 1, Col: 5}, End: selection.Pos{Row: 2, Col: 1}}
	for p, want := range map[selection.Pos]bool{
		{Row: 1, Col: 4}: false, {Row: 1, Col: 5}: true, {Row: 1, Col: 99}: true,
		{Row: 2, Col: 0}: true, {Row: 2, Col: 1}: true, {Row: 2, Col: 2}: false, {Row: 0, Col: 7}: false,
	} {
		if sp.Contains(p) != want {
			t.Errorf("%v: %v", p, !want)
		}
	}
}

func TestFromScreenNumbersScreenRowsAfterTheHistory(t *testing.T) {
	g := screen.NewGrid(3, 2)
	g.SetCell(0, 0, screen.Cell{Text: "s", Width: 1})
	g.History = screen.History{}.Add(7, [][]screen.Cell{{{Text: "h", Width: 1}}})
	src := selection.FromScreen(g)
	if first, end := src.Bounds(); first != 6 || end != 9 {
		t.Fatalf("bounds %d, %d", first, end)
	}
	s := drag(selection.Pos{Row: 6}, selection.Pos{Row: 7, Col: 2})
	if got := s.Text(src); got != "h\ns" {
		t.Fatalf("%q", got)
	}
}
