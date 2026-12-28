package screen_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/screentest"
)

// WRAP (0xED) lists the soft-wrapped rows: a count, then for each the
// rows skipped since the one before, times two, plus 1 when it is padded
// (docs/spec/screen.md §5.6). Rows 1 and 2 wrap, and row 2 is padded:
// 2 rows, 1 skipped (2), none skipped and padded (1).
func TestTheScreensWrapsAreAListOfTheWrappedRows(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Wraps = []screen.Wrap{0, screen.WrapSoft, screen.WrapSoft | screen.WrapPadded}
	want := []byte{0xed, 0x03, 0x02, 0x02, 0x01}
	if d := roundTrip(t, from, to); !bytes.Equal(d, want) {
		t.Fatalf("the wraps are % x, want % x", d, want)
	}
	// All hard ends again: both fields are left out (versioning.md §8.2
	// rule 9).
	if d := roundTrip(t, to, from); !bytes.Equal(d, []byte{0xed, 0x00}) {
		t.Fatalf("clearing the wraps is % x", d)
	}
	// A field of 0 at the end is accepted too, and reads as absent.
	g := to.Clone()
	if err := g.Apply([]byte{0xed, 0x02, 0x00, 0x00}); err != nil || !g.Equal(from) {
		t.Fatalf("WRAP with a count of 0 and a history of 0: %v, %v", err, g.Wraps)
	}
	g = from.Clone()
	if err := g.Apply([]byte{0xed, 0x04, 0x02, 0x02, 0x01, 0x00}); err != nil || !g.Equal(to) {
		t.Fatalf("WRAP with a history field of 0: %v, %v", err, g.Wraps)
	}
}

// Each row's wrap moves with the row: a scroll costs no WRAP, and a row
// that a move leaves blank ends hard.
func TestAWrapMovesWithItsRow(t *testing.T) {
	from := base80x24()
	for y := range 24 {
		ascii(from, 0, y, fmt.Sprintf("row %d", y), screen.Style{})
	}
	from.Wraps = []screen.Wrap{4: screen.WrapSoft, 23: screen.WrapSoft}
	to := from.Clone()
	screentest.Scroll(to, 2)
	d := roundTrip(t, from, to)
	if !bytes.HasPrefix(d, []byte{0x43, 0x02}) || bytes.Contains(d, []byte{0xed}) {
		t.Fatalf("a scroll is % x", d)
	}
	if to.Wrap(2) != screen.WrapSoft || to.Wrap(21) != screen.WrapSoft || to.Wrap(23) != 0 {
		t.Fatalf("after the scroll: %v", to.Wraps)
	}
}

// A receiver from before WRAP skips it, as any unknown op that may be
// ignored, and has the same screen but for the wraps.
func TestAReceiverFromBeforeWrapDrawsTheSameScreen(t *testing.T) {
	from := base80x24()
	ascii(from, 0, 0, "hello", screen.Style{})
	to := from.Clone()
	ascii(to, 0, 1, "world", screen.Style{})
	to.Wraps = []screen.Wrap{screen.WrapSoft}
	d := roundTrip(t, from, to)
	i := bytes.Index(d, []byte{0xed})
	if i < 0 {
		t.Fatalf("no WRAP in % x", d)
	}
	// An older decoder knows no 0xED: an unknown opcode in the range
	// that may be ignored. 0xFD stands for it here.
	old := bytes.Clone(d)
	old[i] = 0xfd
	g := from.Clone()
	if err := g.Apply(old); err != nil {
		t.Fatalf("an unknown WRAP was refused: %v", err)
	}
	want := to.Clone()
	want.Wraps = nil
	if !g.Equal(want) {
		t.Fatal("an unknown WRAP changed what a receiver draws")
	}
}

