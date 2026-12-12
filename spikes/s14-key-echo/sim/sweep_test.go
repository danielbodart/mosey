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
	"github.com/danielbodart/mosey/spikes/s14-key-echo/ledbat"
)

// spec is one cell of the sweep but its profile, rate and typist.
type spec struct {
	design       Design
	hold, starve time.Duration
	workload     Workload
}

// allDesigns is every design, for the smoke test.
var allDesigns = []Design{Terminal, Separate, SeparatePaced, SeparateLedbat, SharedNoFit, SharedFit}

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

// round3Designs are round 3's (Dan, 2026-12-12): the terminal alone, and
// the UI channel unpaced, at a fixed gap and paced by delay.
var round3Designs = []Design{Terminal, Separate, SeparatePaced, SeparateLedbat}

// round3Workloads are the UI workloads of round 3. The terminal design
// has no UI, so it runs once, with none.
var round3Workloads = []Workload{Progress, List, Large, Hostile}

func round3Specs() []spec {
	specs := []spec{{design: Terminal, workload: None}}
	for _, d := range round3Designs[1:] {
		for _, w := range round3Workloads {
			specs = append(specs, spec{design: d, workload: w})
		}
	}
	return specs
}

// round3Profiles are the decision profiles: lan, lte-driving and the
// calm variants.
func round3Profiles() []netsim.Profile {
	var ps []netsim.Profile
	for _, p := range sweepProfiles() {
		if Decision(p.Name) {
			ps = append(ps, p)
		}
	}
	return ps
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// sweepPlan is what one round runs and where it writes.
type sweepPlan struct {
	specs    []spec
	profiles []netsim.Profile
	rates    []int
	// skip, if set, leaves a cell out.
	skip func(sp spec, typist, profile string) bool
	// name is the output files' base name.
	name string
	// intro writes the top of the markdown.
	intro func(head sweepHead) string
	// extra, if set, writes more markdown after the tables.
	extra func(t *testing.T, seeds int) string
}

// sweepHead is what every intro says about the run itself.
type sweepHead struct {
	commit, date, took   string
	cpus, seeds, minutes int
	profiles, typists    []string
	recNote              string
}

// sweep runs plan with S5's method: S14_SEEDS seeds (10) of S14_MINUTES
// virtual minutes (20) for each cell, pooled, the same seeds and keys for
// every design, and writes results/<name>.md and .csv (or to S14_OUT).
func sweep(t *testing.T, plan sweepPlan) {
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
	typists := []TypistSource{LogNormal}
	recorded, err := LoadRecordings("../recordings")
	if err != nil {
		t.Fatal(err)
	}
	typists = append(typists, recorded...)

	var mu sync.Mutex
	pools := map[Cell]*Pool{}
	began := time.Now()
	t.Run("runs", func(t *testing.T) {
		for _, sp := range plan.specs {
			for _, ty := range typists {
				for _, p := range plan.profiles {
					if plan.skip != nil && plan.skip(sp, ty.Name, p.Name) {
						continue
					}
					for _, rate := range plan.rates {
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
	for _, p := range plan.profiles {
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
	intro := plan.intro(sweepHead{
		commit: strings.TrimSpace(string(commit)), date: time.Now().Format("2006-01-02"), took: time.Since(began).Round(time.Second).String(),
		cpus: runtime.NumCPU(), seeds: seeds, minutes: minutes, profiles: names, typists: typistNames, recNote: recNote,
	})
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var md, cs bytes.Buffer
	if err := WriteMarkdown(&md, rows, intro); err != nil {
		t.Fatal(err)
	}
	if plan.extra != nil {
		md.WriteString(plan.extra(t, seeds))
	}
	if err := WriteCSV(&cs, rows); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{plan.name + ".md": md.Bytes(), plan.name + ".csv": cs.Bytes()} {
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("wrote %s/%s.*", out, plan.name)
}

// TestSweep is S14's round-2 measurement: every profile, at its own rate
// and at 1 Mbit/s each way, for every cell of sweepSpecs and every
// typist. It runs only with S14_FULL=1, and writes results/sweep.md and
// results/sweep.csv.
//
//	S14_FULL=1 mise exec -- go test ./sim -run 'TestSweep$' -timeout 0
func TestSweep(t *testing.T) {
	if os.Getenv("S14_FULL") == "" {
		t.Skip("the full sweep runs with S14_FULL=1")
	}
	rates := []int{0, 1_000_000}
	sweep(t, sweepPlan{
		specs:    sweepSpecs(),
		profiles: sweepProfiles(), // outside the bubble: it may fetch a trace
		rates:    rates,
		skip: func(sp spec, typist, profile string) bool {
			return sp.workload == Flood && !floodRuns(typist, profile)
		},
		name: "sweep",
		intro: func(h sweepHead) string {
			return fmt.Sprintf(`# Spike S14: key-echo latency with a GUI surface, results (round 2)

Made by `+"`S14_FULL=1 go test ./sim -run TestSweep -timeout 0`"+` at commit %s on %s, in %v of wall time on %d CPUs.
It measures; it does not pass or fail (docs/spec/ui.md §3.9).

- Method: S5's (S5 FINDINGS §3): %d seeds × %d virtual minutes for each cell, pooled; the same seeds and keys for every design.
- Profiles: %s. Each runs as it is and with a %s limit each way in the spike's own datagram adapter (drop-tail queue of %d bytes [D]). The calm profiles have no delay spikes (sim.Calm).
- Typists: %s. %s
- Designs: terminal (design 1); separate (design 3, the UI on its own SSP instance on the same UDP path); separate-paced (design 3, the UI channel sends one fragment each %v); shared-nofit (design 2, numbered whole) and shared-fit (design 2 with the fit, UIHold %v, UIStarve %v) as references.
- Workloads: none; progress (33 B each 200 ms); list (4,096 B each 2 s); large (16,384 B each 10 s); hostile (16,384 B each 10 ms); flood (the terminal prints without a stop, flow-controlled as screen.md §2.5, and the large surface), for the log-normal typist on the decision profiles only.
- Keys: one read of the keyboard is one key; its latency is from the read at the client until the client holds a screen that counts it.
- Outage keys: every key typed from %v before an outage of at least %v (scripted, or a gap in a Mahimahi trace) to its end. They depend on the time of typing alone, so each design leaves out the same keys.
`, h.commit, h.date, h.took, h.cpus,
				h.seeds, h.minutes, strings.Join(h.profiles, ", "), rateName(rates[1]), QueueBytes, strings.Join(h.typists, ", "), h.recNote,
				UIFragmentGap, Reference.Hold, Reference.Starve, OutageLead, MinOutage)
		},
	})
}

// TestRound3 is S14's round-3 measurement (Dan, 2026-12-12): the
// decision profiles at their own rate, 1 Mbit/s and 256 kbit/s each way,
// for the terminal and the three UI channel senders. 256 kbit/s is under
// separate-paced's fixed 504 kbit/s, to show that rate's weakness. It
// runs only with S14_ROUND3=1, and writes results/round3.md and
// results/round3.csv.
//
//	S14_ROUND3=1 mise exec -- go test ./sim -run TestRound3 -timeout 0
func TestRound3(t *testing.T) {
	if os.Getenv("S14_ROUND3") == "" {
		t.Skip("round 3 runs with S14_ROUND3=1")
	}
	rates := []int{0, 1_000_000, 256_000}
	sweep(t, sweepPlan{
		specs:    round3Specs(),
		profiles: round3Profiles(),
		rates:    rates,
		name:     "round3",
		extra:    convergence,
		intro: func(h sweepHead) string {
			return fmt.Sprintf(`# Spike S14: key-echo latency with a GUI surface, results (round 3)

Made by `+"`S14_ROUND3=1 go test ./sim -run TestRound3 -timeout 0`"+` at commit %s on %s, in %v of wall time on %d CPUs.
It measures; it does not pass or fail (docs/spec/ui.md §3.9).

- Method: S5's (S5 FINDINGS §3): %d seeds × %d virtual minutes for each cell, pooled; the same seeds and keys for every design.
- Profiles: %s. Each runs as it is and with a limit of 1 Mbit/s and of 256 kbit/s each way in the spike's own datagram adapter (drop-tail queue of %d bytes [D]). The calm profiles have no delay spikes (sim.Calm).
- Typists: %s. %s
- Designs: terminal (design 1, no UI, run once with no workload); separate (the UI on its own SSP instance on the same UDP path, unpaced); separate-paced (the UI channel sends one fragment each %v); separate-ledbat (the UI channel's gap set by package ledbat from the round trips of both channels: target %v above the base plus %d times the jitter measured while the UI is idle; the base the lowest sample of the last %d buckets of %v; the rate doubles in %v at no queue and halves at twice the target; a slowdown of two round trips after %v of sending and then each nine slowdowns' length).
- Workloads: progress (33 B each 200 ms); list (4,096 B each 2 s); large (16,384 B each 10 s); hostile (16,384 B each 10 ms).
- Keys: one read of the keyboard is one key; its latency is from the read at the client until the client holds a screen that counts it.
- Outage keys: every key typed from %v before an outage of at least %v (scripted, or a gap in a Mahimahi trace) to its end. They depend on the time of typing alone, so each design leaves out the same keys.
`, h.commit, h.date, h.took, h.cpus,
				h.seeds, h.minutes, strings.Join(h.profiles, ", "), QueueBytes, strings.Join(h.typists, ", "), h.recNote,
				UIFragmentGap, ledbat.Target, ledbat.NoiseK, ledbat.BaseBuckets, ledbat.BaseBucket, ledbat.Interval, ledbat.FirstSlowdown, OutageLead, MinOutage)
		},
	})
}
