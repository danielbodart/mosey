package mouse

import "math"

// MaxSteps is the most steps that one event gives. A fast touchpad fling
// can give a very large distance. More than a screen of steps at once
// helps nobody, and the bound keeps the count far from an int's limit.
// [D] 1000 lines is more than any screen.
const MaxSteps = 1000

// Wheel turns wheel distances into whole steps (terminal.md §2: "Gio gives the
// wheel as a distance, so moseygui turns it into steps"). The part of a
// distance that is less than a step carries over to the next event, so
// a slow touchpad still scrolls, and many small events give the same
// steps as one large one. A move in the other direction uses up the
// remainder first.
//
// Use one Wheel for each axis. The zero Wheel has no remainder.
type Wheel struct {
	rem float64
	// notched says that rem is in notches, not in pixels.
	notched bool
}

// Scroll gives the steps of one scroll event (terminal.md §2). A wheel (notched
// set) gives one step a notch: notches is the toolkit's count of them,
// which a high-resolution wheel can give in parts. Its distance does not
// count, because compositors give a notch different distances: mutter
// sends 10 to a client of wl_seat version 5, and sway 15 [M]. Any other
// scroll is in pixels, px, and gives one step each stepPx pixels. A
// change from one kind to the other clears the remainder, which is in
// the other unit.
func (w *Wheel) Scroll(notched bool, notches, px, stepPx float32) int {
	if notched != w.notched {
		w.rem, w.notched = 0, notched
	}
	if notched {
		return w.Steps(notches, 1)
	}
	return w.Steps(px, stepPx)
}

// Steps adds dist to the remainder and gives the whole steps of size
// step in it, with the sign of the distance. A step that is not a
// positive, finite size, or a distance that is not finite, gives no
// steps and clears the remainder: there is no sensible count for it.
func (w *Wheel) Steps(dist, step float32) int {
	d, s := float64(dist), float64(step)
	if !(s > 0) || math.IsInf(s, 0) || math.IsNaN(d) || math.IsInf(d, 0) {
		w.rem = 0
		return 0
	}
	total := w.rem + d
	// math.Mod is exact and keeps the sign of total, so the remainder is
	// always smaller than one step.
	w.rem = math.Mod(total, s)
	n := math.Round((total - w.rem) / s)
	if n > MaxSteps || n < -MaxSteps {
		w.rem = 0
		return int(math.Copysign(MaxSteps, n))
	}
	return int(n)
}

// Reset clears the remainder. Call it when the steps go somewhere new,
// for example when the program takes or gives back the mouse.
func (w *Wheel) Reset() { w.rem = 0 }
