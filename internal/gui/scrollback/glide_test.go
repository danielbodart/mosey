package scrollback

import (
	"math"
	"testing"
	"time"
)

const ms = time.Millisecond

// rowH is the row height of these tests, in pixels.
const rowH = 20

// when is a time t after the glides of these tests start.
func when(t time.Duration) time.Time { return time.Unix(1000, 0).Add(t) }

// held is a Scrollback of n history rows.
func held(n uint64) *Scrollback {
	s := new(Scrollback)
	s.Add(history(n, numbered(0, n)))
	return s
}

// glideTo ticks s at each of the frame times until the glide ends, and
// gives the number of ticks.
func glideTo(t *testing.T, s *Scrollback, frames []time.Duration) int {
	t.Helper()
	n := 0
	for _, f := range frames {
		n++
		if !s.Tick(when(f), rowH) {
			return n
		}
	}
	t.Fatalf("the glide did not end in %d frames", len(frames))
	return n
}

// every is the frame times every step up to 10 s.
func every(step time.Duration) []time.Duration {
	var out []time.Duration
	for f := step; f <= 10*time.Second; f += step {
		out = append(out, f)
	}
	return out
}

func TestANotchMovesThePageHeightToThePowerOfTwoThirds(t *testing.T) {
	// 40 rows of 17 pixels: 680^(2/3) is about 77 pixels.
	if got, want := NotchPixels(680, 1), math.Pow(680, 2.0/3); got != want {
		t.Errorf("a notch on a page of 680 moves %v, want %v", got, want)
	}
	// At scale 2 the same page in points moves the same points.
	if got, want := NotchPixels(1360, 2), 2*math.Pow(680, 2.0/3); math.Abs(got-want) > 1e-9 {
		t.Errorf("a notch at scale 2 moves %v, want %v", got, want)
	}
	for _, c := range [][2]float64{{0, 1}, {680, 0}, {math.NaN(), 1}, {math.Inf(1), 1}, {680, math.Inf(1)}} {
		if got := NotchPixels(c[0], c[1]); got != 0 {
			t.Errorf("NotchPixels(%v, %v) = %v, want 0", c[0], c[1], got)
		}
	}
}

func TestTheViewRestsBetweenRows(t *testing.T) {
	s := held(10)
	s.ScrollPixels(45, rowH)
	if s.Offset() != 2 || s.Frac() != 0.25 || s.Sub(rowH) != 5 {
		t.Errorf("45 pixels up: offset %d+%v, sub %d; want 2+0.25, sub 5", s.Offset(), s.Frac(), s.Sub(rowH))
	}
	s.ScrollPixels(-40, rowH)
	if s.Offset() != 0 || s.Frac() != 0.25 {
		t.Errorf("40 pixels down: offset %d+%v, want 0+0.25", s.Offset(), s.Frac())
	}
}

func TestANotchUpAndANotchDownComeBackToTheBottom(t *testing.T) {
	s := held(100)
	for _, page := range []float64{680, 799, 1201.5} {
		d := NotchPixels(page, 1)
		s.ScrollPixels(d, 17)
		s.ScrollPixels(-d, 17)
		if s.Offset() != 0 || s.Frac() != 0 {
			t.Errorf("a notch up and down on a page of %v: offset %d+%v, want the bottom", page, s.Offset(), s.Frac())
		}
	}
}

func TestPixelScrollsStopAtBothEnds(t *testing.T) {
	s := held(10)
	s.ScrollPixels(1e12, rowH)
	if s.Offset() != 10 || s.Frac() != 0 {
		t.Errorf("far up: offset %d+%v, want 10+0", s.Offset(), s.Frac())
	}
	s.ScrollPixels(-1e12, rowH)
	if s.Offset() != 0 || s.Frac() != 0 {
		t.Errorf("far down: offset %d+%v, want 0+0", s.Offset(), s.Frac())
	}
	for _, c := range [][2]float64{{math.NaN(), rowH}, {10, 0}, {10, -1}, {10, math.Inf(1)}, {10, math.NaN()}} {
		s.ScrollPixels(c[0], c[1])
		if s.Offset() != 0 || s.Frac() != 0 {
			t.Errorf("ScrollPixels(%v, %v) moved the view to %d+%v", c[0], c[1], s.Offset(), s.Frac())
		}
	}
}

func TestAFlicksSpeedIsItsLast150MillisecondsOverTheirTime(t *testing.T) {
	var f Flick
	// 10 pixels every 10 ms for 300 ms, and the stop 10 ms after the
	// last: 1000 pixels a second.
	for i := range 30 {
		f.Add(10, time.Duration(i)*10*ms)
	}
	if got := f.Speed(300 * ms); math.Abs(got-1000) > 1e-9 {
		t.Errorf("a steady flick: %v pixels a second, want 1000", got)
	}
	// The Speed emptied it.
	if got := f.Speed(400 * ms); got != 0 {
		t.Errorf("an empty flick: %v, want 0", got)
	}
}

