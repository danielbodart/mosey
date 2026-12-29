package emu_test

import (
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// A row that autowrap carried on is soft-wrapped; a row that the program
// ended with a line feed ends hard, even when it is full
// (docs/spec/screen.md §6.2). The screen reader joins only the first
// (accessibility.md §4.1).
func TestARowThatAutowrapCarriedOnIsSoftWrapped(t *testing.T) {
	e := newEmu(t, 5, 4)
	e.Write([]byte("abcdefg\r\nhijkl\r\nm"))
	g := snapshot(t, e)
	if g.Wrap(0) != screen.WrapSoft {
		t.Errorf("row 0 ends %v, want a soft wrap", g.Wrap(0))
	}
	for y := 1; y < 4; y++ {
		if g.Wrap(y) != 0 {
			t.Errorf("row %d ends %v, want a hard end", y, g.Wrap(y))
		}
	}
}

// A wide character that does not fit in the last column goes to the next
// row, and the column it left is padding.
func TestAWideCharacterThatDidNotFitPadsItsRow(t *testing.T) {
	e := newEmu(t, 5, 3)
	e.Write([]byte("abcd漢"))
	g := snapshot(t, e)
	if g.Wrap(0) != screen.WrapSoft|screen.WrapPadded {
		t.Fatalf("row 0 ends %v, want soft and padded", g.Wrap(0))
	}
	if c := g.Cell(4, 0); c.Text != "" || c.Width != 1 {
		t.Errorf("the padding cell is %+v", c)
	}
	if c := g.Cell(0, 1); c.Text != "漢" {
		t.Errorf("the wide character is not on row 1: %+v", c)
	}
}

// A wrapped line that scrolls off keeps its wrap in the history, and the
// history's newest line carries on in the screen's first row.
func TestAWrappedLineKeepsItsWrapInTheHistory(t *testing.T) {
	e := newEmu(t, 5, 2)
	e.Write([]byte("one\r\nabcdefgh\r\nx"))
	g := snapshot(t, e)
	if got := historyText(g.History); len(got) != 2 || got[0] != "one" || got[1] != "abcde" {
		t.Fatalf("history %q", got)
	}
	if g.History.Wrap(0) != 0 || g.History.Wrap(1) != screen.WrapSoft {
		t.Errorf("the history's wraps are %v", g.History.Wraps)
	}
	if g.Wrap(0) != 0 {
		t.Errorf("row 0 (fgh) ends %v", g.Wrap(0))
	}
	// The newest history line carries on in row 0, which carries on in
	// row 1.
	e.Write([]byte("\r\n0123456789ab"))
	g = snapshot(t, e)
	if n := len(g.History.Lines); g.History.Wrap(n-1) != screen.WrapSoft || lineText(g.History.Lines[n-1]) != "01234" {
		t.Errorf("the newest line %q ends %v", lineText(g.History.Lines[n-1]), g.History.Wrap(n-1))
	}
	if g.Wrap(0) != screen.WrapSoft || g.Wrap(1) != 0 {
		t.Errorf("the screen's wraps are %v", g.Wraps)
	}
}
