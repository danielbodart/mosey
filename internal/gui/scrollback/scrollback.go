package scrollback

import (
	"math"

	"github.com/danielbodart/mosey/internal/screen"
)

// The bounds of moseygui's history. Add drops the oldest rows until both
// hold.
const (
	// MaxLines is the most rows the history keeps [D]: ten times the
	// server's window (screen.HistoryLines), so a long build log stays
	// readable. It is also GNOME Terminal's default scrollback, which
	// moseygui replaces on Linux (G13).
	MaxLines = 10 * screen.HistoryLines
	// MaxCells bounds the memory the history holds [derived]: MaxLines
	// rows at 200 columns, as screen.HistoryCells is derived. The remote
	// can fill each cell with a cluster of screen.MaxCluster bytes, so a
	// cell takes up to worstCellBytes and the worst case is about 240 MB.
	MaxCells = MaxLines * 200
)

// worstCellBytes is the most memory one history cell holds [derived]:
// the screen.Cell (56 bytes on 64-bit platforms) and its Text, which is
// a separate string of up to screen.MaxCluster (64) bytes.
const worstCellBytes = 56 + screen.MaxCluster

// Row is one row of the history: a line that scrolled off the remote
// screen, or a marker for lines that never arrived.
type Row struct {
	// Cells is the line, at the width the remote screen had when the line
	// scrolled off. The slice is shared with the screen state, which
	// never writes a history line again: do not write through it.
	Cells []screen.Cell
	// Missed is the number of lines a gap lost, for a marker row, or 0.
	// A marker has no cells: the window draws its own text for it, as
	// the terminal client prints "… N lines not shown"
	// (docs/spec/screen.md §8.7).
	Missed uint64
}

// Scrollback is the history and the view of it. The zero value is empty
// and ready to use. It is not safe for concurrent use.
type Scrollback struct {
	rows  []Row
	cells int
	// dropped counts the rows ever dropped from the front, so that a
	// row's number (Pos.Row) stays the same while older rows go.
	dropped uint64

	// next is the number of the next screen.History line to add, once
	// started is set (docs/spec/screen.md §8.7).
	next    uint64
	started bool

	// offset is how many rows the view is above the bottom: 0 shows the
	// screen, len(rows) shows the oldest row at the top.
	offset int
	// wheel is the part of a wheel distance not yet a whole row.
	wheel float64

	// maxLines and maxCells are MaxLines and MaxCells, or less in tests,
	// so that the drop is reached quickly.
	maxLines, maxCells int
}

// Len is the number of rows held.
func (s *Scrollback) Len() int { return len(s.rows) }

// First is the number of the oldest row held. Row numbers count every row
// ever added, markers included. The screen's row y follows the history,
// as the number First()+Len()+y.
func (s *Scrollback) First() uint64 { return s.dropped }

// Row is the row numbered n, which must be held.
func (s *Scrollback) Row(n uint64) Row { return s.rows[n-s.dropped] }

// Update adds g's new history lines, unless g is on the alternate
// screen. The alternate screen makes no history, and the terminal client
// also waits until the program leaves it (docs/spec/screen.md §8.7).
func (s *Scrollback) Update(g *screen.Grid) int {
	if g.Modes.AltScreen {
		return 0
	}
	return s.Add(g.History)
}

// Add adds the lines of h that it has not added yet, and gives the number
// of rows it added. The rules are the terminal client's
// (docs/spec/screen.md §8.7):
//   - each line once, by number;
//   - for a gap, one marker row with the number of lines lost, then the
//     whole window;
//   - a Next below the next number to add (no honest server sends one)
//     starts again from that Next and adds nothing.
//
// The first time, Add takes the whole window. The terminal client prints
// only one screenful then, because the local terminal may already hold
// the rest from before a resume. A new moseygui window holds nothing.
//
// New rows are new output, so the view goes back to the bottom (§3.2).
func (s *Scrollback) Add(h screen.History) int {
	if uint64(len(h.Lines)) > h.Next {
		// Not a valid History (screen's G9): no line has a number.
		return 0
	}
	if s.started && h.Next < s.next {
		s.next = h.Next
		return 0
	}
	var lines [][]screen.Cell
	var missed uint64
	switch first := h.First(); {
	case !s.started:
		lines = h.Lines
	case first > s.next:
		missed, lines = first-s.next, h.Lines
	default:
		lines = h.Since(s.next)
	}
	s.started, s.next = true, h.Next
	added := len(lines)
	if missed > 0 {
		s.push(Row{Missed: missed})
		added++
	}
	for _, l := range lines {
		s.push(Row{Cells: l})
	}
	if added > 0 {
		s.Bottom()
	}
	return added
}

