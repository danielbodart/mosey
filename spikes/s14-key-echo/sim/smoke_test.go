package sim

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// TestSmoke runs every design and workload for one virtual minute on lan
// and hotel-wifi, one seed, so that `go test ./...` shows the whole run
// works. The full sweeps are TestSweep and TestRound3, under S14_FULL=1
// and S14_ROUND3=1.
func TestSmoke(t *testing.T) {
	profiles := []netsim.Profile{netsim.LAN(), netsim.HotelWifi()}
	for _, p := range profiles {
		for _, rate := range []int{0, 1_000_000, 256_000} {
			for _, d := range allDesigns {
				for _, wl := range Workloads {
					if d == Terminal && wl != None && wl != Flood {
						continue
					}
					cfg := Config{Profile: p, Rate: rate, Design: d, Hold: Reference.Hold, Starve: Reference.Starve,
						Workload: wl, Typist: LogNormal, Seed: 1, Duration: time.Minute}
					t.Run(fmt.Sprintf("%s/%d/%s/%s", p.Name, rate, d, wl), func(t *testing.T) {
						t.Parallel()
						var res Result
						synctest.Test(t, func(t *testing.T) {
							var err error
							res, err = Run(cfg)
							if err != nil {
								t.Fatal(err)
							}
						})
						checkSmoke(t, cfg, res)
					})
				}
			}
		}
	}
}

func checkSmoke(t *testing.T, cfg Config, res Result) {
	t.Helper()
	if len(res.Keys) < 100 {
		t.Errorf("%d keys in a minute, want the typist's 150 or so", len(res.Keys))
	}
	lost := 0
	for _, k := range res.Keys {
		if k.Lost {
			lost++
		}
	}
	if lost > 0 {
		t.Errorf("%d keys never echoed", lost)
	}
	if cfg.Design != Terminal && len(cfg.changes()) > 0 && res.UIHeld == 0 {
		t.Errorf("the client held none of %d surface changes", res.UIChanges)
	}
	s := summarise(res.Keys, func(k Key) bool { return !k.Outage })
	t.Logf("keys %d p50 %v p95 %v p99 %v; in flight %d, collisions %d/%d; ui %d/%d; down %d B, up %d B, dropped %d; %+v",
		s.n, s.p50, s.p95, s.p99, inFlight(res.Keys), res.Collisions, res.BigChanges, res.UIHeld, res.UIChanges, res.DownBytes, res.UpBytes, res.Dropped, res.Server)
}
