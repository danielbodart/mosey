package netsim

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// everyProfile is Profiles() and the latency gate's own, for the tests
// that hold for any profile.
func everyProfile() []Profile {
	return append(Profiles(), GateProfiles()...)
}

// gateRates are the nominal rates of the gate profiles, each way
// (ui.md §3.9).
var gateRates = map[string]float64{
	"train-1mbit": 1_000_000,
	"train-256k":  256_000,
}

// capacityOf is the link from client to server that the profile sets up,
// with only its capacity and propagation kept: the trace, the queue, the
// delay and the MTU. Without loss, outages, jitter and spikes, what it
// delivers shows the capacity alone.
func capacityOf(t *testing.T, p Profile) LinkParams {
	t.Helper()
	var l LinkParams
	synctest.Test(t, func(t *testing.T) {
		n, _, _ := onProfile(t, 1, p)
		l = n.order[0].Params() // Setup connects client->server first
		if back := n.order[1].Params(); back.Trace != l.Trace || back.QueueBytes != l.QueueBytes {
			t.Errorf("server->client has trace %p and queue %d, client->server %p and %d",
				back.Trace, back.QueueBytes, l.Trace, l.QueueBytes)
		}
	})
	if l.Trace == nil {
		t.Fatalf("%s has no trace", p.Name)
	}
	return LinkParams{Trace: l.Trace, QueueBytes: l.QueueBytes, Delay: l.Delay, MTU: l.MTU}
}

func TestTheGateProfilesAreNotInProfiles(t *testing.T) {
	in := map[string]bool{}
	for _, p := range Profiles() {
		in[p.Name] = true
	}
	gate := GateProfiles()
	if len(gate) != len(gateRates) {
		t.Errorf("%d gate profiles, want %d", len(gate), len(gateRates))
	}
	for _, p := range gate {
		if in[p.Name] {
			t.Errorf("%s is in Profiles()", p.Name)
		}
		if _, ok := gateRates[p.Name]; !ok {
			t.Errorf("gate profile %s has no nominal rate here", p.Name)
		}
	}
}

func TestEachGateProfileHasA32KiBQueueAndTheNominalMeanRate(t *testing.T) {
	if GateQueueBytes != 32*1024 {
		t.Errorf("GateQueueBytes is %d, want 32 KiB (S14 §4.2)", GateQueueBytes)
	}
	for _, p := range GateProfiles() {
		t.Run(p.Name, func(t *testing.T) {
			l := capacityOf(t, p)
			if l.QueueBytes != GateQueueBytes {
				t.Errorf("queue %d B, want %d", l.QueueBytes, GateQueueBytes)
			}
			if got, want := l.Trace.MeanBitrate(), gateRates[p.Name]; math.Abs(got-want) > 1e-6*want {
				t.Errorf("trace's mean rate %.3f bit/s, want %.0f", got, want)
			}
		})
	}
}

func TestTheGateProfilesDeliverAtTheirRate(t *testing.T) {
	const (
		size   = 1232 // wire.MaxDatagram: SSP's full fragments
		every  = time.Millisecond
		offer  = 20 * time.Second
		from   = 5 * time.Second // the queue is long full by then
		window = 10 * time.Second
	)
	for _, p := range GateProfiles() {
		t.Run(p.Name, func(t *testing.T) {
			l := capacityOf(t, p)
			synctest.Test(t, func(t *testing.T) {
				// About 9.9 Mbit/s offered [derived], ten times the
				// fastest gate rate, so the queue never empties and every
				// opportunity is used.
				n, a, b := pair(t, 1, l, LinkParams{})
				received := collect(b)
				for range offer / every {
					a.WriteToAddrPort(make([]byte, size), addrB)
					time.Sleep(every)
				}
				time.Sleep(time.Second)
				st := n.Stats()["a->b"]
				n.Close()
				bytes := 0
				for _, r := range received() {
					if r.at >= from && r.at < from+window {
						bytes += len(r.data)
					}
				}
				got := float64(bytes) * 8 / window.Seconds()
				want := gateRates[p.Name]
				t.Logf("%s: %.0f bit/s delivered, %d dropped at the queue", p.Name, got, st.DroppedQueue)
				// One datagram more or less in the window is the
				// measure's own grain: under 0.4% at 256 kbit/s [derived:
				// 1,232 × 8 bits over 10 s, against 256 kbit/s]. 1% leaves
				// room for it.
				if math.Abs(got-want) > 0.01*want {
					t.Errorf("delivered %.0f bit/s, want %.0f within 1%%", got, want)
				}
				if st.DroppedQueue == 0 {
					t.Error("nothing was dropped at the queue, so the offer did not fill it")
				}
			})
		})
	}
}

