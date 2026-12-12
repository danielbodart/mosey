package sim

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// The convergence measure (round 3): how long separate-ledbat's pacer
// takes to come back to its rate after the path changes. The path is
// 20 ms each way under a 1 Mbit/s limit; the hostile workload keeps the
// UI sending. At stepUp the path grows to 60 ms each way, as after a roam
// to a longer route; at outage it is cut for 5 s; at stepDown it goes
// back to 20 ms.
const (
	stepUp, outageAt, stepDown = 2 * time.Minute, 4 * time.Minute, 6 * time.Minute
	convergeOutage             = 5 * time.Second
	convergeRun                = 8 * time.Minute
)

func convergeProfile() netsim.Profile {
	return netsim.Profile{
		Name:   "converge",
		Source: "S14 round 3 [D]",
		Setup: func(n *netsim.Network, client, server *netsim.Host, _ *netsim.Conn) {
			p := netsim.LinkParams{Delay: 20 * time.Millisecond, MTU: netsim.ProfileMTU,
				Outages: []netsim.Window{{Start: outageAt, End: outageAt + convergeOutage}}}
			up, down := n.Connect(client, server, p), n.Connect(server, client, p)
			set := func(d time.Duration) func() {
				return func() {
					q := p
					q.Delay = d
					up.SetParams(q)
					down.SetParams(q)
				}
			}
			time.AfterFunc(stepUp, set(60*time.Millisecond))
			time.AfterFunc(stepDown, set(20*time.Millisecond))
		},
	}
}

type gapAt struct {
	at  time.Duration // since the network began
	gap time.Duration
}

// medianGap is the median gap in force over [from, to), by time: the
// gap of each 10 ms tick.
func medianGap(trace []gapAt, from, to time.Duration) time.Duration {
	var gaps []time.Duration
	i := 0
	cur := trace[0].gap
	for t := from; t < to; t += 10 * time.Millisecond {
		for i < len(trace) && trace[i].at <= t {
			cur = trace[i].gap
			i++
		}
		gaps = append(gaps, cur)
	}
	slices.Sort(gaps)
	return gaps[len(gaps)/2]
}

// settle is how long after event the median gap of a 5 s window first
// comes within 25% of before, the median of the 60 s before event, or -1
// if it never does before limit.
func settle(trace []gapAt, event, limit, before time.Duration) time.Duration {
	for t := event; t+5*time.Second <= limit; t += 100 * time.Millisecond {
		if medianGap(trace, t, t+5*time.Second) <= before*5/4 {
			return t - event
		}
	}
	return -1
}

// convergence runs the measure for seeds and returns a markdown section.
func convergence(t *testing.T, seeds int) string {
	var b strings.Builder
	b.WriteString("\n## How fast separate-ledbat comes back after the path changes\n\n")
	fmt.Fprintf(&b, "One run per seed of the hostile workload, log-normal typist, on a path of 20 ms each way under a 1 Mbit/s limit. At %v the path grows to 60 ms each way (a roam to a longer route); at %v it is cut for %v; at %v it goes back to 20 ms. "+
		"\"Settles\" is how long after the event the median gap of a 5 s window first comes within 25%% of the median gap of the 60 s before the event; \"slowest\" is the longest gap in the 30 s after it.\n\n", stepUp, outageAt, convergeOutage, stepDown)
	b.WriteString("| seed | gap before | longer path: settles | slowest | outage: settles | slowest | shorter path: settles | slowest |\n|---|---|---|---|---|---|---|---|\n")
	for seed := uint64(1); seed <= uint64(seeds); seed++ {
		var mu sync.Mutex
		var trace []gapAt
		t.Run(fmt.Sprintf("converge/%d", seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				cfg := Config{Profile: convergeProfile(), Rate: 1_000_000, Design: SeparateLedbat, Workload: Hostile, Typist: LogNormal,
					Seed: seed, Duration: convergeRun - Warmup,
					OnGap: func(now time.Time, gap time.Duration) {
						mu.Lock()
						defer mu.Unlock()
						trace = append(trace, gapAt{now.Sub(began), gap})
					}}
				if _, err := Run(cfg); err != nil {
					t.Fatal(err)
				}
			})
		})
		if len(trace) == 0 {
			t.Fatalf("seed %d: the pacer never changed its gap", seed)
		}
		row := fmt.Sprintf("| %d |", seed)
		for i, ev := range []time.Duration{stepUp, outageAt, stepDown} {
			before := medianGap(trace, ev-time.Minute, ev)
			if i == 0 {
				row += fmt.Sprintf(" %v |", before.Round(100*time.Microsecond))
			}
			s := settle(trace, ev, convergeRun, before)
			worst := time.Duration(0)
			for _, g := range trace {
				if g.at >= ev && g.at < ev+30*time.Second {
					worst = max(worst, g.gap)
				}
			}
			ss := "never"
			if s >= 0 {
				ss = s.Round(100 * time.Millisecond).String()
			}
			row += fmt.Sprintf(" %s | %v |", ss, worst.Round(time.Millisecond))
		}
		b.WriteString(row + "\n")
	}
	return b.String()
}

// TestTheConvergenceMeasureRuns runs the convergence measure for one seed,
// so that `go test ./...` shows it works; TestRound3 runs it for more.
func TestTheConvergenceMeasureRuns(t *testing.T) {
	md := convergence(t, 1)
	if !strings.Contains(md, "| 1 |") {
		t.Fatalf("no row for seed 1 in:\n%s", md)
	}
	t.Log(md)
}
