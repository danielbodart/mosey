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

func TestAWheelNotchIsOneStepWhateverDistanceTheCompositorGives(t *testing.T) {
	// Gio multiplies a notch's axis value by 10: mutter's 10 becomes
	// 100, sway's 15 becomes 150. Both are one notch.
	for _, dist := range []float32{100, 150, 1} {
		var w Wheel
		if n := w.Scroll(true, 1, dist, 17); n != 1 {
			t.Errorf("a notch of distance %v gives %d steps, want 1", dist, n)
		}
		if n := w.Scroll(true, -3, -3*dist, 17); n != -3 {
			t.Errorf("three notches up of distance %v give %d steps, want -3", dist, n)
		}
	}
}

func TestPartsOfANotchAddUpToAStep(t *testing.T) {
	// A high-resolution wheel: parts of a notch, and an event with no
	// whole notch gives nothing for its distance.
	var w Wheel
	if n := w.Scroll(true, 0, 40, 17); n != 0 {
		t.Errorf("a distance with no notch gives %d steps, want 0", n)
	}
	got := 0
	for range 4 {
		got += w.Scroll(true, 0.25, 25, 17)
	}
	if got != 1 {
		t.Errorf("four quarter notches give %d steps, want 1", got)
	}
}

func TestFingersGiveOneStepForEachStepOfDistance(t *testing.T) {
	var w Wheel
	got := 0
	for range 10 {
		got += w.Scroll(false, 0, 5, 17)
	}
	if got != 2 {
		t.Errorf("50 pixels at 17 a step give %d steps, want 2", got)
	}
	// A notch now starts afresh: the 16 pixels left are not a part of
	// a notch.
	if n := w.Scroll(true, 0.5, 50, 17); n != 0 {
		t.Errorf("half a notch after fingers gives %d steps, want 0", n)
	}
}
