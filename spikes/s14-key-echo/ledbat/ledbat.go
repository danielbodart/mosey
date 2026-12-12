// Package ledbat is spike S14's delay-based pacer for the UI channel's
// sender: the separate-ledbat design. It takes the idea of LEDBAT
// (RFC 6817) and nothing else: send while the measured delay is close to
// the lowest delay seen, and slow down as it grows above that. It is
// written from the RFC's text, and from the LEDBAT++ draft
// (draft-irtf-iccrg-ledbat-plus-plus-01) for the slowdown, in our own
// words; no implementation's code was read.
//
// It differs from RFC 6817 in these ways, each for a reason:
//
//   - The signal is SSP's round-trip samples, not one-way delay. SSP's
//     timestamps are each end's own clock and the echo, so only the round
//     trip can be measured; a one-way delay needs the peer's clock in the
//     datagram, which SSP does not carry. The round trip is acceptable
//     here, as LEDBAT++ (§4.5) also finds: the queue that matters is the
//     one the UI builds downstream of the server, and the return path
//     carries only small acks and keys. A queue on the return path also
//     slows the pacer, which errs on the side of the keys.
//   - The samples come from both channels on the path, not only the UI
//     channel's own. The UI channel's receiver acks only a whole
//     instruction, so its own samples come once a change; the terminal
//     channel's come with every key and see the same queue.
//   - It paces a gap between fragments, not a window: SSP has no window of
//     bytes in flight to grow or cut, only the interval at which a
//     transmission sends its next fragment.
//   - The rate changes by a factor, not by a step: a UI change is sent in
//     some hundreds of milliseconds, too short for RFC 6817 §2.4.1's step
//     of at most one fragment per round trip (GAIN at most 1, §2.5) to
//     find the path's rate.
//   - The target and the base history are much shorter (see the
//     constants).
//   - A UI channel that sends without a pause stops for a moment now and
//     then, so the queue drains and the base delay is measured again
//     (LEDBAT++ §4.4). Without it, a queue the UI itself keeps up from the
//     start counts in the base, and the pacer never sees it.
//   - The queue it counts is above the base plus an allowance for the
//     path's jitter, measured while the UI is idle (NoiseWeight).
//   - The rate grows only on a sample that measured the UI sending
//     (Active), and the current-delay filter spans one Interval at most
//     (FilterSpan), because samples are sparse.
package ledbat

import (
	"math"
	"sync"
	"time"
)

const (
	// Target is the queuing delay the pacer aims for [D]. RFC 6817 §2.5
	// caps TARGET at 100 ms (§3.3 gives the reasons), and LEDBAT++ (§4.5)
	// uses 60 ms, both with a background bulk transfer in mind; a key that
	// waited that long behind the UI would be easy to see. 20 ms is one
	// 50 Hz frame, the floor of SSP's frame interval (ssp.md §6.2), so in
	// the steady state a key waits about one frame more behind the UI. It
	// also stays above most of the calm profiles' round-trip jitter once
	// the current-delay filter has taken the lowest of its samples.
	Target = 20 * time.Millisecond

	// Interval is the time over which a delay of zero doubles the rate,
	// and a queue of twice Target halves it [D]. Halving at most is
	// LEDBAT++'s cap on the decrease (§4.3). It is about one round trip on
	// the WAN profiles (70 to 160 ms) and equals SSP's ack delay (100 ms).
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

	// Filter and FilterSpan make the current delay: the lowest of the
	// newest Filter samples taken within FilterSpan of the newest [D].
	// RFC 6817 §2.4.2 takes a minimum over a few recent samples
	// (CURRENT_FILTER) to take out noise; §2.5 asks for at least four
	// samples a round trip and §5.3 leaves the filter open. Here samples
	// come with keys, about 200 ms apart, so four samples can span most of
	// a second, longer than a UI change takes to send, and the filter
	// would hide the queue the change builds. So the filter keeps only the
	// samples of the last Interval.
	Filter     = 4
	FilterSpan = Interval

	// BaseBucket and BaseBuckets are the base delay's history: the lowest
	// sample of each 5 s bucket over the last six, so the base is the
	// lowest delay of the last 25 to 30 s [D]. RFC 6817 §2.4.2 and §2.5
	// keep one minimum per minute over ten minutes (BASE_HISTORY), against
	// clock drift and route changes. A round trip has no clock drift, and
	// roams are common on our profiles, so the history is shorter: after a
	// roam to a longer path the pacer sees the extra delay as a queue and
	// runs slowly until the old base has left the history.
	BaseBucket  = 5 * time.Second
	BaseBuckets = 6

	// Active is how long after its last fragment the UI channel's own ack
	// may still grow the rate [D]: SSP's ack delay (100 ms) plus a round
	// trip of up to about 400 ms. RFC 6817 §2.4.2 does not let the window
	// grow past what is in flight, so a sender cannot claim a rate it has
	// not used. Here the rate grows only on a sample that measured the UI
	// sending: one taken while a transmission is under way, or the UI
	// channel's own ack of its last transmission. A sample from the
	// terminal after the UI has stopped says nothing about the UI's rate.
	// It also bounds a busy period: a gap longer than Active starts a new
	// one.
	Active = 500 * time.Millisecond

	// FirstSlowdown is how long the UI sends without a pause before its
	// first slowdown [D]: ten Intervals. LEDBAT++ (§4.4) slows down soon
	// after its start for the same reason, and a UI that sends for less
	// than a second (one large change) never pays for it.
	FirstSlowdown = time.Second
	// SlowdownRepeat is how many slowdowns' length the UI then sends
	// before the next: LEDBAT++'s nine (§4.4), at most a tenth of the time
	// lost.
	SlowdownRepeat = 9
	// MinSlowdown and MaxSlowdown bound a slowdown [D]. It lasts two of
	// the current round trips, queue included, as LEDBAT++'s (§4.4) lasts
	// two round trips, so that the queue drains and a sample sees it
	// drained; at least Interval, so that a key is likely to be typed
	// within it on a short path (S5's typist types about 5 keys a second);
	// at most 1 s.
	MinSlowdown = Interval
	MaxSlowdown = time.Second

	// NoiseWeight and NoiseK allow for the path's own jitter [D]. The
	// noise is a moving average of how much one sample differs from the
	// one before when the UI has no queue: when it has sent nothing for
	// Active. (Not in a slowdown: a long queue is still draining then,
	// and its fall would count as jitter.) Its weight is that of
	// RFC 6298's RTTVAR (1/4 there, 1/8 here, since samples that measure
	// it are fewer). The queue the pacer counts is above base plus NoiseK
	// times the noise. RFC 6817 counts everything above the base, which on
	// a path with jitter (the train's 15 ms each way) is often more than
	// Target with no UI at all, and so holds the UI at its slowest. Jitter
	// is delay the keys meet whatever the UI does. A standing queue that
	// other traffic keeps is not jitter: it differs little from one sample
	// to the next, so the UI still gives way to it.
	NoiseWeight = 8
	NoiseK      = 2
)

