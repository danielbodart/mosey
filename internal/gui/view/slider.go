package view

import "math"

// The arithmetic of a Slider (§3.3 and §4.1 of
// plans/base-catalog-and-themes.md): pure functions of its node, so that
// the keys, a drag and the driver's click make the same values, and the
// renderer writes only a value that the control can make. A2UI's min,
// max and steps are any finite numbers that the schema takes, so each
// function here keeps to finite values without overflow: a range from
// -1e308 to 1e308 is wider than a float64 holds, so a value is found
// from halves.

// KeySteps is how many key steps a Slider with no steps has from its min
// to its max: Left and Right move it a hundredth of its range, and Shift
// a tenth [D: Claude, 2026-12-28: A2UI gives no step for a slider with
// no steps; a hundredth is the step of a percentage].
const KeySteps = 100

// ShiftSteps is how many steps Shift+Left and Shift+Right move a Slider
// (§4.1 of plans/base-catalog-and-themes.md: "Shift for ×10").
const ShiftSteps = 10

// SliderRange is the range of the Slider n: its min, and its max, or its
// min when its max is below it, so that the range is never empty [D:
// Claude, 2026-12-28: A2UI does not say what a max below the min does;
// such a slider holds its min, and takes no other value].
func SliderRange(n *Node) (lo, hi float64) {
	return n.Min, max(n.Min, n.Max)
}

// SliderFrac is where v is in the range of n, from 0 at its min to 1 at
// its max, held to [0, 1]. An empty range is at 0.
func SliderFrac(n *Node, v float64) float64 {
	lo, hi := SliderRange(n)
	span := hi/2 - lo/2
	if span <= 0 || math.IsNaN(v) {
		return 0
	}
	return min(max((v/2-lo/2)/span, 0), 1)
}

// SliderAt is the value of n at f of its range, f held to [0, 1], on the
// nearest step when n has steps: the value that a drag or a click there
// writes. It is always in the range of n and finite.
func SliderAt(n *Node, f float64) float64 {
	if math.IsNaN(f) {
		f = 0
	}
	f = min(max(f, 0), 1)
	if n.Steps >= 1 {
		f = math.Round(f*n.Steps) / n.Steps
	}
	lo, hi := SliderRange(n)
	// lo + f×(hi−lo), from halves, so that a range wider than a float64
	// holds gives no infinity; the result is held to the range, as the
	// rounding of the halves can step past an end. The explicit
	// float64 rounds the product, so that no platform fuses it into the
	// sum (FMA on arm64, as the Go spec allows): each inlined copy then
	// gives the same value, on every platform (CI run 52329978213).
	v := 2 * (lo/2 + float64(f*(hi/2-lo/2)))
	return min(max(v, lo), hi)
}

// SliderStep is the value of n after k key steps from its value, k < 0
// toward its min: a step of its steps, or of KeySteps when it has none.
// A value between two steps moves to the next one in the direction of
// the key.
func SliderStep(n *Node, k int) float64 {
	steps := n.Steps
	if steps < 1 {
		steps = KeySteps
	}
	at := SliderFrac(n, n.Number) * steps
	var to float64
	if k < 0 {
		to = math.Ceil(at-1e-9) + float64(k)
	} else {
		to = math.Floor(at+1e-9) + float64(k)
	}
	return SliderAt(n, to/steps)
}
