package scrollback

import (
	"math"
	"time"
)

// moseygui scrolls its history as GNOME Console does (terminal.md §2).
// Console is VTE in a GTK 4 scrolled window that scrolls in pixels. The
// constants below are reference measurements [M] of GTK 4.25 (the GNOME
// Console 51 that Dan compared with): read from its sources for their
// behaviour, not copied.
const (
	// FingerFactor is the pixels that one unit of a touchpad's scroll
	// moves the view [M]: gtk/gtkscrolledwindow.c, MAGIC_SCROLL_FACTOR,
	// applied to every scroll that is not in wheel notches.
	FingerFactor = 2.5
	// notchPower is the power of the page height that one wheel notch
	// moves the view [M]: gtk/gtkscrolledwindow.c,
	// get_wheel_detent_scroll_step, page_size^(2/3). A tall window
	// moves more rows a notch, but a smaller part of the page.
	notchPower = 2.0 / 3
	// flickWindow is how far back the speed of a flick is measured from
	// the moment the fingers leave [M]: gtk/gtkeventcontrollerscroll.c,
	// SCROLL_CAPTURE_THRESHOLD_MS. A pause before the lift gives a slow
	// glide or none.
	flickWindow = 150 * time.Millisecond
	// friction is the glide's exponential deceleration, per second [M]:
	// gtk/gtkscrolledwindow.c, DECELERATION_FRICTION, used by
	// gtk/gtkkineticscrolling.c. A glide at speed v0 travels v0/friction.
	friction = 4
	// minSpeed is the speed, in pixels per second, below which a glide
	// ends [M]: gtk/gtkkineticscrolling.c, gtk_kinetic_scrolling_tick.
	minSpeed = 0.1
	// stopDistance is how far, in pixels, a glide may still have to go
	// when it ends [D]. The view is drawn at whole pixels and the glide
	// ends on the whole pixel nearest its limit, so the last half pixel
	// changes at most one pixel of the drawing. GTK's minSpeed alone
	// leaves a tail of about 0.7 s of frames that move less than that
	// [derived: ln(0.5·friction/minSpeed)/friction].
	stopDistance = 0.5
	// A new flick in the same direction keeps part of the speed of the
	// glide it halted [M]: gtk/gtkscrolledwindow.c,
	// gtk_scrolled_window_accumulate_velocity and its
	// VELOCITY_ACCUMULATION_FLOOR, _CEIL and _MAX. A flick slower than
	// accumulateFloor of the old speed keeps none; at the old speed it
	// keeps all of it; the part kept is at most accumulateMax times the
	// old speed. So repeated flicks go faster and faster through a long
	// history.
	accumulateFloor = 0.33
	accumulateCeil  = 1.0
	accumulateMax   = 6.0
	// maxFlickSamples bounds the samples a Flick keeps [D]. A touchpad
	// sends about one event a frame, so 150 ms holds a few dozen. The
	// bound holds if the times are not what they should be.
	maxFlickSamples = 1024
)

// NotchPixels is the distance one wheel notch moves the view, in pixels,
// for a page pagePx pixels high on a display of scale pixels per point
// (terminal.md §2). GTK takes the power of the page height in points, so the
// distance on the screen is the same at any scale.
func NotchPixels(pagePx, scale float64) float64 {
	if !(pagePx > 0) || !(scale > 0) || math.IsInf(pagePx, 0) || math.IsInf(scale, 0) {
		return 0
	}
	return math.Pow(pagePx/scale, notchPower) * scale
}

// Flick measures the speed of the fingers on a touchpad, as GTK does: the
// sum of the distances of the last flickWindow, over the time they took.
// The zero Flick is empty and ready to use.
type Flick struct {
	samples []flickSample
}

type flickSample struct {
	d  float64
	at time.Duration
}

// Add adds a distance d that the fingers moved at time at, the toolkit's
// time of the event.
func (f *Flick) Add(d float64, at time.Duration) {
	if math.IsNaN(d) || math.IsInf(d, 0) {
		return
	}
	i := 0
	for i < len(f.samples) && (f.samples[i].at < at-flickWindow || len(f.samples)-i >= maxFlickSamples) {
		i++
	}
	f.samples = append(f.samples[i:], flickSample{d, at})
}

// Speed is the speed of the fingers when they left at time at, in the
// unit of the distances per second, and empties the Flick. It is 0 for
// samples that span no time.
func (f *Flick) Speed(at time.Duration) float64 {
	// GTK counts the stop as a sample of no distance: a pause before
	// the lift ages the samples out of the window.
	f.Add(0, at)
	defer f.Reset()
	first, last := f.samples[0].at, f.samples[len(f.samples)-1].at
	if last <= first {
		return 0
	}
	var sum float64
	for _, s := range f.samples {
		sum += s.d
	}
	return sum / (last - first).Seconds()
}

// Reset empties the Flick.
func (f *Flick) Reset() { f.samples = f.samples[:0] }

// glide is a kinetic scroll: the view moves at a speed that decays by
// friction, as GTK's kinetic scrolling does.
type glide struct {
	// on is set while the view moves. kept is set for a glide that a
	// new scroll halted: its speed counts for the next flick.
	on, kept bool
	// start is when it started, from the pixels above the bottom where
	// it started, v its speed then in pixels per second, up for v > 0,
	// and rowH the height of a row in pixels.
	start   time.Time
	from, v float64
	rowH    float64
	// frames counts the Ticks of the glide, for the harness.
	frames int
}

// speed is the glide's speed at now: 0 once it is below minSpeed.
func (g glide) speed(now time.Time) float64 {
	t := max(now.Sub(g.start).Seconds(), 0)
	v := g.v * math.Exp(-friction*t)
	if math.Abs(v) < minSpeed {
		return 0
	}
	return v
}

