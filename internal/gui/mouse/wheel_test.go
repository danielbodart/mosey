package mouse

import (
	"math"
	"testing"
)

func TestSmallWheelDistancesAddUpToSteps(t *testing.T) {
	var w Wheel
	got := 0
	for range 10 {
		got += w.Steps(4, 10)
	}
	if got != 4 {
		t.Errorf("ten moves of 4 at a step of 10 give %d steps, want 4", got)
	}
}

func TestOneLargeDistanceGivesTheStepsOfManySmallOnes(t *testing.T) {
	var big, small Wheel
	n := big.Steps(37, 8)
	m := 0
	for range 37 {
		m += small.Steps(1, 8)
	}
	if n != 4 || m != 4 {
		t.Errorf("37 at a step of 8 gives %d at once and %d in parts, want 4", n, m)
	}
}

func TestStepsKeepTheSignOfTheDistance(t *testing.T) {
	var w Wheel
	if n := w.Steps(-25, 10); n != -2 {
		t.Errorf("-25 at a step of 10 gives %d, want -2", n)
	}
	if n := w.Steps(-5, 10); n != -1 {
		t.Errorf("the remainder of -5 and -5 more gives %d, want -1", n)
	}
}

func TestAMoveTheOtherWayUsesUpTheRemainderFirst(t *testing.T) {
	var w Wheel
	w.Steps(8, 10)
	if n := w.Steps(-9, 10); n != 0 {
		t.Errorf("8 then -9 gives %d steps, want 0", n)
	}
	if n := w.Steps(-9, 10); n != -1 {
		t.Errorf("8, -9, -9 gives %d steps more, want -1", n)
	}
}

func TestAnUnusableStepOrDistanceGivesNoStepsAndClearsTheRemainder(t *testing.T) {
	inf := float32(math.Inf(1))
	nan := float32(math.NaN())
	for _, c := range []struct{ dist, step float32 }{
		{5, 0}, {5, -1}, {5, nan}, {5, inf}, {nan, 10}, {inf, 10}, {-inf, 10},
	} {
		var w Wheel
		w.Steps(9, 10)
		if n := w.Steps(c.dist, c.step); n != 0 {
			t.Errorf("Steps(%v, %v) = %d, want 0", c.dist, c.step, n)
		}
		if n := w.Steps(1, 10); n != 0 {
			t.Errorf("after Steps(%v, %v), the remainder is still there", c.dist, c.step)
		}
	}
}

func TestAHugeDistanceGivesAtMostMaxSteps(t *testing.T) {
	var w Wheel
	if n := w.Steps(1e30, 1); n != MaxSteps {
		t.Errorf("a huge distance gives %d steps, want %d", n, MaxSteps)
	}
	if n := w.Steps(-1e30, 1e-30); n != -MaxSteps {
		t.Errorf("a huge negative distance gives %d steps, want %d", n, -MaxSteps)
	}
	if n := w.Steps(0.5, 1); n != 0 {
		t.Errorf("the clamp kept a remainder: %d steps", n)
	}
}

func TestResetClearsTheRemainder(t *testing.T) {
	var w Wheel
	w.Steps(9, 10)
	w.Reset()
	if n := w.Steps(1, 10); n != 0 {
		t.Errorf("after Reset, 1 at a step of 10 gives %d, want 0", n)
	}
}