// Pacer is the controller. Sample and Own feed it round trips; Gap is
// what the UI channel's sender waits before its next fragment. It is safe
// to use from several goroutines.
type Pacer struct {
	mu   sync.Mutex
	gap  time.Duration
	cur  [Filter]stamped
	ncur int
	base [BaseBuckets]bucket
	last time.Time // the last sample
	sent time.Time // the last Gap call: the UI's last fragment
	// nextSlow is when the current busy period's next slowdown is due.
	nextSlow time.Time
	// noise is the path's own jitter, and idle the last sample that
	// measured it (see NoiseWeight).
	noise, idle time.Duration

	// OnGap, if set before use, is called with each new gap: the sweep's
	// convergence measure reads it.
	OnGap func(now time.Time, gap time.Duration)
}

type stamped struct {
	at  time.Time
	rtt time.Duration
}

type bucket struct {
	start time.Time
	min   time.Duration
}

// New returns a pacer at StartGap.
func New() *Pacer { return &Pacer{gap: StartGap} }

// Gap returns the wait before the UI channel's next fragment, and notes
// that the UI is sending. Now and then it returns a slowdown in place of
// the gap.
func (p *Pacer) Gap(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sent.IsZero() || now.Sub(p.sent) > Active {
		p.nextSlow = now.Add(FirstSlowdown)
	}
	p.sent = now
	if now.Before(p.nextSlow) {
		return p.gap
	}
	d := max(MinSlowdown, min(MaxSlowdown, 2*p.current()))
	p.nextSlow = now.Add(d + SlowdownRepeat*d)
	return d
}

// Sample takes a round trip that another channel on the path measured at
// now.
func (p *Pacer) Sample(now time.Time, rtt time.Duration) { p.sample(now, rtt, false) }

// Own takes a round trip that the UI channel itself measured at now.
func (p *Pacer) Own(now time.Time, rtt time.Duration) { p.sample(now, rtt, true) }

func (p *Pacer) sample(now time.Time, rtt time.Duration, own bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.addBase(now, rtt)
	p.cur[p.ncur%Filter] = stamped{now, rtt}
	p.ncur++
	base := p.baseDelay()
	// The datagram this sample timed left about one round trip ago; if
	// the UI had sent nothing for Active then, its queue was empty and the
	// sample is the path's own delay.
	if left := now.Add(-rtt); p.sent.IsZero() || left.Sub(p.sent) > Active {
		if p.idle > 0 {
			p.noise += ((rtt - p.idle).Abs() - p.noise) / NoiseWeight
		}
		p.idle = rtt
	}
	queue := p.current() - base - NoiseK*p.noise

	// The control law: off is how far below target the queue is, as a
	// fraction of target, from 1 (no queue) to -1 (a queue of twice
	// target or more), as RFC 6817 §2.4.1's off_target is. Over one
	// Interval, off = 1 doubles the rate and off = -1 halves it.
	off := max(-1, min(1, float64(Target-queue)/float64(Target)))
	since := now.Sub(p.sent)
	sending := !p.sent.IsZero() && (since <= p.gap+Target || own && since <= Active)
	if off > 0 && !sending {
		off = 0 // see Active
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

// current is the current delay: the lowest of the newest Filter samples
// within FilterSpan of the newest, or Interval before any.
func (p *Pacer) current() time.Duration {
	if p.ncur == 0 {
		return Interval
	}
	newest := p.cur[(p.ncur-1)%Filter]
	c := newest.rtt
	for _, s := range p.cur[:min(p.ncur, Filter)] {
		if newest.at.Sub(s.at) <= FilterSpan {
			c = min(c, s.rtt)
		}
	}
	return c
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
