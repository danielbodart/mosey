package statusmark

import "time"

// The spinner turns once each SpinTurn in SpinSteps steps [D]: a step
// each 83 ms is smooth enough for a mark of a few pixels, and the window
// draws a frame only at each step, not at the display's rate.
const (
	SpinSteps = 12
	SpinTurn  = time.Second
)

// Spin is the spinner's step at now, 0 to SpinSteps-1, and the time of
// the next step. The step comes from the clock, not from a count of
// frames, so a frame that comes late does not slow the spinner.
func Spin(now time.Time) (step int, next time.Time) {
	turn := now.Truncate(SpinTurn)
	in := now.Sub(turn)
	step = int(in * SpinSteps / SpinTurn)
	// Rounded up, so that the step at next is the next step.
	return step, turn.Add((time.Duration(step+1)*SpinTurn + SpinSteps - 1) / SpinSteps)
}
