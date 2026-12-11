package ssp

import "time"

// This file is the one addition to the copy of internal/ssp: the fit hook
// of docs/spec/ui.md §3.5 and docs/spec/ssp.md §6.3, which production
// does not have yet. Spike S14 measures it before slice A adds it.

// Room is the space for the diff of one version from acked (ui.md §3.5).
type Room struct {
	// Fragment: a diff of at most this goes in one fragment.
	Fragment int
	// Burst: a diff of at most this goes in one burst.
	Burst int
}

// Fitter is an optional interface of a local object (ui.md §3.5).
type Fitter[S any] interface {
	// Fit returns the state to number next: a state between latest and
	// pending (the receiver), whose diff from acked fits room where it
	// can. Later changes to pending do not change next. retry is the time
	// at which a change that waits can go, or zero.
	Fit(acked, latest S, room Room) (next S, retry time.Time)
}

// room is the endpoint's Room, from its own chunk: Chunk less the largest
// instruction header for one fragment, and Burst chunks less that header
// for one burst. DEFLATE never makes a body longer than its diff (§4.1),
// so a diff within Fragment goes in one fragment [derived: ssp.md §11].
func (e *Endpoint[L, R]) room() Room {
	return Room{
		Fragment: e.lim.chunk - InstructionHeaderMax,
		Burst:    Burst*e.lim.chunk - InstructionHeaderMax,
	}
}

// Room is the endpoint's Room, for the spike's measures (the overlap of a
// key echo with a UI change of more than one fragment).
func (e *Endpoint[L, R]) Room() Room { return e.room() }

// next is what the mint step numbers (ssp.md §6.3, "The fit"): a clone of
// pending, or, if pending is a Fitter, what its Fit returns. idle says
// that the fit added nothing to sent[latest], so nothing is minted.
func (e *Endpoint[L, R]) next() (next L, idle bool, retry time.Time) {
	f, ok := any(e.pending).(Fitter[L])
	if !ok {
		return e.pending, false, time.Time{}
	}
	next, retry = f.Fit(e.sent[e.acked], e.sent[e.latest], e.room())
	if next.Equal(e.sent[e.latest]) {
		return next, true, retry
	}
	return next, false, retry
}

// fitIdle says whether changeAt counts as unset because the last fit
// added nothing: it does until the next ack, the next Set, or the retry
// time, when that is not zero (ssp.md §6.3).
func (e *Endpoint[L, R]) fitIdleAt(now time.Time) bool {
	if !e.fitIdle {
		return false
	}
	if !e.fitRetry.IsZero() && !now.Before(e.fitRetry) {
		e.fitIdle = false
		return false
	}
	return true
}
