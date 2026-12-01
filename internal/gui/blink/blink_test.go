package blink

import (
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func ms(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }

func TestTheCursorIsOnForHalfACycleThenOffForHalf(t *testing.T) {
	var c Cursor
	c.Reset(t0)
	s := Default()
	cases := []struct {
		at   int
		on   bool
		next int
	}{
		{0, true, 600},
		{599, true, 600},
		{600, false, 1200},
		{1199, false, 1200},
		{1200, true, 1800},
		{8400, true, 9000},
		{9000, false, 9600},
		// The timeout, 10 s, falls in an on half: no toggle is left.
		{9600, true, 0},
	}
	for _, x := range cases {
		on, next := c.At(ms(x.at), s, true)
		want := ms(x.next)
		if x.next == 0 {
			want = time.Time{}
		}
		if on != x.on || !next.Equal(want) {
			t.Errorf("at %d ms: on %v, next %v; want %v, %d ms", x.at, on, next.Sub(t0), x.on, x.next)
		}
	}
}

func TestAfterTheTimeoutTheCursorStaysOnAndNoFrameIsAsked(t *testing.T) {
	var c Cursor
	c.Reset(t0)
	for _, at := range []int{10000, 10001, 60000} {
		if on, next := c.At(ms(at), Default(), true); !on || !next.IsZero() {
			t.Errorf("at %d ms: on %v, next %v", at, on, next)
		}
	}
	// A timeout that falls in an off half asks for one frame, at the
	// timeout, to show the cursor again.
	s := Settings{Blink: true, Cycle: 1000 * time.Millisecond, Timeout: 1700 * time.Millisecond}
	if on, next := c.At(ms(1600), s, true); on || !next.Equal(ms(1700)) {
		t.Errorf("off half at the timeout: on %v, next %v", on, next.Sub(t0))
	}
	if on, next := c.At(ms(1700), s, true); !on || !next.IsZero() {
		t.Errorf("at the timeout: on %v, next %v", on, next)
	}
}

func TestAResetStartsTheCycleAgainWithTheCursorOn(t *testing.T) {
	var c Cursor
	c.Reset(t0)
	if on, _ := c.At(ms(700), Default(), true); on {
		t.Fatal("the cursor is on in the off half")
	}
	c.Reset(ms(700))
	on, next := c.At(ms(700), Default(), true)
	if !on || !next.Equal(ms(1300)) {
		t.Errorf("after a reset: on %v, next %v", on, next.Sub(t0))
	}
	// The timeout counts from the reset too.
	if on, next := c.At(ms(10000), Default(), true); on || !next.Equal(ms(10300)) {
		t.Errorf("before the new timeout: on %v, next %v", on, next.Sub(t0))
	}
}

func TestASteadyCursorIsOnAndAsksForNoFrame(t *testing.T) {
	var c Cursor
	c.Reset(t0)
	if on, next := c.At(ms(700), Default(), false); !on || !next.IsZero() {
		t.Errorf("not blinking: on %v, next %v", on, next)
	}
	var never Cursor
	if on, next := never.At(ms(700), Default(), true); !on || !next.IsZero() {
		t.Errorf("never reset: on %v, next %v", on, next)
	}
}

func TestAClockThatGoesBackShowsTheCursor(t *testing.T) {
	var c Cursor
	c.Reset(ms(1000))
	if on, next := c.At(ms(0), Default(), true); !on || !next.Equal(ms(1600)) {
		t.Errorf("before the reset: on %v, next %v", on, next.Sub(t0))
	}
}

func TestEvenShapesAreSteadyAndTheDesktopCanTurnBlinkingOff(t *testing.T) {
	on := Default()
	off := Default()
	off.Blink = false
	for shape := screen.CursorShape(0); shape <= 6; shape++ {
		want := shape == 0 || shape%2 == 1
		if got := Blinks(shape, on); got != want {
			t.Errorf("shape %d blinks %v, want %v", shape, got, want)
		}
		if Blinks(shape, off) {
			t.Errorf("shape %d blinks with the desktop's blinking off", shape)
		}
	}
}

func TestSettingsFromAnotherProcessAreHeldToTheSchemasRange(t *testing.T) {
	if got := CycleMillis(0); got != 100*time.Millisecond {
		t.Errorf("cycle 0 ms is %v", got)
	}
	if got := CycleMillis(1 << 40); got != 2500*time.Millisecond {
		t.Errorf("a huge cycle is %v", got)
	}
	if got := CycleMillis(1200); got != DefaultCycle {
		t.Errorf("cycle 1200 ms is %v", got)
	}
	if got := TimeoutSeconds(-5); got != time.Second {
		t.Errorf("timeout -5 s is %v", got)
	}
	if got := TimeoutSeconds(2147483647); got <= 0 || got < 50*365*24*time.Hour {
		t.Errorf("the schema's largest timeout is %v", got)
	}
	if got := TimeoutSeconds(10); got != DefaultTimeout {
		t.Errorf("timeout 10 s is %v", got)
	}
}
