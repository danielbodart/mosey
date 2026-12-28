package view

import (
	"math"
	"testing"
)

// A Slider with steps takes only the values on its steps, from its min
// to its max; a key moves it one step, Shift ten, and a value between
// two steps moves to the next one in the key's direction [A2UI
// Slider.steps].
func TestASliderWithStepsSnapsAndStepsWithinItsRange(t *testing.T) {
	n := &Node{Type: "Slider", Min: 0, Max: 10, Steps: 5, Number: 3}
	for f, want := range map[float64]float64{0: 0, 0.19: 2, 0.21: 2, 0.5: 6, 0.99: 10, 1: 10, -3: 0, 7: 10, math.NaN(): 0} {
		if got := SliderAt(n, f); got != want {
			t.Errorf("SliderAt(%v) = %v, want %v", f, got, want)
		}
	}
	for k, want := range map[int]float64{1: 4, -1: 2, 10: 10, -10: 0} {
		if got := SliderStep(n, k); got != want {
			t.Errorf("SliderStep(%d) from 3 = %v, want %v", k, got, want)
		}
	}
	n.Number = 4
	if got := SliderStep(n, 1); got != 6 {
		t.Errorf("a step from 4 = %v, want 6", got)
	}
	if got := SliderStep(n, -1); got != 2 {
		t.Errorf("a step down from 4 = %v, want 2", got)
	}
}

// A Slider with no steps moves a hundredth of its range for a key, and a
// tenth with Shift.
func TestASliderWithNoStepsMovesAHundredthForAKey(t *testing.T) {
	n := &Node{Type: "Slider", Min: -1, Max: 1, Number: 0}
	if got := SliderStep(n, 1); math.Abs(got-0.02) > 1e-12 {
		t.Errorf("a key = %v, want 0.02", got)
	}
	if got := SliderStep(n, -ShiftSteps); math.Abs(got+0.2) > 1e-12 {
		t.Errorf("Shift = %v, want -0.2", got)
	}
	if got := SliderAt(n, 0.25); got != -0.5 {
		t.Errorf("a quarter = %v, want -0.5", got)
	}
}

// A max below the min gives a range of the min alone, and a range wider
// than a float64 holds still gives finite values within it.
func TestASlidersOddRangesStayFinite(t *testing.T) {
	n := &Node{Type: "Slider", Min: 5, Max: -5}
	if lo, hi := SliderRange(n); lo != 5 || hi != 5 || SliderAt(n, 0.7) != 5 || SliderStep(n, 1) != 5 || SliderFrac(n, 9) != 0 {
		t.Errorf("a max below the min: [%v, %v]", lo, hi)
	}
	w := &Node{Type: "Slider", Min: -math.MaxFloat64, Max: math.MaxFloat64, Steps: 4, Number: math.MaxFloat64}
	for _, f := range []float64{0, 0.25, 0.5, 1} {
		if v := SliderAt(w, f); math.IsInf(v, 0) || math.IsNaN(v) || v < w.Min || v > w.Max {
			t.Errorf("SliderAt(%v) on the widest range = %v", f, v)
		}
	}
	if SliderFrac(w, math.MaxFloat64) != 1 || SliderStep(w, -1) != SliderAt(w, 0.75) {
		t.Errorf("the widest range: frac %v, a step down %v", SliderFrac(w, math.MaxFloat64), SliderStep(w, -1))
	}
}

// A Slider is a stop: the arrows across, Shift with them, Home and End
// move it, each to a value in its range, and keep the selection on it.
// ArrowUp and ArrowDown are not its keys outside a List.
func TestASlidersKeysMoveItWithinItsRange(t *testing.T) {
	sl := &Node{Type: "Slider", Key: 2, Min: 0, Max: 100, Number: 50}
	parts := Parts(&Node{Type: "Column", Key: 1, Children: []*Node{sl}}, AllShown{})
	for k, want := range map[string]float64{"ArrowLeft": 49, "ArrowRight": 51, "Shift+ArrowLeft": 40, "Shift+ArrowRight": 60, "Home": 0, "End": 100} {
		st := Select(parts, sel(2), k, 1)
		if !st.Taken || st.Set != sl || math.Abs(st.To-want) > 1e-9 || st.Sel != sel(2) || st.Press != nil {
			t.Errorf("%s: %+v, want %v", k, st, want)
		}
	}
	if st := Select(parts, sel(2), "ArrowUp", 1); st.Taken {
		t.Errorf("ArrowUp on a Slider outside a List is taken: %+v", st)
	}
}