func TestEachGateProfilesQueueDropsBeyond32KiB(t *testing.T) {
	for _, p := range GateProfiles() {
		t.Run(p.Name, func(t *testing.T) {
			l := capacityOf(t, p)
			synctest.Test(t, func(t *testing.T) {
				// All at once, before the first opportunity: 32 datagrams
				// of 1 KiB fill the queue exactly, and the rest are
				// dropped.
				n, a, b := pair(t, 1, l, LinkParams{})
				received := collect(b)
				for range 40 {
					a.WriteToAddrPort(make([]byte, 1024), addrB)
				}
				time.Sleep(10 * time.Second)
				st := n.Stats()["a->b"]
				n.Close()
				if got := len(received()); got != 32 {
					t.Errorf("%d delivered, want 32", got)
				}
				if st.DroppedQueue != 8 {
					t.Errorf("%d dropped at the queue, want 8: %+v", st.DroppedQueue, st)
				}
			})
			synctest.Test(t, func(t *testing.T) {
				// 64 datagrams of 512 bytes are also 32 KiB, so all of
				// them fit. A queue that counted 32 datagrams, not
				// bytes, would drop half.
				n, a, b := pair(t, 1, l, LinkParams{})
				received := collect(b)
				for range 64 {
					a.WriteToAddrPort(make([]byte, 512), addrB)
				}
				time.Sleep(10 * time.Second)
				st := n.Stats()["a->b"]
				n.Close()
				if got := len(received()); got != 64 {
					t.Errorf("%d delivered, want 64", got)
				}
				if st.DroppedQueue != 0 {
					t.Errorf("%d dropped at the queue, want 0: %+v", st.DroppedQueue, st)
				}
			})
		})
	}
}

func TestAGateProfileHasTrainsOutagesAndRoams(t *testing.T) {
	for _, p := range GateProfiles() {
		t.Run(p.Name, func(t *testing.T) {
			if scripted(t, 1, p) != scripted(t, 1, Train()) {
				t.Error("the same seed scripted other events than train's")
			}
		})
	}
}

func TestAConstantTracesOpportunitiesAreEvenlySpaced(t *testing.T) {
	for _, rate := range []int{1_000_000, 256_000, 64_000, 3_000_000, 7} {
		tr := constantTrace(rate)
		if got := tr.MeanBitrate(); math.Abs(got-float64(rate)) > 1e-6*float64(rate) {
			t.Errorf("%d bit/s: mean %.3f", rate, got)
		}
		// The exact gap, and every gap within 1 ms of it, the cycle's
		// wrap included.
		gap := float64(OpportunityBytes*8) / float64(rate) * 1000 // ms
		prev := 0.0
		for i := range tr.Len() {
			at := float64(tr.opps[i])
			if math.Abs(at-prev-gap) >= 1 {
				t.Errorf("%d bit/s: opportunity %d at %v ms, %v after the last; the even gap is %.3f ms",
					rate, i, at, at-prev, gap)
			}
			prev = at
		}
		if got := float64(tr.period); got != prev {
			t.Errorf("%d bit/s: period %v ms, last opportunity at %v ms", rate, got, prev)
		}
	}
}

func TestAConstantTracesCycleIsTheShortestWholeNumberOfMilliseconds(t *testing.T) {
	tr := constantTrace(1_000_000)
	if tr.Len() != 1 || tr.Duration() != 12*time.Millisecond {
		t.Errorf("1 Mbit/s: %d opportunities in %v, want 1 in 12ms", tr.Len(), tr.Duration())
	}
	tr = constantTrace(256_000)
	if tr.Len() != 8 || tr.Duration() != 375*time.Millisecond {
		t.Errorf("256 kbit/s: %d opportunities in %v, want 8 in 375ms", tr.Len(), tr.Duration())
	}
}
