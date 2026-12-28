package atspi

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// soft and padded are the two ways a row carries on in the next.
const (
	soft   = screen.WrapSoft
	padded = screen.WrapSoft | screen.WrapPadded
)

// A row that the program's text soft-wrapped joins the next with no line
// feed; a line feed comes only where the line ended [D: Dan, 2026-12-28,
// as VTE].
func TestASoftWrappedRowJoinsTheNextWithNoLineFeed(t *testing.T) {
	s := termScreen([]string{"$ echo abc", "def", "$ "}, 2, 2, 0)
	s.Wraps = []screen.Wrap{soft}
	m, p := termModel(t, s)
	if got := textOf(t, m, p); got != "$ echo abcdef\n$ " {
		t.Errorf("text %q", got)
	}
	if got := get(t, m, p, IfaceText, "CaretOffset"); got != int32(16) {
		t.Errorf("caret %v", got)
	}
}

// A line is one drawn row, as VTE's is, though no line feed is between
// the rows of a wrapped line.
func TestALineIsOneDrawnRowAcrossASoftWrap(t *testing.T) {
	s := termScreen([]string{"$ echo abc", "def", "$ "}, 2, 2, 0)
	s.Wraps = []screen.Wrap{soft}
	m, p := termModel(t, s)
	b := call(t, m, p, IfaceText, "GetStringAtOffset", int32(11), GranularityLine).Body
	if b[0] != "def" || b[1] != int32(10) || b[2] != int32(13) {
		t.Errorf("the second row's line %v", b)
	}
	b = call(t, m, p, IfaceText, "GetTextAtOffset", int32(4), BoundaryLineStart).Body
	if b[0] != "$ echo abc" || b[1] != int32(0) || b[2] != int32(10) {
		t.Errorf("the first row's line %v", b)
	}
	b = call(t, m, p, IfaceText, "GetTextAfterOffset", int32(4), BoundaryLineStart).Body
	if b[0] != "def\n" || b[1] != int32(10) || b[2] != int32(14) {
		t.Errorf("the line after the first %v", b)
	}
	b = call(t, m, p, IfaceText, "GetTextBeforeOffset", int32(11), BoundaryLineStart).Body
	if b[0] != "$ echo abc" {
		t.Errorf("the line before the second %v", b)
	}
}

// A point finds its character on each row of a wrapped line, and each
// row's characters have that row's y.
func TestAPointFindsItsCharacterOnEachRowOfAWrappedLine(t *testing.T) {
	s := termScreen([]string{"$ echo abc", "def", "$ "}, 2, 2, 0)
	s.Wraps = []screen.Wrap{soft}
	m, p := termModel(t, s)
	cases := []struct {
		x, y int32
		want int32
	}{
		{10 + 8*3, 30, 3},         // row 0, column 3
		{10 + 8*9, 31, 9},         // row 0, the last column
		{10 + 8*1, 46, 11},        // row 1, column 1
		{10 + 8*7, 47, 13},        // past row 1's text: its line feed
		{6 + 4 + 8*10 + 2, 31, 9}, // past row 0's last column: its last character
	}
	for _, c := range cases {
		if got := call(t, m, p, IfaceText, "GetOffsetAtPoint", c.x, c.y, CoordWindow).Body[0]; got != c.want {
			t.Errorf("(%d, %d) is offset %v, want %d", c.x, c.y, got, c.want)
		}
	}
	b := call(t, m, p, IfaceText, "GetCharacterExtents", int32(10), CoordWindow).Body
	if b[0] != int32(10) || b[1] != int32(46) {
		t.Errorf("the second row's first character is at %v", b)
	}
	b = call(t, m, p, IfaceText, "GetCharacterExtents", int32(9), CoordWindow).Body
	if b[0] != int32(10+8*9) || b[1] != int32(30) {
		t.Errorf("the first row's last character is at %v", b)
	}
}

// A soft-wrapped row keeps its blanks, as the program wrote them; a
// padded row drops its last cell, the padding a wide character left
// when it did not fit.
func TestASoftWrappedRowKeepsItsBlanksAndDropsItsPadding(t *testing.T) {
	s := termScreen([]string{"ab", "cd"}, 2, 1, 0)
	s.Wraps = []screen.Wrap{soft}
	m, p := termModel(t, s)
	if got := textOf(t, m, p); got != "ab        cd" {
		t.Errorf("text %q", got)
	}
	s = termScreen([]string{"abcdefghi", "漢x"}, 2, 1, 0)
	s.Wraps = []screen.Wrap{padded}
	m, p = termModel(t, s)
	if got := textOf(t, m, p); got != "abcdefghi漢x" {
		t.Errorf("text %q", got)
	}
	if got := call(t, m, p, IfaceText, "GetOffsetAtPoint", int32(10+8*9+1), int32(31), CoordWindow).Body[0]; got != int32(8) {
		t.Errorf("the padding cell is offset %v, want the row's last character", got)
	}
	// A padded row whose last cell is not blank keeps it: only padding
	// goes.
	s = termScreen([]string{"abcdefghij", "k"}, 1, 1, 0)
	s.Wraps = []screen.Wrap{padded}
	m, p = termModel(t, s)
	if got := textOf(t, m, p); got != "abcdefghijk" {
		t.Errorf("text %q", got)
	}
}

// A wrap at the last row that shows has no row to join; a first row that
// carries on a line from above the view is not special.
func TestTheViewsEdgesAreNotSpecial(t *testing.T) {
	s := termScreen([]string{"abc", "0123456789"}, 0, 0, 0)
	s.Wraps = []screen.Wrap{0, soft}
	m, p := termModel(t, s)
	if got := textOf(t, m, p); got != "abc\n0123456789" {
		t.Errorf("a wrap at the last row: %q", got)
	}
	s = termScreen([]string{"xyz", "$ "}, 2, 1, 5)
	m, p = termModel(t, s)
	if got := textOf(t, m, p); got != "xyz\n$ " {
		t.Errorf("a first row that carries on: %q", got)
	}
}

// Rows that scroll off are deleted by the row, a wrapped row too, so only
// the new output is inserted.
func TestAWrappedRowThatScrollsOffIsDeletedByTheRow(t *testing.T) {
	old := termScreen([]string{"0123456789", "ab", "c"}, 1, 2, 0)
	old.Wraps = []screen.Wrap{soft}
	m, p := termModel(t, old)
	now := termScreen([]string{"ab", "c", "d"}, 1, 2, 1)
	es := eventsAfter(m, p, now)
	if got := replay(t, []rune("0123456789ab\nc"), es); got != "ab\nc\nd" {
		t.Fatalf("the events give %q", got)
	}
	want := []Event{
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "delete", Detail1: 0, Detail2: 10, Data: "0123456789"},
		{Path: p, Interface: EventObject, Member: "TextChanged", Detail: "insert", Detail1: 4, Detail2: 2, Data: "\nd"},
	}
	if got := es[:min(len(es), 2)]; !slices.Equal(got, want) {
		t.Errorf("events %+v, want %+v", es, want)
	}
}