// A line that HROW sends ends as its base row did, so a wrapped line that
// scrolls off costs no WRAP. A line that HLINE writes has its wrap in
// WRAP's second field, which counts HLINE's lines only; the screen's
// field goes too, in full, even when it did not change.
func TestAHistoryLineEndsAsItsBaseRowOrAsWrapSays(t *testing.T) {
	from := base80x24()
	ascii(from, 0, 0, "a long command that wr", screen.Style{})
	ascii(from, 0, 1, "aps", screen.Style{})
	from.Wraps = []screen.Wrap{screen.WrapSoft}
	from.Cursor.Y = 1
	to := from.Clone()
	screentest.ScrollIntoHistory(to, 1)
	d := roundTrip(t, from, to)
	if !bytes.HasSuffix(d, []byte{0x60, 0x00, 0x62, 0x00}) || bytes.Contains(d, []byte{0xed}) {
		t.Fatalf("a wrapped line that scrolled off is % x", d)
	}
	if to.History.Wrap(0) != screen.WrapSoft || to.Wrap(0) != 0 {
		t.Fatalf("the line ends %v, the screen %v", to.History.Wrap(0), to.Wraps)
	}

	from = base80x24()
	from.Wraps = []screen.Wrap{screen.WrapSoft}
	from.History = from.History.Add(10, lines(0, 10, 40))
	to = from.Clone()
	to.History = to.History.AddWrapped(13, lines(10, 3, 40), []screen.Wrap{0, screen.WrapSoft | screen.WrapPadded})
	d = roundTrip(t, from, to)
	// The screen: 1 row, row 0. The history: 1 line, 1 skipped, padded.
	if !bytes.HasPrefix(d, []byte{0xed, 0x04, 0x01, 0x00, 0x01, 0x03}) {
		t.Fatalf("WRAP is not the screen's then the history's: % x", d)
	}
	if got := to.History.Wrap(len(to.History.Lines) - 2); got != screen.WrapSoft|screen.WrapPadded {
		t.Fatalf("line 11 ends %v", got)
	}
	// From version 0 the whole window goes, with its wraps.
	roundTrip(t, screen.NewGrid(0, 0), to)
	// The window drops its oldest lines with their wraps.
	h := to.History.AddWrapped(13+screen.HistoryLines-2, lines(0, screen.HistoryLines-2, 20), nil)
	if len(h.Lines) != screen.HistoryLines || h.Wrap(0) != screen.WrapSoft|screen.WrapPadded || h.Wrap(1) != 0 {
		t.Fatalf("after the window moved: %d lines, wraps %v", len(h.Lines), h.Wraps[:min(len(h.Wraps), 3)])
	}
}

// A base row that is the same line but ends another way is not sent as
// HROW: HLINE writes it, and WRAP says how it ends.
func TestALineThatEndsUnlikeItsBaseRowIsWrittenAgain(t *testing.T) {
	from := base80x24()
	ascii(from, 0, 0, "same", screen.Style{})
	to := from.Clone()
	to.History = to.History.AddWrapped(1, [][]screen.Cell{screentest.Unlinked(from.Row(0))}, []screen.Wrap{screen.WrapSoft})
	d := roundTrip(t, from, to)
	if bytes.Contains(d, []byte{0x62}) || !bytes.Contains(d, []byte("same")) {
		t.Fatalf("% x", d)
	}
}

// A resize keeps the wraps of the rows that stay, and a diff that
// shrinks the screen needs no WRAP for the rows that went.
func TestAResizeKeepsTheWrapsOfTheRowsThatStay(t *testing.T) {
	from := base80x24()
	from.Wraps = []screen.Wrap{screen.WrapSoft, 0, 0, 0, 0, 0, 0, 0, 0, 0, screen.WrapSoft}
	to := from.Clone()
	to.Resize(80, 10)
	if len(to.Wraps) != 10 || to.Wrap(0) != screen.WrapSoft || to.Wrap(10) != 0 {
		t.Fatalf("after the resize: %v", to.Wraps)
	}
	if d := roundTrip(t, from, to); bytes.Contains(d, []byte{0xed}) {
		t.Fatalf("a WRAP for rows that went: % x", d)
	}
}

func TestEachWrapRuleRefusesWhatBreaksIt(t *testing.T) {
	refused(t, "a row past the screen", []byte{0xed, 0x02, 0x01, 0x30})
	refused(t, "a second row past the screen", []byte{0xed, 0x03, 0x02, 0x2c, 0x02})
	refused(t, "more rows than the screen", cat([]byte{0xed, 0x1a}, uv(25), make([]byte, 25)))
	refused(t, "a truncated list", []byte{0xed, 0x02, 0x02, 0x00})
	refused(t, "a varint not minimal", []byte{0xed, 0x03, 0x01, 0x80, 0x00})
	refused(t, "history wraps with no HIST", []byte{0xed, 0x03, 0x00, 0x01, 0x00})
	refused(t, "history wraps for an HROW line", cat([]byte{0xed, 0x03, 0x00, 0x01, 0x00}, []byte{0x60, 0x00, 0x62, 0x00}))
	refused(t, "a second WRAP", []byte{0xed, 0x00, 0xed, 0x00})
	refused(t, "WRAP after HIST", []byte{0x60, 0x00, 0x62, 0x00, 0xed, 0x00})
}

func TestAGridWithAWrapOutsideItsRowsIsInvalid(t *testing.T) {
	g := screen.NewGrid(4, 2)
	g.Wraps = []screen.Wrap{0, 0, screen.WrapSoft}
	if g.Valid() == nil {
		t.Error("a wrap past the last row is valid")
	}
	g.Wraps = []screen.Wrap{screen.WrapPadded}
	if g.Valid() == nil {
		t.Error("a padded row that does not wrap is valid")
	}
	g.Wraps = []screen.Wrap{screen.WrapSoft, 0, 0, 0}
	if err := g.Valid(); err != nil {
		t.Errorf("hard ends past the rows: %v", err)
	}
}
