package ledbat

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

// feed sends the pacer one fragment and one sample of rtt every step for
// d, from at, and returns the time after the last.
func feed(p *Pacer, at time.Time, d, step, rtt time.Duration, sending bool) time.Time {
	for end := at.Add(d); at.Before(end); at = at.Add(step) {
		if sending {
			p.Gap(at)
		}
		p.Sample(at, rtt)
	}
	return at
}

func near(got, want time.Duration) bool {
	return got > want*95/100 && got < want*105/100
}

func TestNoQueueDoublesTheRateEachIntervalWhileSending(t *testing.T) {
	p := New()
	// The first sample sets the base, finds no queue and counts as a whole
	// Interval: the gap halves.
	p.Gap(t0)
	p.Sample(t0, 50*time.Millisecond)
	if got := p.CurrentGap(); !near(got, StartGap/2) {
		t.Fatalf("gap after the first sample = %v, want about %v", got, StartGap/2)
	}
	// Ten more, 10 ms apart, are one more Interval.
	feed(p, t0.Add(10*time.Millisecond), Interval, 10*time.Millisecond, 50*time.Millisecond, true)
	if got := p.CurrentGap(); !near(got, StartGap/4) {
		t.Errorf("gap after one more interval = %v, want about %v", got, StartGap/4)
	}
	feed(p, t0.Add(time.Second), time.Second, 10*time.Millisecond, 50*time.Millisecond, true)
	if got := p.CurrentGap(); got != MinGap {
		t.Errorf("gap after a second more with no queue = %v, want the floor %v", got, MinGap)
	}
}

func TestAQueueOfTwiceTargetHalvesTheRateEachInterval(t *testing.T) {
	p := New()
	at := feed(p, t0, 50*time.Millisecond, 10*time.Millisecond, 50*time.Millisecond, true)
	before := p.CurrentGap()
	// A second later, past the filter's span: the first sample counts as
	// a whole Interval.
	at = at.Add(time.Second)
	p.Gap(at)
	p.Sample(at, 50*time.Millisecond+2*Target)
	if got := p.CurrentGap(); !near(got, 2*before) {
		t.Fatalf("gap after one interval's sample at twice target = %v, want about %v", got, 2*before)
	}
	// Ten more, 10 ms apart, are one more Interval.
	feed(p, at.Add(10*time.Millisecond), Interval, 10*time.Millisecond, 50*time.Millisecond+2*Target, true)
	if got := p.CurrentGap(); !near(got, 4*before) {
		t.Errorf("gap after one more interval at twice target = %v, want about %v", got, 4*before)
	}
}

func TestAQueueAtTargetHoldsTheRate(t *testing.T) {
	p := New()
	p.Sample(t0, 50*time.Millisecond)
	feed(p, t0.Add(10*time.Millisecond), 50*time.Millisecond, 10*time.Millisecond, 50*time.Millisecond+Target, true)
	before := p.CurrentGap()
	feed(p, t0.Add(time.Second), time.Second, 10*time.Millisecond, 50*time.Millisecond+Target, true)
	if got := p.CurrentGap(); got != before {
		t.Errorf("gap moved from %v to %v with the queue at target", before, got)
	}
}

func TestAnIdleSenderDoesNotGrowItsRate(t *testing.T) {
	p := New()
	feed(p, t0, 10*time.Second, 10*time.Millisecond, 50*time.Millisecond, false)
	if got := p.CurrentGap(); got != StartGap {
		t.Errorf("gap after 10 s idle with no queue = %v, want %v unchanged", got, StartGap)
	}
}

func TestAnIdleSenderStillSlowsForAQueue(t *testing.T) {
	p := New()
	p.Sample(t0, 50*time.Millisecond)
	feed(p, t0.Add(10*time.Millisecond), time.Second, 10*time.Millisecond, 50*time.Millisecond+3*Target, false)
	if got := p.CurrentGap(); got != MaxGap {
		t.Errorf("gap after 1 s of a queue of three times target = %v, want the ceiling %v", got, MaxGap)
	}
}

func TestOneLateSampleAmongFourIsFilteredOut(t *testing.T) {
	p := New()
	at := feed(p, t0, 50*time.Millisecond, 10*time.Millisecond, 50*time.Millisecond, true)
	before := p.CurrentGap()
	p.Gap(at)
	p.Sample(at, 50*time.Millisecond+10*Target)
	if got := p.CurrentGap(); got > before {
		t.Errorf("one late sample made the gap %v from %v", got, before)
	}
}

