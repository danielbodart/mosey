package sim

import (
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

func inFlight(keys []Key) int {
	n := 0
	for _, k := range keys {
		if k.InFlight && !k.Outage {
			n++
		}
	}
	return n
}

// TestEveryDesignLeavesOutTheSameKeys holds F3 of the round-1 review: the
// outage filter reads the time of typing alone, so for one seed and one
// typist each design has the same keys, and the same of them in outages.
func TestEveryDesignLeavesOutTheSameKeys(t *testing.T) {
	var want []Key
	outages := 0
	for _, d := range []Design{Terminal, Separate, SeparatePaced, SharedNoFit} {
		cfg := Config{Profile: Calm(netsim.Train()), Design: d, Workload: Hostile, Typist: LogNormal, Seed: 2, Duration: 5 * time.Minute}
		var res Result
		synctest.Test(t, func(t *testing.T) {
			var err error
			if res, err = Run(cfg); err != nil {
				t.Fatal(err)
			}
		})
		if want == nil {
			want = res.Keys
			for _, k := range want {
				if k.Outage {
					outages++
				}
			}
			continue
		}
		if len(res.Keys) != len(want) {
			t.Fatalf("%s has %d keys, terminal %d", d, len(res.Keys), len(want))
		}
		for i, k := range res.Keys {
			if k.At != want[i].At || k.Outage != want[i].Outage {
				t.Fatalf("%s key %d: typed at %v, outage %v; terminal's at %v, outage %v", d, i, k.At, k.Outage, want[i].At, want[i].Outage)
			}
		}
	}
	if outages == 0 {
		t.Error("no key fell in an outage in five minutes of the train: the test shows nothing")
	}
}

func TestTheCalmProfileHasNoDelaySpikesAndKeepsTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(1)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		cc, err := ch.Listen(netip.MustParseAddrPort("10.0.0.2:1"))
		if err != nil {
			t.Fatal(err)
		}
		p := Calm(netsim.HotelWifi())
		p.Setup(n, ch, sh, cc)
		for _, l := range []*netsim.Link{n.Link(ch, sh), n.Link(sh, ch)} {
			q := l.Params()
			if q.Spikes != nil {
				t.Errorf("%s has delay spikes", l.Name())
			}
			if q.GE == nil || len(q.Outages) == 0 || q.Jitter == 0 {
				t.Errorf("%s lost its loss, outages or jitter", l.Name())
			}
		}
		if p.Name != "hotel-wifi-calm" {
			t.Errorf("name %q", p.Name)
		}
	})
}

func TestATraceGapOfASecondIsAnOutageInEachCycle(t *testing.T) {
	trace, err := netsim.LoadTrace(strings.NewReader("0\n10\n20\n1520\n1530\n2000\n"))
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(1)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		l := netsim.LinkParams{MTU: netsim.ProfileMTU, Trace: trace}
		n.Connect(ch, sh, l)
		n.Connect(sh, ch, netsim.LinkParams{MTU: netsim.ProfileMTU})
		ws := outageWindows(n, ch, sh, 5*time.Second)
		want := []netsim.Window{
			{Start: 20 * time.Millisecond, End: 1520 * time.Millisecond},
			{Start: 2020 * time.Millisecond, End: 3520 * time.Millisecond},
			{Start: 4020 * time.Millisecond, End: 5520 * time.Millisecond},
		}
		if len(ws) != len(want) {
			t.Fatalf("windows %v, want %v", ws, want)
		}
		for i := range want {
			if ws[i] != want[i] {
				t.Errorf("window %d is %v, want %v", i, ws[i], want[i])
			}
		}
	})
}