// accumulate is the speed of a new flick at v that halted a glide whose
// speed is last now, as GTK adds them.
func accumulate(v, last float64) float64 {
	if last == 0 || (v >= 0) != (last >= 0) || math.Abs(v) < math.Abs(last)*accumulateFloor {
		return v
	}
	lo, hi := last*accumulateFloor, last*accumulateCeil
	return v + last*min((v-lo)/(hi-lo), accumulateMax)
}

// validHeight says that a row height in pixels can measure the view.
func validHeight(rowH float64) bool { return rowH > 0 && !math.IsInf(rowH, 0) }

// pixels is how far the view is above the bottom, in pixels for rows
// rowH pixels high.
func (s *Scrollback) pixels(rowH float64) float64 {
	return (float64(s.offset) + s.frac) * rowH
}

// setPixels puts the view p pixels above the bottom. It stops at the
// ends of the history, and is false when it stopped there.
func (s *Scrollback) setPixels(p, rowH float64) bool {
	// Rounding errors must not leave the view a hair above the bottom
	// after a notch up and a notch down: it would then stay where it is
	// on new output (Add). A 1024th of a pixel never shows.
	p = math.Round(p*1024) / 1024
	top := float64(len(s.rows)) * rowH
	inside := true
	switch {
	case !(p > 0): // also NaN
		p, inside = 0, p == 0
	case p >= top:
		p, inside = top, p == top
	}
	rows := math.Floor(p / rowH)
	s.offset, s.frac = int(rows), p/rowH-rows
	s.clamp()
	return inside
}

// ScrollPixels moves the view d pixels, for rows rowH pixels high: up
// into the history for d > 0, and down towards the screen for d < 0. It
// stops at either end. A scroll halts a glide, as in GTK, and the next
// flick keeps part of its speed.
func (s *Scrollback) ScrollPixels(d, rowH float64) {
	if !validHeight(rowH) || math.IsNaN(d) {
		return
	}
	s.halt()
	s.setPixels(s.pixels(rowH)+d, rowH)
}

// halt stops the glide, and keeps it for the next flick.
func (s *Scrollback) halt() {
	if s.glide.on {
		s.glide.on, s.glide.kept = false, true
	}
}

// Glide starts a glide at v pixels per second, up for v > 0, at now, for
// rows rowH pixels high, when the fingers leave the touchpad. A glide
// that a scroll halted adds to v if it goes the same way. Tick moves the
// view along it.
func (s *Scrollback) Glide(v float64, now time.Time, rowH float64) {
	if !validHeight(rowH) || math.IsNaN(v) || math.IsInf(v, 0) {
		s.glide = glide{}
		return
	}
	if s.glide.on || s.glide.kept {
		v = accumulate(v, s.glide.speed(now))
	}
	s.glide = glide{}
	if v == 0 {
		return
	}
	s.glide = glide{on: true, start: now, from: s.pixels(rowH), v: v, rowH: rowH}
}

// Tick moves the view to where the glide is at now: v/friction·(1 −
// e^(−friction·t)) from where it started. It is true while the glide goes
// on, and the window then draws again. A glide ends when its speed falls
// below minSpeed, and the view then rests on the whole pixel nearest to
// the glide's limit, so where it ends does not depend on when the frames
// came. It also ends when less than stopDistance of it is left. It ends at either end of the history, and when the height of a
// row is no longer rowH (a zoom).
func (s *Scrollback) Tick(now time.Time, rowH float64) bool {
	g := &s.glide
	if !g.on {
		return false
	}
	if rowH != g.rowH {
		*g = glide{}
		return false
	}
	g.frames++
	t := max(now.Sub(g.start).Seconds(), 0)
	e := math.Exp(-friction * t)
	p := g.from + g.v/friction*(1-e)
	done := math.Abs(g.v*e) < minSpeed || math.Abs(g.v*e/friction) < stopDistance
	if done {
		p = math.Round(g.from + g.v/friction)
	}
	if !s.setPixels(p, rowH) || done {
		g.on = false
		return false
	}
	return true
}

// Gliding says whether a glide moves the view.
func (s *Scrollback) Gliding() bool { return s.glide.on }

// GlideFrames is the number of Ticks of the last glide.
func (s *Scrollback) GlideFrames() int { return s.glide.frames }

// StopGlide stops a glide, and forgets it: the next flick starts from
// its own speed. A press, a move of the pointer, a key or the alternate
// screen stops a glide so.
func (s *Scrollback) StopGlide() { s.glide = glide{} }

// Sub is how far the view is above row Top(), in whole pixels for rows
// rowH pixels high: the rows show sub pixels lower, and the bottom sub
// pixels of row Top()−1 show above them. It is less than rowH.
func (s *Scrollback) Sub(rowH int) int {
	if rowH <= 0 {
		return 0
	}
	return min(int(math.Round(s.frac*float64(rowH))), rowH-1)
}

// RowAt is the number of the row at pixel y of a view of rows rows,
// each rowH pixels high, counted from the top of the view. A y above or
// below the view gives the row at that edge.
func (s *Scrollback) RowAt(y float32, rowH, rows int) uint64 {
	if rowH <= 0 || rows < 1 {
		return s.Top()
	}
	sub := s.Sub(rowH)
	lo := 0
	if sub > 0 {
		// Row Top()−1 shows above: frac > 0, so the view is below
		// the top of the history and that row is held.
		lo = -1
	}
	i := math.Floor((float64(y) - float64(sub)) / float64(rowH))
	switch {
	case !(i >= float64(lo)): // also NaN
		i = float64(lo)
	case i > float64(rows-1):
		i = float64(rows - 1)
	}
	if i < 0 {
		return s.Top() - 1
	}
	return s.Top() + uint64(i)
}
