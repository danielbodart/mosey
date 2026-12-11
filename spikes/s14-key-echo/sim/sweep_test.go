package sim

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// spec is one cell of the sweep but its profile, rate and typist.
type spec struct {
	design       Design
	hold, starve time.Duration
	workload     Workload
}

// sweepDesigns are the designs of round 2 (Dan, 2026-12-11): the three
// under decision, and the two shared ones as references, shared-fit at
// one hold and one starve time only.
var sweepDesigns = []Design{Terminal, Separate, SeparatePaced, SharedNoFit, SharedFit}

// sweepSpecs is each design with each workload. The terminal design has
// no UI, so it runs with none and with the flood (terminal output only
// there). The flood comes first, so the longest runs start first.
func sweepSpecs() []spec {
	var flood, rest []spec
	for _, d := range sweepDesigns {
		for _, w := range Workloads {
			if d == Terminal && w != None && w != Flood {
				continue
			}
			s := spec{design: d, workload: w}
			if d == SharedFit {
				s.hold, s.starve = Reference.Hold, Reference.Starve
			}
			if w == Flood {
				flood = append(flood, s)
			} else {
				rest = append(rest, s)
			}
		}
	}
	return append(flood, rest...)
}

// sweepProfiles are netsim's profiles as they are, then the calm
// variants of the three whose delay spikes netsim draws for each packet
// (F1 of the round-1 review).
func sweepProfiles() []netsim.Profile {
	ps := netsim.Profiles()
	for _, p := range []netsim.Profile{netsim.HotelWifi(), netsim.Train(), netsim.HSR()} {
		ps = append(ps, Calm(p))
	}
	return ps
}

