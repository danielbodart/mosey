// Package ledbat is spike S14's delay-based pacer for the UI channel's
// sender: the separate-ledbat design. It takes the idea of LEDBAT
// (RFC 6817) and nothing else: send while the measured delay is close to
// the lowest delay seen, and slow down as it grows above that. It is
// written from the RFC's text in our own words; no implementation's code
// was read.
//
// It differs from RFC 6817 in four ways, each for a reason:
//
//   - The signal is SSP's round-trip samples, not one-way delay. SSP's
//     timestamps are each end's own clock and the echo, so only the round
//     trip can be measured; a one-way delay needs the peer's clock in
//     the datagram, which SSP does not carry. The round trip is acceptable
//     here because the queue that matters is the one the UI builds
//     downstream on the server's side, and the return path is mostly
//     small acks and keys. A queue on the return path also slows the
//     pacer, which errs on the side of the keys.
//   - It paces a gap between fragments, not a window: SSP has no window of
//     bytes in flight to grow or cut, only the interval at which a
//     transmission sends its next fragment.
//   - The rate changes by a factor, not by a step: a UI change is sent in
//     some hundreds of milliseconds, too short for RFC 6817 §2.4.1's step
//     of at most one fragment per round trip (GAIN at most 1, §2.5) to
//     find the path's rate.
//   - The target and the base window are much shorter (see the
//     constants).
package ledbat

import (
	"math"
	"sync"
	"time"
)

const (
	// Target is the queuing delay the pacer aims for [D]. RFC 6817 §2.5
	// caps TARGET at 100 ms (§3.3 gives the reasons), with a background
	// bulk transfer in mind; a key that waited 100 ms behind the UI would
	// be easy to see. 20 ms is one
	// 50 Hz frame, the floor of SSP's frame interval (ssp.md §6.2), so in
	// the steady state a key waits about one frame more behind the UI. It
	// also stays above most of the calm profiles' round-trip jitter once
	// the current-delay filter has taken the lowest of its samples.
	Target = 20 * time.Millisecond

	// Interval is the time over which a delay of zero doubles the rate,
	// and a queue of twice Target halves it [D]. It is about one round
	// trip on the WAN profiles (70 to 160 ms) and equals SSP's ack delay
	// (100 ms), the longest wait for the UI channel's own feedback.
	Interval = 100 * time.Millisecond

	// MinGap is the shortest gap [D]: Go's timers resolve about 1 ms
	// (ssp's granularity), and one fragment of 1,260 bytes on the wire each
	// millisecond is about 10 Mbit/s [derived]. A 16 KiB change then takes
	// 15 ms to send in place of separate's one burst.
	MinGap = time.Millisecond
	// MaxGap is the longest gap [D]: SSP's longest frame interval (250 ms,
	// D11), about 40 kbit/s [derived]. Slower than that, the UI would lag
	// by seconds while the queue it fears is already gone.
	MaxGap = 250 * time.Millisecond
	// StartGap is the gap before any delay sample [D]: separate-paced's
	// fixed gap (sim.UIFragmentGap), about 504 kbit/s.
	StartGap = 20 * time.Millisecond

	// Filter is how many of the newest samples the current delay is the
	// lowest of [D]. RFC 6817 §2.4.2 takes a minimum over a few recent
	// samples (CURRENT_FILTER) to take out noise; §2.5 asks for at least
	// four samples a round trip and §5.3 leaves the filter open. Four keeps
	// one late sample out without hiding a queue for long when keys flow.
	Filter = 4

	// BaseBucket and BaseBuckets are the base delay's history: the lowest
	// sample of each 5 s bucket over the last six, so the base is the
	// lowest delay of the last 25 to 30 s [D]. RFC 6817 §2.4.2 and §2.5
	// keep one minimum per minute over ten minutes (BASE_HISTORY), against
	// clock drift and route changes. A round trip has no clock drift, and roams
	// are common on our profiles, so the history is shorter: after a roam
	// to a longer path the pacer sees the extra delay as a queue and runs
	// slowly until the old base has left the history.
	BaseBucket  = 5 * time.Second
	BaseBuckets = 6

	// Active is how long after its last fragment the UI channel counts as
	// sending [D]. RFC 6817 §2.4.2 does not let the window grow past what
	// is in flight, so a sender with little to send cannot claim a rate it
	// has not tried. Here the rate grows only while the UI has sent within
	// Active: long enough for its own ack to come back (ack delay 100 ms
	// plus a round trip of up to about 400 ms), so the change's own
	// feedback counts.
	Active = 500 * time.Millisecond
)

// Pacer is the controller. Sample feeds it round trips from any endpoint
// on the same path; Gap is what the UI channel's sender waits between two
// fragments. It is safe to use from several goroutines.
type Pacer struct {
	mu   sync.Mutex
	gap  time.Duration
	cur  [Filter]time.Duration
	ncur int
	base [BaseBuckets]bucket
	last time.Time // the last sample that changed the gap
	sent time.Time // the last Gap call: the UI's last fragment

	// OnGap, if set before use, is called with each new gap: the sweep's
	// convergence measure reads it.
	OnGap func(now time.Time, gap time.Duration)
}

type bucket struct {
	start time.Time
	min   time.Duration
}

// New returns a pacer at StartGap.
func New() *Pacer { return &Pacer{gap: StartGap} }

// Gap returns the wait before the next fragment, and notes that the UI
// is sending.
func (p *Pacer) Gap(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = now
	return p.gap
}

// Sample takes one round-trip sample measured at now.
func (p *Pacer) Sample(now time.Time, rtt time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.addBase(now, rtt)
	p.cur[p.ncur%Filter] = rtt
	p.ncur++
	current := p.cur[0]
	for _, c := range p.cur[1:min(p.ncur, Filter)] {
		current = min(current, c)
	}
	queue := current - p.baseDelay()

	// The control law: off is how far below target the queue is, as a
	// fraction of target, from 1 (no queue) to -1 (a queue of twice
	// target or more), as RFC 6817 §2.4.1's off_target is. Over one
	// Interval, off = 1 doubles the rate and off = -1 halves it.
	off := max(-1, min(1, float64(Target-queue)/float64(Target)))
	if off > 0 && now.Sub(p.sent) > Active {
		// Idle: do not grow a rate the UI has not used (Active).
		off = 0
	}
	dt := Interval
	if !p.last.IsZero() {
		dt = min(now.Sub(p.last), Interval)
	}
	p.last = now
	if off == 0 {
		return
	}
	f := math.Ln2 * off * float64(dt) / float64(Interval)
	gap := time.Duration(float64(p.gap) * math.Exp(-f))
	p.gap = max(MinGap, min(MaxGap, gap))
	if p.OnGap != nil {
		p.OnGap(now, p.gap)
	}
}

// addBase puts rtt in the current bucket of the base history, starting a
// new bucket every BaseBucket and dropping the oldest.
func (p *Pacer) addBase(now time.Time, rtt time.Duration) {
	b := &p.base[0]
	if b.start.IsZero() || now.Sub(b.start) >= BaseBucket {
		copy(p.base[1:], p.base[:BaseBuckets-1])
		p.base[0] = bucket{start: now, min: rtt}
		return
	}
	b.min = min(b.min, rtt)
}

// baseDelay is the lowest sample in the history.
func (p *Pacer) baseDelay() time.Duration {
	d := p.base[0].min
	for _, b := range p.base[1:] {
		if !b.start.IsZero() {
			d = min(d, b.min)
		}
	}
	return d
}

// CurrentGap returns the gap without noting a send.
func (p *Pacer) CurrentGap() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gap
}
