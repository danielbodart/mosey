package bell

import "time"

// Counter is one session's count of bells. The zero value has seen no
// grid.
type Counter struct {
	n    uint64
	seen bool
}

// Rang looks at a new grid's Bell, n. It says whether the grid rings a
// new bell that shows: the count rose since the last grid, and the
// session is the one that shows. It always records n.
func (c *Counter) Rang(n uint64, shown bool) bool {
	rose := c.seen && n > c.n
	c.n, c.seen = n, true
	return rose && shown
}

// FlashTime is how long a flash lasts: long enough to see, short enough
// not to hide the title for long [D]. It is the built-in theme's
// bar.bell-time; the theme gives the time that draws (B15), which is
// less than MinGap.
const FlashTime = 150 * time.Millisecond

// MinGap is the least time from one flash's start to the next one's: at
// most two flashes a second, however many bells come [D].
const MinGap = 500 * time.Millisecond

// Flash is the title bar's flash. The zero value is not flashing.
type Flash struct {
	start time.Time
	rung  bool
}

// Ring is a bell at now. It says whether a flash starts: none does
// within MinGap of the last one's start.
func (f *Flash) Ring(now time.Time) bool {
	if f.rung && now.Sub(f.start) < MinGap {
		return false
	}
	f.start, f.rung = now, true
	return true
}

// At says whether the bar flashes at now, for a flash that lasts
// length, and when that changes next: the flash's end, or the zero time
// when nothing changes.
func (f *Flash) At(now time.Time, length time.Duration) (on bool, next time.Time) {
	if !f.rung {
		return false, time.Time{}
	}
	end := f.start.Add(length)
	if now.Before(end) && !now.Before(f.start) {
		return true, end
	}
	return false, time.Time{}
}