func TestAPauseBeforeTheLiftSlowsTheFlick(t *testing.T) {
	var f Flick
	for i := range 10 {
		f.Add(10, time.Duration(i)*10*ms)
	}
	// The fingers rest 100 ms, then leave: the window from 40 ms to
	// 190 ms holds the samples at 40..90 ms, 60 pixels, over 150 ms.
	if got := f.Speed(190 * ms); math.Abs(got-400) > 1e-9 {
		t.Errorf("a flick with a pause: %v pixels a second, want 400", got)
	}
	// A longer rest leaves no samples, so no glide.
	for i := range 10 {
		f.Add(10, time.Duration(i)*10*ms)
	}
	if got := f.Speed(time.Second); got != 0 {
		t.Errorf("a flick after a long rest: %v, want 0", got)
	}
}

func TestTheGlidesEndIsTheFormulaWhateverTheFrameTimes(t *testing.T) {
	// From 100 pixels up at 1000 pixels a second: the glide's limit is
	// 100 + 1000/4 = 350 pixels, row 17 and half a row.
	for _, frames := range [][]time.Duration{every(16 * ms), every(7 * ms), every(33 * ms), {time.Second, 2 * time.Second, 5 * time.Second}} {
		s := held(100)
		s.ScrollPixels(100, rowH)
		s.Glide(1000, when(0), rowH)
		n := glideTo(t, s, frames)
		if s.Offset() != 17 || s.Frac() != 0.5 {
			t.Errorf("frames every %v: the glide ended at %d+%v, want 17+0.5", frames[0], s.Offset(), s.Frac())
		}
		if n < 2 || s.GlideFrames() != n || s.Gliding() {
			t.Errorf("frames every %v: %d frames (GlideFrames %d), gliding %v", frames[0], n, s.GlideFrames(), s.Gliding())
		}
	}
}

// The tail that would move the drawing by less than a pixel is not
// drawn: at 1000 pixels a second, half a pixel is left at
// ln(1000/(4·0.5))/4 = 1.554 s, while GTK's 0.1 pixels a second alone
// would go on to ln(1000/0.1)/4 = 2.303 s.
func TestAGlideEndsWhenLessThanHalfAPixelIsLeft(t *testing.T) {
	s := held(100)
	s.Glide(1000, when(0), rowH)
	frames := every(16 * ms)
	n := glideTo(t, s, frames)
	if last := frames[n-1]; last < 1550*ms || last > 1570*ms {
		t.Errorf("the glide ended at %v, want the first frame after 1.554 s", last)
	}
	if got := s.pixels(rowH); got != 250 {
		t.Errorf("the glide ended at %v pixels, want its limit, 250", got)
	}
}

func TestTheGlideFollowsTheExponential(t *testing.T) {
	s := held(1000)
	s.Glide(4000, when(0), rowH)
	s.Tick(when(250*ms), rowH)
	// 4000/4 · (1 − e^−1) = 632.12 pixels.
	want := 1000 * (1 - math.Exp(-1))
	if got := s.pixels(rowH); math.Abs(got-want) > 1e-3 {
		t.Errorf("at 250 ms the glide is at %v pixels, want %v", got, want)
	}
}

func TestAGlideStopsAtTheTopOfTheHistory(t *testing.T) {
	s := held(10)
	s.Glide(10000, when(0), rowH)
	glideTo(t, s, every(16*ms))
	if s.Offset() != 10 || s.Frac() != 0 || s.Gliding() {
		t.Errorf("a glide past the top: offset %d+%v, gliding %v", s.Offset(), s.Frac(), s.Gliding())
	}
}

func TestAGlideStopsAtTheScreen(t *testing.T) {
	s := held(100)
	s.ScrollPixels(5*rowH, rowH)
	s.Glide(-10000, when(0), rowH)
	glideTo(t, s, every(16*ms))
	if s.Offset() != 0 || s.Frac() != 0 || s.Gliding() {
		t.Errorf("a glide past the screen: offset %d+%v, gliding %v", s.Offset(), s.Frac(), s.Gliding())
	}
}

