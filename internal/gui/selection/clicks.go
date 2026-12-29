package selection

import "time"

// ClickTime is the longest time between two presses of one double-click
// or triple-click. 400 ms is GTK's default gtk-double-click-time
// (GtkSettings documentation). GNOME Terminal uses GTK, and moseygui
// replaces it (G10), so a double-click feels the same in both.
const ClickTime = 400 * time.Millisecond

// Clicks counts the presses of a click series: 1 for a single click, 2
// for a double-click, 3 for a triple-click (terminal.md §3). The toolkit
// gives each press with no count, so the window counts them here.
//
// A press continues the series when it is on the same cell as the press
// before it, and comes at most ClickTime after it. A press after a
// triple-click starts a new series at 1, as in xterm and VTE, so that
// fast clicks cycle through cells, words and lines.
//
// The zero Clicks has no series.
type Clicks struct {
	n   int
	pos Pos
	at  time.Duration
}

// Press records a press on the cell p at the time at, and gives its count.
// at is the toolkit's event time: any clock that only goes forward.
func (c *Clicks) Press(p Pos, at time.Duration) int {
	if c.n > 0 && p == c.pos && at >= c.at && at-c.at <= ClickTime {
		c.n = c.n%3 + 1
	} else {
		c.n = 1
	}
	c.pos, c.at = p, at
	return c.n
}

// Reset ends the series, so that the next press is a single click.
func (c *Clicks) Reset() { *c = Clicks{} }