func TestAfterAPathGetsLongerTheBaseCatchesUpWithinItsHistory(t *testing.T) {
	p := New()
	at := feed(p, t0, 10*time.Second, 20*time.Millisecond, 40*time.Millisecond, true)
	// The path's round trip grows by 80 ms, as after a roam: the pacer
	// takes it for a queue and slows to its ceiling.
	at = feed(p, at, time.Second, 20*time.Millisecond, 120*time.Millisecond, true)
	if got := p.CurrentGap(); got != MaxGap {
		t.Fatalf("gap a second after the path grew = %v, want the ceiling %v", got, MaxGap)
	}
	var back time.Duration
	for start := at; at.Sub(start) < 2*time.Minute; at = at.Add(20 * time.Millisecond) {
		p.Gap(at)
		p.Sample(at, 120*time.Millisecond)
		if p.CurrentGap() == MinGap {
			back = at.Sub(start)
			break
		}
	}
	history := BaseBucket * BaseBuckets
	if back == 0 || back > history+time.Second {
		t.Errorf("the rate came back after %v, want within the base history of %v", back, history)
	}
}

func TestATerminalSampleAfterTheUIStoppedDoesNotGrowTheRate(t *testing.T) {
	p := New()
	p.Gap(t0)
	p.Sample(t0.Add(time.Second), 50*time.Millisecond)
	if got := p.CurrentGap(); got != StartGap {
		t.Errorf("gap = %v after a terminal sample a second after the last fragment, want %v unchanged", got, StartGap)
	}
}

func TestTheUIChannelsOwnAckGrowsTheRate(t *testing.T) {
	p := New()
	p.Gap(t0)
	p.Own(t0.Add(300*time.Millisecond), 50*time.Millisecond)
	if got := p.CurrentGap(); got >= StartGap {
		t.Errorf("gap = %v after the UI's own ack with no queue, want less than %v", got, StartGap)
	}
}

func TestAUIThatSendsWithoutAPauseSlowsDownNowAndThen(t *testing.T) {
	p := New()
	var slow []time.Time
	var length time.Duration
	for at := t0; at.Before(t0.Add(10 * time.Second)); at = at.Add(10 * time.Millisecond) {
		p.Sample(at, 30*time.Millisecond)
		if g := p.Gap(at); g >= MinSlowdown {
			slow, length = append(slow, at), g
		}
	}
	if len(slow) < 2 {
		t.Fatalf("slowdowns at %v in 10 s of sending, want several", slow)
	}
	if first := slow[0].Sub(t0); first != FirstSlowdown {
		t.Errorf("first slowdown after %v, want %v", first, FirstSlowdown)
	}
	if length != MinSlowdown {
		t.Errorf("a slowdown on a 30 ms path lasts %v, want the floor %v", length, MinSlowdown)
	}
	if every := slow[1].Sub(slow[0]); every != (SlowdownRepeat+1)*length {
		t.Errorf("slowdowns %v apart, want %v", every, (SlowdownRepeat+1)*length)
	}
}

func TestAShortBurstNeverSlowsDown(t *testing.T) {
	p := New()
	for burst := range 5 {
		start := t0.Add(time.Duration(burst) * 10 * time.Second)
		for i := range 15 {
			if g := p.Gap(start.Add(time.Duration(i) * 20 * time.Millisecond)); g >= MinSlowdown {
				t.Fatalf("burst %d slowed down at fragment %d", burst, i)
			}
		}
	}
}

// jittered is 100 ms plus 0 or 30 ms in turn.
func jittered(i int) time.Duration {
	return 100*time.Millisecond + time.Duration(i%2)*30*time.Millisecond
}

func TestTheUIDoesNotGiveWayToJitterItMeasuredWhileIdle(t *testing.T) {
	p := New()
	at := t0
	for i := range 200 {
		p.Sample(at, jittered(i))
		at = at.Add(50 * time.Millisecond)
	}
	for i := range 40 {
		p.Gap(at)
		p.Sample(at, jittered(i))
		at = at.Add(10 * time.Millisecond)
	}
	if got := p.CurrentGap(); got >= StartGap {
		t.Errorf("gap = %v after sending on a path with 30 ms of jitter, want less than %v", got, StartGap)
	}
	// Without the idle samples, the same jitter is a queue above target
	// half the time, and the rate does not grow.
	q := New()
	for i := range 40 {
		q.Gap(at)
		q.Sample(at, jittered(i))
		at = at.Add(10 * time.Millisecond)
	}
	if got := q.CurrentGap(); got < p.CurrentGap() {
		t.Errorf("gap %v with no noise measured is less than %v with it", got, p.CurrentGap())
	}
}

func TestTheGapStaysWithinItsBounds(t *testing.T) {
	p := New()
	feed(p, t0, time.Minute, 5*time.Millisecond, 10*time.Millisecond, true)
	if got := p.CurrentGap(); got < MinGap {
		t.Errorf("gap %v is under the floor", got)
	}
	feed(p, t0.Add(2*time.Minute), time.Minute, 5*time.Millisecond, 10*time.Second, true)
	if got := p.CurrentGap(); got > MaxGap {
		t.Errorf("gap %v is over the ceiling", got)
	}
}
