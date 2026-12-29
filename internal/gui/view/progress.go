package view

import (
	"math"
	"time"
)

// The arithmetic of a ProgressBar (§3.1 and §4.1 of
// plans/base-catalog-and-themes.md): pure functions, so that the
// renderer, the driver and the tests find the same fill. A fill is a
// span of the track, from and to, each from 0 at its start to 1 at its
// end.

// StillPhase is where the fill of an indeterminate ProgressBar stays
// under the driver, which stops the slide so that a screenshot and a
// test see the same frame each time (§4.1 of the plan: "it stops under
// the driver"). At half of its cycle the fill is in the middle of the
// track, so the still bar still reads as one that slides [D: Claude,
// 2026-12-29].
const StillPhase = 0.5

// ProgressFill is the span of the track that the fill of the ProgressBar
// n covers: from its start to its value when it is determinate, or, when
// it is indeterminate, a fill of share of the track at phase of its
// slide (ProgressSlide).
func ProgressFill(n *Node, phase, share float64) (from, to float64) {
	if n.Variant == "indeterminate" {
		return ProgressSlide(phase, share)
	}
	return 0, n.Number
}

// ProgressSlide is the span of an indeterminate fill of share of the
// track at phase of its cycle, phase in [0, 1). Over a cycle the fill
// comes in at the start and goes out at the end, at one speed: its
// front goes from 0 to 1+share. The span is held to the track, so it is
// empty at the start and at the end of a cycle. A phase or a share that
// is not a number, or is out of range, is held to its range first.
func ProgressSlide(phase, share float64) (from, to float64) {
	phase, share = unit(phase), unit(share)
	front := phase * (1 + share)
	return min(max(front-share, 0), 1), min(front, 1)
}

// ProgressPhase is the phase of the slide at now, in [0, 1): where now is
// in the cycle that started at the Unix epoch. A cycle of 0 or less has
// the phase 0.
func ProgressPhase(now time.Time, cycle time.Duration) float64 {
	if cycle <= 0 {
		return 0
	}
	at := now.UnixNano() % int64(cycle)
	if at < 0 {
		at += int64(cycle)
	}
	return float64(at) / float64(cycle)
}

// ProgressNext is when the fill of an indeterminate bar whose track is
// width pixels, with a fill of share of it, has moved one more pixel
// after now: the next frame that changes what the bar shows. The front
// goes 1+share track widths in each cycle. It is never before now plus
// one nanosecond, so a frame always asks for a later one.
func ProgressNext(now time.Time, cycle time.Duration, width int, share float64) time.Time {
	px := float64(max(width, 1)) * (1 + unit(share))
	step := time.Duration(float64(max(cycle, 0)) / px)
	return now.Add(max(step, time.Nanosecond))
}

// unit is f held to [0, 1], and 0 when f is not a number.
func unit(f float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return min(max(f, 0), 1)
}