// floodRuns says whether the sweep runs the flood for this typist and
// profile [D]: one flood run costs about 40 times the CPU of another
// workload (each line that scrolls is a history line in every version),
// so it runs for the log-normal typist on the decision profiles only. It
// asks whether a busy terminal changes the picture, not how each typist
// meets it.
func floodRuns(typist string, profile string) bool {
	return typist == LogNormal.Name && Decision(profile)
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// TestSweep is S14's measurement: S5's method, 10 seeds of 20 virtual
// minutes on each profile, pooled, at each profile's own rate and at
// 1 Mbit/s each way, for every cell of sweepSpecs and every typist. It
// runs only with S14_FULL=1, and writes results/sweep.md and
// results/sweep.csv (or to S14_OUT). S14_SEEDS and S14_MINUTES change the
// size for a trial.
//
//	S14_FULL=1 mise exec -- go test ./sim -run TestSweep -timeout 0
func TestSweep(t *testing.T) {
	if os.Getenv("S14_FULL") == "" {
		t.Skip("the full sweep runs with S14_FULL=1")
	}
	// The runs make much short-lived garbage (screen diffs, history
	// lines); a larger heap goal trades memory, of which there is plenty,
	// for time.
	debug.SetGCPercent(400)
	seeds := envInt("S14_SEEDS", 10)
	minutes := envInt("S14_MINUTES", 20)
	out := os.Getenv("S14_OUT")
	if out == "" {
		out = "../results"
	}
	// Outside the bubble: it may fetch a trace (netsim.Profiles).
	profiles := sweepProfiles()
	typists := []TypistSource{LogNormal}
	recorded, err := LoadRecordings("../recordings")
	if err != nil {
		t.Fatal(err)
	}
	typists = append(typists, recorded...)
	rates := []int{0, 1_000_000}

	var mu sync.Mutex
	pools := map[Cell]*Pool{}
	began := time.Now()
	t.Run("runs", func(t *testing.T) {
		for _, sp := range sweepSpecs() {
			for _, ty := range typists {
				for _, p := range profiles {
					if sp.workload == Flood && !floodRuns(ty.Name, p.Name) {
						continue
					}
					for _, rate := range rates {
						for seed := uint64(1); seed <= uint64(seeds); seed++ {
							cfg := Config{Profile: p, Rate: rate, Design: sp.design, Hold: sp.hold, Starve: sp.starve,
								Workload: sp.workload, Typist: ty, Seed: seed, Duration: time.Duration(minutes) * time.Minute}
							cell := Cell{Typist: ty.Name, Profile: p.Name, Rate: rate, Design: sp.design, Hold: sp.hold, Starve: sp.starve, Workload: sp.workload}
							name := fmt.Sprintf("%s/%s/%s/%s/%s/%d", ty.Name, p.Name, strings.ReplaceAll(rateName(rate), " ", ""), sp.design, sp.workload, seed)
							t.Run(name, func(t *testing.T) {
								t.Parallel()
								var res Result
								synctest.Test(t, func(t *testing.T) {
									var err error
									res, err = Run(cfg)
									if err != nil {
										t.Fatal(err)
									}
								})
								mu.Lock()
								defer mu.Unlock()
								pool := pools[cell]
								if pool == nil {
									pool = &Pool{Cell: cell}
									pools[cell] = pool
								}
								pool.Add(res)
							})
						}
					}
				}
			}
		}
	})
	if t.Failed() {
		return
	}
	var rows []Row
	for _, p := range pools {
		rows = append(rows, p.Row())
	}
	var names, typistNames []string
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	for _, ty := range typists {
		typistNames = append(typistNames, ty.Name)
	}
	SortRows(rows, typistNames, names)

	recNote := fmt.Sprintf("The recorded typists replay `recordings/*.tsv` by blocks: whole runs of reads split at gaps of %v or more, with the pauses between drawn from the recording's pauses up to %v.", RunBreak, MaxPause)
	if len(recorded) == 0 {
		recNote = "No recordings were present in `recordings/`, so the run used S5's log-normal typist only."
	}
	commit, _ := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	intro := fmt.Sprintf(`# Spike S14: key-echo latency with a GUI surface, results (round 2)

Made by `+"`S14_FULL=1 go test ./sim -run TestSweep -timeout 0`"+` at commit %s on %s, in %v of wall time on %d CPUs.
It measures; it does not pass or fail (docs/spec/ui.md §3.9).

- Method: S5's (S5 FINDINGS §3): %d seeds × %d virtual minutes for each cell, pooled; the same seeds and keys for every design.
- Profiles: %s. Each runs as it is and with a %s limit each way in the spike's own datagram adapter (drop-tail queue of %d bytes [D]). The calm profiles have no delay spikes (sim.Calm).
- Typists: %s. %s
- Designs: terminal (design 1); separate (design 3, the UI on its own SSP instance on the same UDP path); separate-paced (design 3, the UI channel sends one fragment each %v); shared-nofit (design 2, numbered whole) and shared-fit (design 2 with the fit, UIHold %v, UIStarve %v) as references.
- Workloads: none; progress (33 B each 200 ms); list (4,096 B each 2 s); large (16,384 B each 10 s); hostile (16,384 B each 10 ms); flood (the terminal prints without a stop, flow-controlled as screen.md §2.5, and the large surface), for the log-normal typist on the decision profiles only.
- Keys: one read of the keyboard is one key; its latency is from the read at the client until the client holds a screen that counts it.
- Outage keys: every key typed from %v before an outage of at least %v (scripted, or a gap in a Mahimahi trace) to its end. They depend on the time of typing alone, so each design leaves out the same keys.
`, strings.TrimSpace(string(commit)), time.Now().Format("2006-01-02"), time.Since(began).Round(time.Second), runtime.NumCPU(),
		seeds, minutes, strings.Join(names, ", "), rateName(rates[1]), QueueBytes, strings.Join(typistNames, ", "), recNote,
		UIFragmentGap, Reference.Hold, Reference.Starve, OutageLead, MinOutage)

	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var md, cs bytes.Buffer
	if err := WriteMarkdown(&md, rows, intro); err != nil {
		t.Fatal(err)
	}
	if err := WriteCSV(&cs, rows); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"sweep.md": md.Bytes(), "sweep.csv": cs.Bytes()} {
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("wrote %s", out)
}
