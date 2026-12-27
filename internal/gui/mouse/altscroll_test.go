package mouse

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

func TestTheWheelSendsKeysOnlyOnTheAlternateScreenWithTheMouseOff(t *testing.T) {
	for _, c := range []struct {
		m    screen.Modes
		want bool
	}{
		{screen.Modes{}, false},
		{screen.Modes{AltScreen: true}, true},
		{screen.Modes{AltScreen: true, Mouse: screen.MouseClicks}, false},
		{screen.Modes{AltScreen: true, Mouse: screen.MouseAll}, false},
		{screen.Modes{Mouse: screen.MouseClicks}, false},
		// A program that resets mode 1007 turns the keys off.
		{screen.Modes{AltScreen: true, AltScrollOff: true}, false},
		{screen.Modes{AltScrollOff: true}, false},
	} {
		if got := AltScroll(c.m); got != c.want {
			t.Errorf("AltScroll(%+v) = %v, want %v", c.m, got, c.want)
		}
	}
}

func TestOneStepIsThreeCursorKeysInTheProgramsCursorKeyMode(t *testing.T) {
	alt := screen.Modes{AltScreen: true}
	app := screen.Modes{AltScreen: true, AppCursorKeys: true}
	for _, c := range []struct {
		m    screen.Modes
		n    int
		want string
	}{
		{alt, 1, "\x1b[B\x1b[B\x1b[B"},
		{alt, -1, "\x1b[A\x1b[A\x1b[A"},
		{app, 1, "\x1bOB\x1bOB\x1bOB"},
		{app, -1, "\x1bOA\x1bOA\x1bOA"},
		{alt, 2, "\x1b[B\x1b[B\x1b[B\x1b[B\x1b[B\x1b[B"},
		{alt, 0, ""},
	} {
		if got := AltScrollBytes(c.m, c.n); string(got) != c.want {
			t.Errorf("AltScrollBytes(%+v, %d) = %q, want %q", c.m, c.n, got, c.want)
		}
	}
}

func TestTheStepsAreBoundedByMaxSteps(t *testing.T) {
	got := AltScrollBytes(screen.Modes{AltScreen: true}, -10*MaxSteps)
	if want := bytes.Repeat([]byte("\x1b[A"), AltScrollKeys*MaxSteps); !bytes.Equal(got, want) {
		t.Errorf("%d steps give %d bytes, want %d", -10*MaxSteps, len(got), len(want))
	}
}
