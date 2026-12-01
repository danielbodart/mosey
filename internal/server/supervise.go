package server

import (
	"strings"
	"time"
)

// FirstPort and LastPort are the session's UDP port range, from Mosh's
// man page, so a firewall opened for Mosh lets mosey through (server.md
// §2.2).
const (
	FirstPort = 60000
	LastPort  = 61000
)

// A session's lifetime once its client has gone (D8 R4, bootstrap.md
// §9.3).
const (
	// IdleTimeout is how long a session may stay detached before its
	// shell is hung up [D: Dan, 2026-11-15]. A constant (PLAN O14).
	IdleTimeout = 7 * 24 * time.Hour
	// HangupGrace is how long a hung-up shell has to exit before the
	// teardown closes the last pty master and then kills it [choice].
	HangupGrace = 10 * time.Second
)

// TypeWait is the most -type's text waits for the shell's first output
// before it is typed anyway (bootstrap.md §9.2.3) [choice]: far longer
// than an ordinary shell takes to draw its first prompt, and short enough
// that a shell which prints nothing only delays the text. The wait comes
// before Ready, so T3 + TypeWait stays well inside the launcher's T2.
const TypeWait = 2 * time.Second

// idleClock is D8 R4's idle timeout (bootstrap.md §9.3): it runs while
// the session is detached, from the moment it became so, and an attach
// stops it. It is its own type so that rule is tested in a synctest
// bubble, on virtual time (D18), apart from the spawner's processes.
type idleClock struct {
	after time.Duration
	t     *time.Timer
}

func newIdleClock(after time.Duration) *idleClock {
	t := time.NewTimer(after)
	t.Stop()
	return &idleClock{after: after, t: t}
}

// C fires once the session has been detached for the whole timeout.
func (c *idleClock) C() <-chan time.Time { return c.t.C }

// detached starts the clock from zero.
func (c *idleClock) detached() { c.t.Reset(c.after) }

// attached stops it.
func (c *idleClock) attached() { c.t.Stop() }

// RootPoll is how often the spawner looks at whether the far keyboard runs
// as root, and at its home, while a client is attached (server.md §2.9,
// §2.10, screen.md §4.8, §4.9) [derived: the tab is read at a glance, and
// half a second after `sudo -i` is prompt; a sample is one ioctl and one
// small file read, so two a second cost nothing that matters].
const RootPoll = 500 * time.Millisecond

// watch is the spawner's measurement of one fact about the far keyboard:
// root (server.md §2.9) or the home (§2.10). It samples at once when a
// client attaches and every RootPoll while one is, never while the
// session is detached, since nobody would be told, and sends only a
// change. proto starts from the zero value, so the first send is always
// a change from it. A measurement that fails counts as the zero value:
// an unknown is never shown as root, and an unknown home is none. Like
// idleClock it is its own type, so the rule is tested in a synctest
// bubble apart from the spawner's processes.
type watch[T comparable] struct {
	measure func() (T, error)
	send    func(T) error
	t       *time.Ticker
	ticking bool
	sent    T
}

func newWatch[T comparable](measure func() (T, error), send func(T) error) *watch[T] {
	t := time.NewTicker(RootPoll)
	t.Stop()
	return &watch[T]{measure: measure, send: send, t: t}
}

// C ticks every RootPoll while a client is attached; nil otherwise, so a
// select on it waits for ever.
func (w *watch[T]) C() <-chan time.Time {
	if !w.ticking {
		return nil
	}
	return w.t.C
}

// attached samples now and starts the ticks.
func (w *watch[T]) attached() {
	w.sample()
	w.t.Reset(RootPoll)
	w.ticking = true
}

// detached stops them.
func (w *watch[T]) detached() {
	w.t.Stop()
	w.ticking = false
}

// sample measures, and sends the result if it is not what was last sent.
// A send that fails is tried again at the next tick.
func (w *watch[T]) sample() {
	v, err := w.measure()
	if err != nil {
		var zero T
		v = zero
	}
	if v == w.sent {
		return
	}
	if w.send(v) == nil {
		w.sent = v
	}
}

// emu restarts (server.md §5.2, from S4 §3.8's supervisor): wait 50 ms
// before the first restart, doubling to at most 5 s, back to 50 ms once an
// emu has lived 60 s; at most 10 starts in any 60 s. When the budget is
// spent the session goes on: the spawner pauses for EmuCooldown, then
// starts again with a fresh budget, for as long as emu keeps failing.
const (
	restartFirst    = 50 * time.Millisecond
	restartMax      = 5 * time.Second
	restartHealthy  = 60 * time.Second
	restartWindow   = 60 * time.Second
	restartBudget   = 10
	EmuCooldown     = 60 * time.Second
	emuCooldownSecs = uint16(EmuCooldown / time.Second)
)

// restarts decides when the next emu starts. It is pure bookkeeping, so
// supervision's timing is tested without processes or a clock.
type restarts struct {
	starts  []time.Time
	backoff time.Duration
}

// started records a start at t, forgetting starts that can no longer count
// against the budget, so a long session's history stays a handful.
func (r *restarts) started(t time.Time) {
	kept := r.starts[:0]
	for _, s := range r.starts {
		if t.Sub(s) < restartWindow {
			kept = append(kept, s)
		}
	}
	r.starts = append(kept, t)
}

// plan is what to do when an emu that started at born dies at now: wait
// that long and start another, or, when that start would be the eleventh
// in a window, pause for EmuCooldown (and the caller tells proto) before
// starting with a fresh budget.
func (r *restarts) plan(now, born time.Time) (wait time.Duration, pause bool) {
	switch {
	case now.Sub(born) >= restartHealthy || r.backoff == 0:
		r.backoff = restartFirst
	default:
		r.backoff = min(2*r.backoff, restartMax)
	}
	at := now.Add(r.backoff)
	recent := 0
	for _, s := range r.starts {
		if at.Sub(s) < restartWindow {
			recent++
		}
	}
	if recent >= restartBudget {
		r.starts = nil
		r.backoff = 0
		return EmuCooldown, true
	}
	return r.backoff, false
}

// outOfMemory says whether a line of emu's stderr is Go's runtime dying
// because RLIMIT_DATA refused it memory. Only a classification for the
// client's notice: emu could forge it, and gains nothing, since every
// reason is handled alike.
func outOfMemory(line string) bool {
	return strings.HasPrefix(line, "fatal error: out of memory") ||
		strings.HasPrefix(line, "fatal error: runtime: out of memory")
}
