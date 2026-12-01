package blink

import (
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

// Settings is GNOME's cursor blink settings.
type Settings struct {
	// Blink is cursor-blink: whether the cursor blinks at all.
	Blink bool
	// Cycle is cursor-blink-time: one whole cycle, on and off.
	Cycle time.Duration
	// Timeout is cursor-blink-timeout: the cursor stops blinking, and
	// stays on, this long after the last key, paste or output.
	Timeout time.Duration
}

// The schema's defaults and ranges (org.gnome.desktop.interface,
// gsettings-desktop-schemas): cursor-blink true, cursor-blink-time 1200
// ms in 100 to 2500, cursor-blink-timeout 10 s, at least 1.
const (
	DefaultCycle   = 1200 * time.Millisecond
	DefaultTimeout = 10 * time.Second
	minCycle       = 100 * time.Millisecond
	maxCycle       = 2500 * time.Millisecond
	minTimeout     = time.Second
)

// Default is GNOME's default settings, for when the window cannot read
// them.
func Default() Settings {
	return Settings{Blink: true, Cycle: DefaultCycle, Timeout: DefaultTimeout}
}

// CycleMillis turns cursor-blink-time into Cycle, held to the schema's
// range: another process gives the value.
func CycleMillis(ms int64) time.Duration {
	return min(max(time.Duration(ms)*time.Millisecond, minCycle), maxCycle)
}

// TimeoutSeconds turns cursor-blink-timeout into Timeout, held to the
// schema's range. The schema allows up to 2^31-1 s, more than a
// time.Duration holds, so a longer value is a timeout of a hundred
// years.
func TimeoutSeconds(s int64) time.Duration {
	const most = 100 * 365 * 24 * time.Hour
	if s > int64(most/time.Second) {
		return most
	}
	return max(time.Duration(s)*time.Second, minTimeout)
}

// Blinks says whether a cursor of this DECSCUSR shape blinks with these
// settings: an even shape other than 0 is steady, and nothing blinks
// while the desktop's setting is off (doc.go).
func Blinks(shape screen.CursorShape, s Settings) bool {
	if !s.Blink {
		return false
	}
	return shape == 0 || shape%2 == 1
}

// Cursor is one cursor's blink cycle. The zero Cursor has never been
// reset, so it does not blink until a Reset.
type Cursor struct {
	since time.Time
}

// Reset starts the cycle again at now, with the cursor on: a key, a
// paste, new output, or the window's focus.
func (c *Cursor) Reset(now time.Time) { c.since = now }

// At says whether the cursor shows at now, and the next time that
// changes, or the zero time when it does not change again until a Reset.
// blinking says whether it blinks at all: the window has the focus and
// Blinks is true. The first half of each cycle is on and the second off
// [D]; at the timeout the cursor comes on and stays on.
func (c *Cursor) At(now time.Time, s Settings, blinking bool) (on bool, next time.Time) {
	if !blinking || c.since.IsZero() || s.Cycle <= 0 {
		return true, time.Time{}
	}
	elapsed := max(now.Sub(c.since), 0)
	if elapsed >= s.Timeout {
		return true, time.Time{}
	}
	half := s.Cycle / 2
	phase := elapsed / half
	on = phase%2 == 0
	next = c.since.Add((phase + 1) * half)
	end := c.since.Add(s.Timeout)
	if next.Before(end) {
		return on, next
	}
	if on {
		// It would go off after the timeout, which it does not.
		return true, time.Time{}
	}
	return false, end
}
