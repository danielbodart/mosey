package scrollback

import (
	"testing"

	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
)

// A history line keeps how it ended, so a view scrolled back gives the
// screen reader the wrapped lines joined (accessibility.md §4.1), and a
// screen row ends as the screen says.
func TestAScrolledBackViewKeepsHowEachLineEnded(t *testing.T) {
	var s Scrollback
	h := screen.History{}.AddWrapped(3, numbered(0, 3), []screen.Wrap{0, screen.WrapSoft})
	s.Add(h)
	// Only the lines not yet added: line 3, padded.
	s.Add(h.AddWrapped(4, numbered(3, 4), []screen.Wrap{screen.WrapSoft | screen.WrapPadded}))
	want := []screen.Wrap{0, screen.WrapSoft, 0, screen.WrapSoft | screen.WrapPadded}
	for i, w := range want {
		if got := s.Row(uint64(i)).Wrap; got != w {
			t.Errorf("row %d ends %v, want %v", i, got, w)
		}
	}
	g := screen.NewGrid(4, 2)
	g.Wraps = []screen.Wrap{screen.WrapSoft}
	if r, ok := s.Line(g, 4); !ok || r.Wrap != screen.WrapSoft {
		t.Errorf("the screen's first row ends %v", r.Wrap)
	}
	if r, _ := s.Line(g, 5); r.Wrap != 0 {
		t.Errorf("the screen's second row ends %v", r.Wrap)
	}
}

// wrapped is a scrollback that holds the history lines, and a screen of
// cols columns with rows, where each line and row ends as hw and gw say.
func wrapped(t *testing.T, cols int, hist []string, hw []screen.Wrap, rows []string, gw []screen.Wrap) Source {
	t.Helper()
	var s Scrollback
	if len(hist) > 0 {
		var lines [][]screen.Cell
		for _, h := range hist {
			lines = append(lines, line(h))
		}
		s.Add(screen.History{}.AddWrapped(uint64(len(lines)), lines, hw))
	}
	g := screenOf(t, cols, rows...)
	g.Wraps = gw
	return Source{S: &s, G: g}
}

// copied is the text of a drag from one cell to the other.
func copied(src Source, from, to selection.Pos) string {
	var sel selection.Selection
	sel.Start(from, 1)
	sel.Extend(to)
	return sel.Text(src)
}

// A copy across a soft wrap joins the rows into one line, as VTE,
// Konsole, Windows Terminal and iTerm2 do [D: Dan, 2026-12-29]: from the
// history into the screen, and from row to row of the screen.
func TestACopyAcrossASoftWrapHasNoLineBreak(t *testing.T) {
	soft := screen.WrapSoft
	src := wrapped(t, 4, []string{"echo"}, []screen.Wrap{soft}, []string{" hel", "lo"}, []screen.Wrap{soft})
	if got, want := copied(src, selection.Pos{Row: 0}, selection.Pos{Row: 2, Col: 3}), "echo hello"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// A row that the program ended with a line feed keeps the line break,
// even when its text fills the row.
func TestACopyAcrossAHardLineEndKeepsTheLineBreak(t *testing.T) {
	src := wrapped(t, 4, []string{"abcd"}, nil, []string{"efgh", "ij"}, nil)
	if got, want := copied(src, selection.Pos{Row: 0}, selection.Pos{Row: 2, Col: 3}), "abcd\nefgh\nij"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// The spaces at the end of a soft-wrapped row are text that the program
// wrote, so they stay; a hard end loses its trailing blanks.
func TestASoftWrappedRowKeepsItsTrailingSpaces(t *testing.T) {
	src := wrapped(t, 4, nil, nil, []string{"ab  ", "cd  ", "e"}, []screen.Wrap{screen.WrapSoft})
	if got, want := copied(src, selection.Pos{Row: 0}, selection.Pos{Row: 2, Col: 3}), "ab  cd\ne"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// A triple click takes the whole logical line, across each wrap, and
// stops at the hard ends.
func TestATripleClickSelectsTheWholeWrappedLine(t *testing.T) {
	soft := screen.WrapSoft
	src := wrapped(t, 3, []string{"top", "abc"}, []screen.Wrap{0, soft}, []string{"def", "gh", "end"}, []screen.Wrap{soft})
	var sel selection.Selection
	sel.Start(selection.Pos{Row: 3, Col: 1}, 3)
	if got, want := sel.Text(src), "abcdefgh"; got != want {
		t.Errorf("a triple click copied %q, want %q", got, want)
	}
}

// A double click takes a word that a wrap cut in two.
func TestADoubleClickSelectsAWordAcrossASoftWrap(t *testing.T) {
	src := wrapped(t, 4, nil, nil, []string{"a wo", "rd b"}, []screen.Wrap{screen.WrapSoft})
	var sel selection.Selection
	sel.Start(selection.Pos{Row: 1, Col: 0}, 2)
	if got, want := sel.Text(src), "word"; got != want {
		t.Errorf("a double click copied %q, want %q", got, want)
	}
}

// The padding that a wide character left at the end of a row is not
// text: a copy has no blank there.
func TestACopyAcrossAPaddedWrapHasNoBlank(t *testing.T) {
	src := wrapped(t, 3, nil, nil, []string{"ab", ""}, []screen.Wrap{screen.WrapSoft | screen.WrapPadded})
	src.G.SetCell(0, 1, screen.Cell{Text: "漢", Width: 2})
	src.G.SetCell(1, 1, screen.Cell{Width: 0})
	if got, want := copied(src, selection.Pos{Row: 0}, selection.Pos{Row: 1, Col: 2}), "ab漢"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// A line does not run on into a marker, which stands for lines that the
// window never held.
func TestAWrapBeforeAMarkerKeepsTheLineBreak(t *testing.T) {
	var s Scrollback
	s.Add(screen.History{}.AddWrapped(2, numbered(0, 2), []screen.Wrap{0, screen.WrapSoft}))
	s.Add(history(10, numbered(8, 10)))
	src := Source{S: &s}
	if got, want := copied(src, selection.Pos{Row: 1}, selection.Pos{Row: 3, Col: 1}), "L1\n\nL8"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}
