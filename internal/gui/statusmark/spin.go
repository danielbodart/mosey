package statusmark

import "time"

// The spinner turns once each SpinTurn in SpinSteps steps [D]: a step
// each 83 ms is smooth enough for a mark of a few pixels, and the window
// draws a frame only at each step, not at the display's rate. They are
// the built-in theme's status.spinner-steps and status.spinner-turn; the
// theme gives the ones that draw (B15).
const (
	SpinSteps = 12
	SpinTurn  = time.Second
)

// Spin is the spinner's step at now, 0 to steps-1, for a spinner that
// turns once each turn in steps steps, and the time of the next step.
// The step comes from the clock, not from a count of frames, so a frame
// that comes late does not slow the spinner. steps and turn are more
// than 0.
func Spin(now time.Time, steps int, turn time.Duration) (step int, next time.Time) {
	n := time.Duration(steps)
	t := now.Truncate(turn)
	in := now.Sub(t)
	step = int(in * n / turn)
	// Rounded up, so that the step at next is the next step.
	return step, t.Add((time.Duration(step+1)*turn + n - 1) / n)
}