// push appends r and drops the oldest rows until the bounds hold.
func (s *Scrollback) push(r Row) {
	maxLines, maxCells := s.maxLines, s.maxCells
	if maxLines == 0 {
		maxLines, maxCells = MaxLines, MaxCells
	}
	s.rows = append(s.rows, r)
	s.cells += len(r.Cells)
	drop := 0
	for len(s.rows)-drop > maxLines || s.cells > maxCells {
		s.cells -= len(s.rows[drop].Cells)
		drop++
	}
	if drop == 0 {
		return
	}
	s.dropped += uint64(drop)
	// Clear the dropped rows, so their cells can be freed, and move the
	// rest down once the front is far from the start of the array.
	clear(s.rows[:drop])
	s.rows = s.rows[drop:]
	if cap(s.rows) > 2*maxLines {
		s.rows = append(make([]Row, 0, maxLines+1), s.rows...)
	}
	s.clamp()
}

// Offset is how many rows the view is above the bottom: 0 shows the
// screen, and Len() shows the oldest row at the top.
func (s *Scrollback) Offset() int { return s.offset }

// Bottom puts the view back on the screen.
func (s *Scrollback) Bottom() {
	s.offset, s.wheel = 0, 0
}

// Scroll moves the view n rows: up into the history for n > 0, and down
// towards the screen for n < 0. It stops at either end.
func (s *Scrollback) Scroll(n int) {
	// Compare before adding, so that no n overflows.
	switch {
	case n > len(s.rows)-s.offset:
		s.offset = len(s.rows)
	case n < -s.offset:
		s.offset = 0
	default:
		s.offset += n
	}
}

// Page moves the view one page up (up set) or down: as many rows as the
// window shows, for Shift+Page Up and Shift+Page Down (§3.2).
func (s *Scrollback) Page(up bool, rows int) {
	rows = max(rows, 1)
	if !up {
		rows = -rows
	}
	s.Scroll(rows)
}

// Wheel turns a wheel distance into whole rows and scrolls them. Gio gives
// the wheel as a distance in pixels, positive down (§3.2), so dy is that
// distance and rowHeight the height of a row in the same unit. The part
// that is not a whole row waits for the next event, so slow smooth
// scrolling still moves. It gives the rows the view moved, positive up.
func (s *Scrollback) Wheel(dy, rowHeight float32) int {
	d, h := float64(dy), float64(rowHeight)
	if math.IsNaN(d) || math.IsInf(d, 0) || !(h > 0) || math.IsInf(h, 0) {
		return 0
	}
	if (d < 0) != (s.wheel < 0) {
		// A turn the other way starts afresh.
		s.wheel = 0
	}
	s.wheel += d
	steps := math.Trunc(s.wheel / h)
	s.wheel -= steps * h
	// Bound steps before it becomes an int: no view is longer than
	// MaxLines, so more steps change nothing.
	steps = max(min(steps, MaxLines+1), -MaxLines-1)
	before := s.offset
	s.Scroll(-int(steps))
	moved := s.offset - before
	if moved != -int(steps) || (d < 0 && s.offset == len(s.rows)) || (d > 0 && s.offset == 0) {
		// The view is at the end it moves to: the rest goes nowhere, so
		// do not keep it for later.
		s.wheel = 0
	}
	return moved
}

// Reveal moves the view as little as it can so that row n is in it, for a
// search match. The window shows rows rows; the screen's rows count.
func (s *Scrollback) Reveal(n uint64, rows int) {
	rows = max(rows, 1)
	end := s.dropped + uint64(len(s.rows))
	if n < s.dropped {
		n = s.dropped
	}
	// The view's top is the row numbered end−offset.
	top := end - uint64(s.offset)
	switch {
	case n < top:
		s.offset = int(end - n)
	case n-top >= uint64(rows):
		// Put n on the last row: the top is n−rows+1. Compare without
		// n+1, which wraps for the last row number: Find's "bottom" is
		// Pos{Row: ^uint64(0)}, so a caller can pass it on.
		if n >= end+uint64(rows)-1 {
			s.offset = 0
		} else {
			s.offset = int(end + uint64(rows) - n - 1)
		}
	}
	s.clamp()
}

func (s *Scrollback) clamp() {
	s.offset = max(0, min(s.offset, len(s.rows)))
}