func TestANewFlickTheSameWayAddsTheHaltedGlidesSpeed(t *testing.T) {
	s := held(10000)
	s.Glide(1000, when(0), rowH)
	// The fingers come back at once: the scroll halts the glide at
	// full speed, and a flick as fast doubles it.
	s.ScrollPixels(1, rowH)
	s.Glide(1000, when(0), rowH)
	if got := s.glide.v; got != 2000 {
		t.Errorf("a second flick: %v pixels a second, want 2000", got)
	}
	// A third, 250 ms later: the halted glide is at 2000/e by then.
	s.ScrollPixels(1, rowH)
	s.Glide(1000, when(250*ms), rowH)
	last := 2000 * math.Exp(-1)
	want := 1000 + last*(1000-0.33*last)/(0.67*last)
	if got := s.glide.v; math.Abs(got-want) > 1e-9 {
		t.Errorf("a third flick: %v pixels a second, want %v", got, want)
	}
}

func TestTheSpeedAFlickKeepsIsAtMostSixTimesTheOld(t *testing.T) {
	s := held(10000)
	s.Glide(1000, when(0), rowH)
	s.ScrollPixels(1, rowH)
	s.Glide(100000, when(0), rowH)
	if got := s.glide.v; got != 106000 {
		t.Errorf("a fast flick: %v pixels a second, want 100000 + 6·1000", got)
	}
}

func TestAFlickTheOtherWayOrMuchSlowerKeepsNothing(t *testing.T) {
	for _, v := range []float64{-1000, 300} {
		s := held(10000)
		s.ScrollPixels(5000, rowH)
		s.Glide(1000, when(0), rowH)
		s.ScrollPixels(1, rowH)
		s.Glide(v, when(0), rowH)
		if got := s.glide.v; got != v {
			t.Errorf("a flick at %v after one at 1000: %v pixels a second", v, got)
		}
	}
}

func TestAStoppedGlideAddsNothing(t *testing.T) {
	s := held(10000)
	s.Glide(1000, when(0), rowH)
	s.StopGlide()
	s.Glide(1000, when(0), rowH)
	if got := s.glide.v; got != 1000 {
		t.Errorf("a flick after a stop: %v pixels a second, want 1000", got)
	}
	// Nor does a glide that ended by itself.
	glideTo(t, s, every(16*ms))
	s.Glide(1000, when(20*time.Second), rowH)
	if got := s.glide.v; got != 1000 {
		t.Errorf("a flick after a glide ended: %v pixels a second, want 1000", got)
	}
}

func TestKeysAndSearchJumpsStopAGlide(t *testing.T) {
	for name, stop := range map[string]func(*Scrollback){
		"Bottom": (*Scrollback).Bottom,
		"Page":   func(s *Scrollback) { s.Page(true, 24) },
		"Reveal": func(s *Scrollback) { s.Reveal(50, 24) },
	} {
		s := held(100)
		s.ScrollPixels(15, rowH)
		s.Glide(1000, when(0), rowH)
		stop(s)
		if s.Gliding() || s.Tick(when(time.Second), rowH) || s.Frac() != 0 {
			t.Errorf("%s: gliding %v, part of a row %v", name, s.Gliding(), s.Frac())
		}
	}
}

func TestAZoomStopsAGlide(t *testing.T) {
	s := held(100)
	s.Glide(1000, when(0), rowH)
	if s.Tick(when(16*ms), rowH+2) || s.Gliding() {
		t.Error("the glide went on at a new row height")
	}
}

func TestNewOutputDuringAGlideKeepsItOnTheSameRows(t *testing.T) {
	s := held(100)
	s.ScrollPixels(100, rowH)
	s.Glide(1000, when(0), rowH)
	s.Tick(when(100*ms), rowH)
	s.Add(history(103, numbered(0, 103)))
	glideTo(t, s, every(16*ms))
	// The limit is 350 pixels, and 3 rows came: 410 pixels.
	if s.Offset() != 20 || s.Frac() != 0.5 {
		t.Errorf("the glide ended at %d+%v, want 20+0.5", s.Offset(), s.Frac())
	}
}

func TestRowAtCountsThePartRowAboveTheView(t *testing.T) {
	s := held(100)
	s.ScrollPixels(2*rowH+5, rowH)
	// The top is row 98, 5 pixels down; row 97's last 5 pixels show.
	top := s.Top()
	for _, c := range []struct {
		y    float32
		want uint64
	}{
		{-10, top - 1}, {0, top - 1}, {4.9, top - 1}, {5, top}, {24.9, top}, {25, top + 1}, {1e9, top + 23}, {float32(math.NaN()), top - 1},
	} {
		if got := s.RowAt(c.y, rowH, 24); got != c.want {
			t.Errorf("RowAt(%v) = %d, want %d", c.y, got, c.want)
		}
	}
	s.ScrollPixels(-5, rowH)
	if got := s.RowAt(0, rowH, 24); got != s.Top() {
		t.Errorf("on a whole row, RowAt(0) = %d, want the top %d", got, s.Top())
	}
}
