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

// sweepSpecs is what the sweep runs on each profile and rate [D]:
//   - terminal (design 1) with no UI, and with the flood, which is
//     terminal output only there;
//   - shared-nofit and separate with each workload;
//   - shared-fit at the reference values with each workload, and the
//     sweeps: UIHold ∈ {0, 250 ms, 500 ms, 1 s, 2 s} at UIStarve 5 s on the
//     workloads with surface changes, and UIStarve ∈ {1, 2, 5, 10 s} at
//     UIHold 500 ms on large, hostile and flood (Dan, 2026-12-11). Rule 5
//     acts only when no change fits out of the hold, so UIStarve is swept
//     where changes are large or the terminal never stops; the full grid
//     of both on the flood would cost five times the flood's runs, which
//     are the most costly by far.
//
// The flood comes first, so the longest runs start first.
func sweepSpecs() []spec {
	holds := []time.Duration{0, 250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second}
	starves := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}
	var flood, rest []spec
	add := func(s spec) {
		if s.workload == Flood {
			flood = append(flood, s)
		} else {
			rest = append(rest, s)
		}
	}
	add(spec{design: Terminal, workload: None})
	add(spec{design: Terminal, workload: Flood})
	for _, w := range Workloads {
		add(spec{design: SharedNoFit, workload: w})
		add(spec{design: Separate, workload: w})
	}
	seen := map[spec]bool{}
	fit := func(h, s time.Duration, w Workload) {
		sp := spec{design: SharedFit, hold: h, starve: s, workload: w}
		if !seen[sp] {
			seen[sp] = true
			add(sp)
		}
	}
	fit(Reference.Hold, Reference.Starve, None)
	for _, w := range []Workload{Progress, List, Large, Hostile} {
		for _, h := range holds {
			fit(h, Reference.Starve, w)
		}
	}
	for _, w := range []Workload{Large, Hostile, Flood} {
		for _, s := range starves {
			fit(Reference.Hold, s, w)
		}
	}
	return append(flood, rest...)
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// TestSweep is S14's measurement: S5's method, 10 seeds of 20 virtual
// minutes on each profile, pooled, at each profile's own rate and at
// 1 Mbit/s each way, for every cell of sweepSpecs. It runs only with
// S14_FULL=1, and writes results/sweep.md and results/sweep.csv (or to
// S14_OUT). S14_SEEDS and S14_MINUTES change the size for a trial.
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
	profiles := netsim.Profiles()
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
		for _, ty := range typists {
			for _, sp := range sweepSpecs() {
				for _, p := range profiles {
					for _, rate := range rates {
						for seed := uint64(1); seed <= uint64(seeds); seed++ {
							cfg := Config{Profile: p, Rate: rate, Design: sp.design, Hold: sp.hold, Starve: sp.starve,
								Workload: sp.workload, Typist: ty, Seed: seed, Duration: time.Duration(minutes) * time.Minute}
							cell := Cell{Typist: ty.Name, Profile: p.Name, Rate: rate, Design: sp.design, Hold: sp.hold, Starve: sp.starve, Workload: sp.workload}
							name := fmt.Sprintf("%s/%s/%s/%s/h%v-s%v/%s/%d", ty.Name, p.Name, strings.ReplaceAll(rateName(rate), " ", ""), sp.design, sp.hold, sp.starve, sp.workload, seed)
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
	var names []string
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	SortRows(rows, names)

	var typistNames []string
	for _, ty := range typists {
		typistNames = append(typistNames, ty.Name)
	}
	recNote := fmt.Sprintf("Recorded typists: %d (from `recordings/*.tsv`).", len(recorded))
	if len(recorded) == 0 {
		recNote = "No recordings were present in `recordings/`, so the run used S5's log-normal typist only (`typistGaps` of internal/ssp, rewritten)."
	}
	commit, _ := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	intro := fmt.Sprintf(`# Spike S14: key-echo latency with a GUI surface, results

Made by `+"`S14_FULL=1 go test ./sim -run TestSweep -timeout 0`"+` at commit %s on %s, in %v of wall time on %d CPUs.
It measures; it does not pass or fail (docs/spec/ui.md §3.9).

- Method: S5's (S5 FINDINGS §3): %d seeds × %d virtual minutes for each cell, pooled; the same seeds for every design.
- Profiles: %s, each as it is and with a %s limit each way in the spike's own datagram adapter (drop-tail queue of %d bytes [D]).
- Typists: %s. %s
- Designs: terminal (design 1), shared-nofit (design 2, numbered whole), shared-fit (design 2 with the fit and the hold of ui.md §3.5), separate (design 3, the UI on its own SSP instance on the same UDP path).
- Workloads: none; progress (33 B each 200 ms); list (4,096 B each 2 s); large (16,384 B each 10 s); hostile (16,384 B each 10 ms); flood (the terminal prints without a stop, flow-controlled as screen.md §2.5, and the large surface).
- Keys: one read of the keyboard is one key; its latency is from the read at the client until the client holds a screen that counts it.
- Outage keys are every key typed in an outage window of either link, or whose echo spans one, of any length: hsr's 30–100 ms handover gaps count.
`, strings.TrimSpace(string(commit)), time.Now().Format("2006-01-02"), time.Since(began).Round(time.Second), runtime.NumCPU(),
		seeds, minutes, strings.Join(names, ", "), rateName(rates[1]), QueueBytes, strings.Join(typistNames, ", "), recNote)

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
