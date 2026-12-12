//go:build linux

package e2e

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// The latency gate (ui.md §3.9, G20 (12)). It types S14's keys into a
// real client and server over netsim, in synctest, and measures each
// key's time from the client's read to the first screen at the client
// that counts it, without prediction [S14 §4.6]. Runs 1 and 2 are slice
// A's; runs 3 and 4, with a test owner on the session socket, slice B's.
//
// The gate observes; it is not a target (Dan, 2026-12-12). Its tolerance
// is the noise of run 1, measured once over 20 pairs of seed sets by
// TestMeasureTheGateNoise and recorded in gateRecords and in ui.md §3.9,
// never less than 1 ms. A result within the tolerance passes, one up to
// gateBigJumpFactor times it passes and is logged, and a bigger one
// fails, for Dan to decide. Do not change SSP's timing or the tolerance
// to pass it.

// The scale of the gate. The records hold only for this scale: measure
// them again (MOSEY_MEASURE_GATE=1) when the keys, the seeds or the
// typist change (ui.md §3.9). 400 keys on each of 4 seeds keeps the gate
// cheap enough for every check.
const (
	gateKeys = 400
	// gateSeeds is how many seeds a seed set has. Set i is the seeds
	// i*gateSeeds+1 to (i+1)*gateSeeds. The gate runs on set 0.
	gateSeeds = 4
	// gateNoisePairs is how many pairs of seed sets the noise is the
	// largest difference over [ui.md §3.9].
	gateNoisePairs = 20
)

// gateFloor is the least tolerance: 1 ms, the time grain of netsim's
// traces [D: Dan, 2026-12-12, ui.md §3.9]. Some percentiles do not move
// between seed sets, and a noise of 0 would fail on any change.
const gateFloor = time.Millisecond

// gateBigJumpFactor is where "close" ends: a difference of more than
// gateBigJumpFactor times the tolerance is a big jump, and the gate fails
// [D: Dan, 2026-12-12, ui.md §3.9]. The gate spots what is out of the
// ordinary, not what is there before a change starts: the worst of 100
// normal runs reached 1.92 times the tolerance [M: the review of step 21
// (d)].
const gateBigJumpFactor = 4

// percentiles are p50, p95 and p99 of key to echo.
type percentiles [3]time.Duration

// gateRecord is what ui.md §3.9 records [M] for one profile, at the
// gate's scale.
type gateRecord struct {
	// noise is the largest difference of run 1 between the two seed
	// sets of a pair, over gateNoisePairs pairs.
	noise percentiles
	// run2, run3 and run4 are runs 2, 3 and 4 on set 0. The gate
	// compares a run with its record on the profiles where it is of the
	// second class, "known cost, recorded": runs 2 and 3 on the gate
	// profiles and lte-driving, run 4 on every profile (ui.md §3.9).
	run2, run3, run4 percentiles
}

// gateRecords are ui.md §3.9's [M] records, made by
// MOSEY_MEASURE_GATE=1 go test -run TestMeasureTheGateNoise ./internal/e2e
// on 2026-12-12: the noise and run 2 in step 21 (d), runs 3 and 4 in
// step 22 (i), which kept the noise as it was. A commit that expects a
// change in key echo updates them and ui.md §3.9 together, and says why.
var gateRecords = map[string]gateRecord{
	"lan":         {noise: percentiles{1449 * time.Microsecond, 2082 * time.Microsecond, 5554 * time.Microsecond}, run2: percentiles{29988 * time.Microsecond, 40133 * time.Microsecond, 44007 * time.Microsecond}, run3: percentiles{28253 * time.Microsecond, 39490 * time.Microsecond, 40689 * time.Microsecond}, run4: percentiles{19136 * time.Microsecond, 28196 * time.Microsecond, 34050 * time.Microsecond}},
	"hotel-wifi":  {noise: percentiles{56970 * time.Microsecond, 96066 * time.Microsecond, 98110 * time.Microsecond}, run2: percentiles{213222 * time.Microsecond, 735769 * time.Microsecond, 930204 * time.Microsecond}, run3: percentiles{231781 * time.Microsecond, 735043 * time.Microsecond, 922266 * time.Microsecond}, run4: percentiles{376082 * time.Microsecond, 858827 * time.Microsecond, 1071866 * time.Microsecond}},
	"train":       {noise: percentiles{173120 * time.Microsecond, 288746 * time.Microsecond, 294329 * time.Microsecond}, run2: percentiles{838160 * time.Microsecond, 2003329 * time.Microsecond, 2505886 * time.Microsecond}, run3: percentiles{836249 * time.Microsecond, 2017936 * time.Microsecond, 2578046 * time.Microsecond}, run4: percentiles{1139650 * time.Microsecond, 2274502 * time.Microsecond, 2758179 * time.Microsecond}},
	"hsr":         {noise: percentiles{19215 * time.Microsecond, 49630 * time.Microsecond, 127991 * time.Microsecond}, run2: percentiles{635938 * time.Microsecond, 924907 * time.Microsecond, 1047870 * time.Microsecond}, run3: percentiles{650109 * time.Microsecond, 930917 * time.Microsecond, 1096404 * time.Microsecond}, run4: percentiles{676584 * time.Microsecond, 967775 * time.Microsecond, 1121236 * time.Microsecond}},
	"lte-driving": {noise: percentiles{1912 * time.Microsecond, 4761 * time.Microsecond, 38204 * time.Microsecond}, run2: percentiles{93476 * time.Microsecond, 116585 * time.Microsecond, 142959 * time.Microsecond}, run3: percentiles{94635 * time.Microsecond, 116585 * time.Microsecond, 146857 * time.Microsecond}, run4: percentiles{94774 * time.Microsecond, 119198 * time.Microsecond, 169025 * time.Microsecond}},
	"train-1mbit": {noise: percentiles{158255 * time.Microsecond, 287938 * time.Microsecond, 380783 * time.Microsecond}, run2: percentiles{886855 * time.Microsecond, 1862788 * time.Microsecond, 2429073 * time.Microsecond}, run3: percentiles{956118 * time.Microsecond, 2038453 * time.Microsecond, 2510970 * time.Microsecond}, run4: percentiles{1138430 * time.Microsecond, 2133925 * time.Microsecond, 2540759 * time.Microsecond}},
	"train-256k":  {noise: percentiles{191960 * time.Microsecond, 206469 * time.Microsecond, 312795 * time.Microsecond}, run2: percentiles{985695 * time.Microsecond, 2099033 * time.Microsecond, 2783202 * time.Microsecond}, run3: percentiles{1137233 * time.Microsecond, 2440340 * time.Microsecond, 3042478 * time.Microsecond}, run4: percentiles{1827832 * time.Microsecond, 3006380 * time.Microsecond, 3421103 * time.Microsecond}},
}

// knownCost is the second class of ui.md §3.9, "known cost, recorded":
// the gate profiles and lte-driving, whose links have a capacity. Runs 2
// and 3 are compared with their records there. On the other profiles
// (the first class, "no change expected") they are compared with run 1.
// Run 4, a hostile owner, is of the second class everywhere.
func knownCost(profile string) bool {
	return strings.HasPrefix(profile, "lte-driving") || strings.HasPrefix(profile, "train-")
}

// gateProfiles are the profiles the gate runs on: netsim.Profiles() and
// netsim.GateProfiles() (ui.md §3.9).
func gateProfiles() []netsim.Profile {
	return append(netsim.Profiles(), netsim.GateProfiles()...)
}

// gateSet is one run on one seed set: the percentiles of key to echo
// without the outage keys, how many outage keys were left out, and how
// many keys of all were in flight (ui.md §3.9).
type gateSet struct {
	p        percentiles
	outages  int
	inFlight int
	// outageP is the percentiles of the outage keys: an observation with
	// no verdict, so a slower recovery after an outage shows (ui.md §3.9).
	outageP percentiles
}

// gateRunSpec is one run on one seed set: run 1 without ui, run 2 with
// it, runs 3 and 4 with it and a test owner's work.
type gateRunSpec struct {
	name string
	set  int
	ui   bool
	work gateWork
}

// The four runs of ui.md §3.9 on seed set 0.
var (
	gateRun1 = gateRunSpec{"run1", 0, false, workNone}
	gateRun2 = gateRunSpec{"run2", 0, true, workNone}
	gateRun3 = gateRunSpec{"run3", 0, true, workS14}
	gateRun4 = gateRunSpec{"run4", 0, true, workHostile}
)

// runGateSets runs, for each profile, each run of runs on its seed set,
// with every seed in parallel. The result is indexed by profile, then run.
func runGateSets(t *testing.T, profiles []netsim.Profile, runs []gateRunSpec) [][]gateSet {
	t.Helper()
	keys := make([][][]gateKey, len(profiles))
	t.Run("measure", func(t *testing.T) {
		for i, p := range profiles {
			keys[i] = make([][]gateKey, len(runs))
			for j, r := range runs {
				keys[i][j] = make([]gateKey, gateKeys*gateSeeds)
				for s := range gateSeeds {
					seed := uint64(r.set*gateSeeds + s + 1)
					t.Run(fmt.Sprintf("%s/%s/seed-%d", p.Name, r.name, seed), func(t *testing.T) {
						t.Parallel()
						copy(keys[i][j][s*gateKeys:], gateRun(t, p, seed, r.ui, r.work))
					})
				}
			}
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	out := make([][]gateSet, len(profiles))
	for i := range profiles {
		out[i] = make([]gateSet, len(runs))
		for j := range runs {
			out[i][j] = gateSetOf(keys[i][j])
		}
	}
	return out
}

// An outage key is one typed from gateOutageLead before an outage of at
// least gateOutageMin until its end, and a gap of at least gateOutageMin
// in a Mahimahi trace counts as an outage, as S14 §4.6 defines it
// (reviews F3, F4) and ui.md §3.9 follows [D: Dan, 2026-12-12]. A key
// typed just before an outage waits for all of it as much as one typed
// in it: without the lead, train's p99 noise was 7.4 s and
// train-1mbit's 15.6 s, against 0.3 s and 0.4 s with it [M:
// TestMeasureTheGateNoise, 2026-12-12].
const (
	gateOutageLead = 2 * time.Second
	gateOutageMin  = time.Second
)

// gateOutageWindows are the outages of the links ps that last at least
// gateOutageMin, from the network's start: the scripted outages, and the
// gaps of at least gateOutageMin in a link's trace, in each of the
// trace's cycles that start before span [S14 §4.6, review F4]. A trace
// starts at the network's start, as netsim's links run it.
func gateOutageWindows(ps []netsim.LinkParams, span time.Duration) []netsim.Window {
	var out []netsim.Window
	for _, p := range ps {
		for _, o := range p.Outages {
			if o.End-o.Start >= gateOutageMin {
				out = append(out, o)
			}
		}
		if p.Trace == nil {
			continue
		}
		gaps := p.Trace.Gaps(gateOutageMin)
		for cycle := time.Duration(0); len(gaps) > 0 && cycle < span; cycle += p.Trace.Duration() {
			for _, g := range gaps {
				out = append(out, netsim.Window{Start: cycle + g.Start, End: cycle + g.End})
			}
		}
	}
	return out
}

// isOutageKey says whether a key typed at, from the network's start, is
// an outage key of the windows ws, which gateOutageWindows gives. It
// reads the time of typing only, so run 1 and run 2 on one seed leave
// out the same keys [S14 §4.6, review F3].
func isOutageKey(ws []netsim.Window, at time.Duration) bool {
	return slices.ContainsFunc(ws, func(w netsim.Window) bool {
		return w.End-w.Start >= gateOutageMin && w.Start-gateOutageLead <= at && at < w.End
	})
}

// gateSetOf leaves out the outage keys and takes the percentiles of the
// rest. Outage keys stay out, as in S14 [S14 §4.6, review F3; ui.md
// §3.9]: on train and the gate profiles they dominate p95 and p99 and
// would hide a real change.
func gateSetOf(keys []gateKey) gateSet {
	var took, inOutage []time.Duration
	inFlight := 0
	for _, k := range keys {
		if k.inFlight {
			inFlight++
		}
		if k.inOutage {
			inOutage = append(inOutage, k.took)
			continue
		}
		took = append(took, k.took)
	}
	return gateSet{p: percentilesOf(took), outages: len(inOutage), inFlight: inFlight, outageP: percentilesOf(inOutage)}
}

// TestTheUIChannelKeepsKeyEchoLatency is the latency gate (ui.md §3.9):
// on every profile, the terminal with the UI channel (run 2) and with a
// test owner's S14 surfaces (run 3) echoes keys as fast as the terminal
// alone (run 1), within the recorded noise. On the profiles of known
// cost, and for a hostile owner (run 4) everywhere, a run is no slower
// than its record. Under the race detector run 4 stays out (raceEnabled).
func TestTheUIChannelKeepsKeyEchoLatency(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	profiles := gateProfiles()
	runs := []gateRunSpec{gateRun1, gateRun2, gateRun3, gateRun4}
	if raceEnabled {
		runs = runs[:3]
	}
	res := runGateSets(t, profiles, runs)

	var table strings.Builder
	fmt.Fprintf(&table, "set 0, %d seeds of %d keys; ms, p50 / p95 / p99; outage keys left out; ratio is the largest difference over its tolerance; outage keys are count: p50 / p95, an observation only\n", gateSeeds, gateKeys)
	fmt.Fprintf(&table, "| profile | run | result | against | tolerance | difference | ratio | outage keys | in-flight keys | verdict |\n|---|---|---|---|---|---|---|---|---|---|\n")
	worst := 0.0
	for i, p := range profiles {
		rec, ok := gateRecords[p.Name]
		if !ok {
			t.Errorf("%s: no record; measure it with MOSEY_MEASURE_GATE=1 and record it in ui.md §3.9", p.Name)
			continue
		}
		tol := rec.noise
		for q := range tol {
			tol[q] = max(tol[q], gateFloor)
		}
		run1 := res[i][0]
		fmt.Fprintf(&table, "| %s | 1 | %v | | %v | | | %s | %d | |\n", p.Name, run1.p, tol, run1.outageObs(), run1.inFlight)
		// Runs 2 to 4, as far as runs goes.
		for r, c := range []struct {
			record percentiles
			known  bool
		}{
			{rec.run2, knownCost(p.Name)},
			{rec.run3, knownCost(p.Name)},
			{rec.run4, true},
		}[:len(runs)-1] {
			n, run := r+2, res[i][r+1]
			against, what := run1.p, "run 1"
			if c.known {
				against, what = c.record, "its record"
			}
			delta := run.p.diff(against)
			v := gateVerdictOf(delta, tol, c.known)
			ratio := gateRatioOf(delta, tol, c.known)
			worst = max(worst, ratio)
			fmt.Fprintf(&table, "| %s | %d | %v | %s, %v | %v | %v | %.2f | %s | %d | %s |\n",
				p.Name, n, run.p, what, against, tol, delta, ratio, run.outageObs(), run.inFlight, v)
			switch v {
			case gateClose:
				t.Logf("%s: run %d differs from %s by %v ms, within %d times the tolerance %v ms: it passes, and nobody works on it (ui.md §3.9)", p.Name, n, what, delta, gateBigJumpFactor, tol)
			case gateBigJump:
				t.Errorf("%s: run %d differs from %s by %v ms, more than %d times the tolerance %v ms. This is Dan's decision [D: Dan, 2026-12-12]: stop and tell him, with these numbers (ui.md §3.9). Do not change SSP's timing or the tolerance to pass", p.Name, n, what, delta, gateBigJumpFactor, tol)
			}
		}
	}
	t.Logf("the latency gate (ui.md §3.9); the worst ratio is %.2f:\n%s", worst, table.String())
}

// TestMeasureTheGateNoise makes the [M] records of ui.md §3.9 and
// gateRecords. For each profile it runs run 1 on gateNoisePairs pairs of
// seed sets: the largest difference in each percentile is the noise. It
// also runs runs 1 to 4 on set 0, the gate's own. The gate does not
// measure the noise on each run (ui.md §3.9), so this runs only when
// asked.
func TestMeasureTheGateNoise(t *testing.T) {
	if os.Getenv("MOSEY_MEASURE_GATE") == "" {
		t.Skip("a measurement for ui.md §3.9; set MOSEY_MEASURE_GATE=1 to run it")
	}
	skipUntilBuilt(t, allPackages...)
	profiles := gateProfiles()
	// Run 1 on sets 0 to 2*gateNoisePairs-1, then runs 2 to 4 on set 0.
	var runs []gateRunSpec
	for s := range 2 * gateNoisePairs {
		runs = append(runs, gateRunSpec{fmt.Sprintf("run1-set%d", s), s, false, workNone})
	}
	runs = append(runs, gateRun2, gateRun3, gateRun4)
	res := runGateSets(t, profiles, runs)

	var table, code strings.Builder
	fmt.Fprintf(&table, "%d pairs of seed sets; a set is %d seeds of %d keys; ms, p50 / p95 / p99; outage keys left out\n", gateNoisePairs, gateSeeds, gateKeys)
	fmt.Fprintf(&table, "| profile | noise | run 1, set 0 | run 2, set 0 | run 3, set 0 | run 4, set 0 | in-flight keys, runs 3 and 4 | outage keys, set 0 | outage keys, all sets of run 1 |\n|---|---|---|---|---|---|---|---|---|\n")
	for i, p := range profiles {
		var noise percentiles
		outages := 0
		for k := range gateNoisePairs {
			a, b := res[i][2*k], res[i][2*k+1]
			noise = noise.max(a.p.diff(b.p).abs())
			outages += a.outages + b.outages
		}
		run1 := res[i][0]
		run2, run3, run4 := res[i][len(runs)-3], res[i][len(runs)-2], res[i][len(runs)-1]
		fmt.Fprintf(&table, "| %s | %v | %v | %v | %v | %v | %d, %d | %d | %d of %d |\n", p.Name, noise, run1.p, run2.p, run3.p, run4.p, run3.inFlight, run4.inFlight, run1.outages, outages, 2*gateNoisePairs*gateSeeds*gateKeys)
		fmt.Fprintf(&code, "\t%q: {noise: %s, run2: %s, run3: %s, run4: %s},\n", p.Name, noise.goString(), run2.p.goString(), run3.p.goString(), run4.p.goString())
	}
	t.Logf("the gate's records (ui.md §3.9):\n%s\ngateRecords:\n%s", table.String(), code.String())
}

func percentilesOf(ds []time.Duration) percentiles {
	if len(ds) == 0 {
		return percentiles{}
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	at := func(q float64) time.Duration {
		// Nearest rank.
		i := int(math.Ceil(q*float64(len(s)))) - 1
		return s[max(0, min(i, len(s)-1))]
	}
	return percentiles{at(0.50), at(0.95), at(0.99)}
}

func (p percentiles) diff(o percentiles) percentiles {
	return percentiles{p[0] - o[0], p[1] - o[1], p[2] - o[2]}
}

func (p percentiles) abs() percentiles {
	for i := range p {
		p[i] = max(p[i], -p[i])
	}
	return p
}

func (p percentiles) max(o percentiles) percentiles {
	for i := range p {
		p[i] = max(p[i], o[i])
	}
	return p
}

// outageObs is the outage keys' count, p50 and p95, for the table.
func (g gateSet) outageObs() string {
	if g.outages == 0 {
		return "0"
	}
	ms := func(d time.Duration) string {
		return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 1, 64)
	}
	return strconv.Itoa(g.outages) + ": " + ms(g.outageP[0]) + " / " + ms(g.outageP[1])
}

func (p percentiles) String() string {
	ms := func(d time.Duration) string {
		return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 1, 64)
	}
	return ms(p[0]) + " / " + ms(p[1]) + " / " + ms(p[2])
}

// goString is p as a Go literal in microseconds, for gateRecords.
func (p percentiles) goString() string {
	us := func(d time.Duration) string { return strconv.FormatInt(d.Microseconds(), 10) + " * time.Microsecond" }
	return "percentiles{" + us(p[0]) + ", " + us(p[1]) + ", " + us(p[2]) + "}"
}

// gateVerdict is one of ui.md §3.9's three outcomes.
type gateVerdict int

const (
	gateWithin gateVerdict = iota
	gateClose
	gateBigJump
)

func (v gateVerdict) String() string {
	return [...]string{"within the noise", "close", "a big jump"}[v]
}

// gateVerdictOf is the worst outcome over the three percentiles of a
// difference delta against tolerance tol (ui.md §3.9): within tol, close
// up to gateBigJumpFactor times it, else a big jump. With worseOnly, only
// a slower echo counts: on a profile of known cost the gate fails only if the cost
// gets worse (G20 (12)). Else a change either way counts, since the
// first class checks that nothing changes.
func gateVerdictOf(delta, tol percentiles, worseOnly bool) gateVerdict {
	v := gateWithin
	for q := range delta {
		d := delta[q]
		if !worseOnly {
			d = max(d, -d)
		}
		switch {
		case d <= tol[q]:
		case d <= gateBigJumpFactor*tol[q]:
			v = max(v, gateClose)
		default:
			v = gateBigJump
		}
	}
	return v
}

// gateRatioOf is the largest of a difference's percentiles over their
// tolerance, counted as gateVerdictOf counts them: a ratio above 1 is
// close, and above gateBigJumpFactor a big jump. The gate reports it, so
// that the worst over many runs can be read (ui.md §3.9).
func gateRatioOf(delta, tol percentiles, worseOnly bool) float64 {
	worst := 0.0
	for q := range delta {
		d := delta[q]
		if !worseOnly {
			d = max(d, -d)
		}
		worst = max(worst, float64(d)/float64(tol[q]))
	}
	return worst
}

func TestTheGateVerdictIsWithinCloseOrABigJump(t *testing.T) {
	ms := func(a, b, c int) percentiles {
		return percentiles{time.Duration(a) * time.Millisecond, time.Duration(b) * time.Millisecond, time.Duration(c) * time.Millisecond}
	}
	tol := ms(1, 2, 4)
	for _, c := range []struct {
		delta     percentiles
		worseOnly bool
		want      gateVerdict
	}{
		{ms(1, 2, 4), false, gateWithin},
		{ms(-1, -2, -4), false, gateWithin},
		{ms(0, 3, 0), false, gateClose},
		{ms(0, 0, -16), false, gateClose},
		{ms(4, 8, 16), false, gateClose},
		{ms(0, 0, 17), false, gateBigJump},
		{ms(-5, 0, 0), false, gateBigJump},
		{ms(-5, -9, -17), true, gateWithin},
		{ms(4, 0, 0), true, gateClose},
		{ms(0, 9, 0), true, gateBigJump},
	} {
		if got := gateVerdictOf(c.delta, tol, c.worseOnly); got != c.want {
			t.Errorf("delta %v against %v (worse only %v) is %v; want %v", c.delta, tol, c.worseOnly, got, c.want)
		}
		// The ratio tells the same outcome as the verdict.
		r := gateRatioOf(c.delta, tol, c.worseOnly)
		if got := (r > 1) != (c.want != gateWithin) || (r > gateBigJumpFactor) != (c.want == gateBigJump); got {
			t.Errorf("delta %v against %v (worse only %v) has the ratio %.2f, which disagrees with %v", c.delta, tol, c.worseOnly, r, c.want)
		}
	}
}

func TestAnOutageKeyIsTypedFromTwoSecondsBeforeAnOutageOfASecondUntilItsEnd(t *testing.T) {
	s := time.Second
	ws := []netsim.Window{{Start: 10 * s, End: 12 * s}, {Start: 20 * s, End: 20*s + 999*time.Millisecond}}
	for _, c := range []struct {
		at   time.Duration
		want bool
	}{
		{8*s - 1, false},
		{8 * s, true},
		{11 * s, true},
		{12*s - 1, true},
		{12 * s, false},
		{19 * s, false},
		{20 * s, false},
	} {
		if got := isOutageKey(ws, c.at); got != c.want {
			t.Errorf("a key typed at %v is an outage key: %v; want %v", c.at, got, c.want)
		}
	}
}

func TestATraceGapOfASecondIsAnOutageInEachCycle(t *testing.T) {
	ms := time.Millisecond
	// One cycle is 2 s, with a gap of 1.5 s from 100 ms and one of 400 ms.
	gappy, err := netsim.LoadTrace(strings.NewReader("0\n100\n1600\n2000\n"))
	if err != nil {
		t.Fatal(err)
	}
	// A gap of 999 ms is not an outage.
	short, err := netsim.LoadTrace(strings.NewReader("0\n999\n"))
	if err != nil {
		t.Fatal(err)
	}
	ps := []netsim.LinkParams{
		{Trace: gappy, Outages: []netsim.Window{{Start: 10 * time.Second, End: 12 * time.Second}, {Start: 20 * time.Second, End: 20*time.Second + 999*ms}}},
		{Trace: short},
	}
	got := gateOutageWindows(ps, 5*time.Second)
	want := []netsim.Window{
		{Start: 10 * time.Second, End: 12 * time.Second},
		{Start: 100 * ms, End: 1600 * ms},
		{Start: 2100 * ms, End: 3600 * ms},
		{Start: 4100 * ms, End: 5600 * ms},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the outage windows are %v; want %v", got, want)
	}
	// A key typed after the first gap, in the lead of the second cycle's,
	// is an outage key. No cycle starts at 5 s or later, so a key typed
	// at the end of the last window is not.
	if !isOutageKey(got, 1900*ms) || isOutageKey(got, 5600*ms) {
		t.Errorf("a key at 1.9 s is an outage key: %v; at 5.6 s: %v; want true and false", isOutageKey(got, 1900*ms), isOutageKey(got, 5600*ms))
	}
}

func TestAnOutageKeyIsLeftOutOfThePercentilesAndCounted(t *testing.T) {
	keys := []gateKey{{took: time.Millisecond}, {took: time.Hour, inOutage: true}, {took: 2 * time.Millisecond}}
	got := gateSetOf(keys)
	if got.outages != 1 || got.p[2] != 2*time.Millisecond {
		t.Errorf("got %d outage keys and p99 %v ms; want 1 and 2 ms", got.outages, got.p)
	}
}

// gateTypistGaps is S14's log-normal typist, which is S5's
// (`padding.md` §4, S14 §4.5): gaps of median 140 ms and σ 0.6, at least
// 30 ms, and after one key in 40 (Enter) a pause of 0.3 to 6 s. It gives
// the gap before each of n keys.
func gateTypistGaps(seed uint64, n int) []time.Duration {
	r := rand.New(rand.NewPCG(seed, 0x7479))
	gaps := make([]time.Duration, n)
	for i := range n {
		ms := max(30, 140*math.Exp(0.6*r.NormFloat64()))
		if r.IntN(40) == 0 {
			ms = 300 + r.Float64()*5700
		}
		gaps[i] = time.Duration(ms * float64(time.Millisecond))
	}
	return gaps
}

// gateKey is one key: its time from the client's read of it to the first
// screen at the client that counts it, whether it was typed while an
// outage window of the profile was open, and whether the server made its
// echo while a multi-fragment UI instruction was not acked, S14's
// in-flight key [S14 §4.6, ui.md §3.9].
type gateKey struct {
	took     time.Duration
	inOutage bool
	inFlight bool
}

// gateRun is one seed of one run on p: it types gateKeys keys with the
// typist's gaps, while a test owner does work. With ui the client offers
// ui, and the run fails unless the connection carries it.
func gateRun(t *testing.T, p netsim.Profile, seed uint64, ui bool, work gateWork) []gateKey {
	keys := gateKeys
	var out []gateKey
	synctest.Test(t, func(t *testing.T) {
		n := newSimNetSeeded(t, p, seed)
		attached := &attachLog{}
		n.log = slog.New(attached)
		ctx, cancel := context.WithCancel(context.Background())
		term := &gateTerminal{keys: make(chan byte), resized: make(chan struct{})}
		paint := &countPainter{changed: make(chan struct{}, 1)}
		prog := newCounter()
		var srv *server.Session
		// The server makes a key's echo when the program prints the count
		// that holds it: it asks then whether the UI's endpoint holds an
		// unacked multi-fragment instruction [S14 §4.6].
		prog.inFlight = func() bool {
			st, ok := srv.UIStats()
			return ok && st.Fragmented
		}
		served := n.serveWith(t, ctx, prog, func(s *server.Session) { srv = s })
		stopOwner := startGateOwner(t, srv, work, seed)
		connected := n.connectWith(ctx, term, func(s *client.Session) {
			s.Painter = paint
			// The echo, not a prediction of it [S14 §4.6].
			s.Predict = predict.Never
			if ui {
				offerUI(s)
			}
		})
		defer func() {
			stopOwner()
			cancel()
			close(term.keys)
			prog.Close()
			<-served
			<-connected
		}()

		// Let the session settle and go idle, so what follows is typing.
		// The owner's surfaces are made in this time too.
		time.Sleep(5 * time.Second)
		if got := attached.carriesUI(); got != ui {
			t.Fatalf("the connection carries ui: %v; the run wants %v", got, ui)
		}
		for i, gap := range gateTypistGaps(seed, keys) {
			time.Sleep(gap)
			key := byte('a' + i%26)
			if i%40 == 39 {
				key = '\r'
			}
			term.keys <- key
		}
		// Every key is echoed, however long an outage holds it.
		deadline := time.After(10 * time.Minute)
		for paint.count() < keys {
			select {
			case <-paint.changed:
			case <-deadline:
				t.Fatalf("%d of %d keys echoed after 10 minutes", paint.count(), keys)
			}
		}
		read, echoed, flight := term.times(), paint.times(), prog.flight()
		// Both links carry the profile's outages and traces. The client
		// reads a key when it is typed, so the read time is the time of
		// typing.
		var ps []netsim.LinkParams
		for _, l := range n.links {
			ps = append(ps, l.Params())
		}
		outages := gateOutageWindows(ps, time.Since(n.net.Start()))
		out = make([]gateKey, keys)
		for i := range keys {
			at := read[i].Sub(n.net.Start())
			out[i] = gateKey{took: echoed[i].Sub(read[i]), inOutage: isOutageKey(outages, at), inFlight: flight[i]}
		}
	})
	return out
}

// gateTerminal is the client's terminal: it gives the keys the test
// types, one a read, and keeps when the client read each.
type gateTerminal struct {
	keys    chan byte
	resized chan struct{}
	mu      sync.Mutex
	read    []time.Time
}

func (g *gateTerminal) Read(p []byte) (int, error) {
	k, ok := <-g.keys
	if !ok {
		return 0, context.Canceled
	}
	g.mu.Lock()
	g.read = append(g.read, time.Now())
	g.mu.Unlock()
	p[0] = k
	return 1, nil
}

func (g *gateTerminal) times() []time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.read)
}

func (g *gateTerminal) Write(p []byte) (int, error) { return len(p), nil }
func (g *gateTerminal) Size() (int, int, error)     { return 80, 24, nil }
func (g *gateTerminal) Resized() <-chan struct{}    { return g.resized }
func (g *gateTerminal) Raw() error                  { return nil }
func (g *gateTerminal) Restore() error              { return nil }

// counterDigits is how wide counter prints its count.
const counterDigits = 8

// counter is the program on the server's side of the pty: after its
// input, it prints the count of bytes it has had so far, over the last,
// at the start of the top row. So a screen counts the keys that its echo
// holds, however SSP skips screens between (S14 §4.6).
type counter struct {
	// ready is signalled when there is a count to print; one signal
	// stands for several, since a print gives the newest count.
	ready  chan struct{}
	done   chan struct{}
	mu     sync.Mutex
	n      int
	closed bool
	// inFlight, if set, says whether a print now makes the echo of an
	// in-flight key (ui.md §3.9); inFlights keeps its answer for each
	// byte by the first print that counts it.
	inFlight  func() bool
	inFlights []bool
}

func newCounter() *counter {
	c := &counter{ready: make(chan struct{}, 1), done: make(chan struct{})}
	c.ready <- struct{}{}
	return c
}

func (c *counter) Read(p []byte) (int, error) {
	select {
	case <-c.ready:
	case <-c.done:
		return 0, io.EOF
	}
	f := c.inFlight != nil && c.inFlight()
	c.mu.Lock()
	n := c.n
	for len(c.inFlights) < n {
		c.inFlights = append(c.inFlights, f)
	}
	c.mu.Unlock()
	return copy(p, fmt.Appendf(nil, "\r%0*d", counterDigits, n)), nil
}

// flight is, for each byte had so far, whether the print that first
// counted it was made while a multi-fragment UI instruction was not
// acked. A byte not yet printed counts as not in flight.
func (c *counter) flight() []bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]bool, c.n)
	copy(out, c.inFlights)
	return out
}

func (c *counter) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, io.ErrClosedPipe
	}
	c.n += len(p)
	select {
	case c.ready <- struct{}{}:
	default:
	}
	return len(p), nil
}

func (c *counter) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.done)
	}
	return nil
}

func (c *counter) Resize(int, int) error  { return nil }
func (c *counter) EchoOff() (bool, error) { return false, nil }

// countPainter is the client's painter: it reads the count off each
// screen, and keeps when the first screen that counts each key came.
type countPainter struct {
	mu      sync.Mutex
	echoed  []time.Time
	changed chan struct{}
}

func (c *countPainter) Render(g *screen.Grid) error {
	cols, rows := g.Size()
	if rows == 0 || cols < counterDigits {
		return nil
	}
	n := 0
	for x := range counterDigits {
		t := g.Cell(x, 0).Text
		if len(t) != 1 || t[0] < '0' || t[0] > '9' {
			return nil
		}
		n = n*10 + int(t[0]-'0')
	}
	c.mu.Lock()
	for len(c.echoed) < n {
		c.echoed = append(c.echoed, time.Now())
	}
	c.mu.Unlock()
	select {
	case c.changed <- struct{}{}:
	default:
	}
	return nil
}

func (c *countPainter) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.echoed)
}

func (c *countPainter) times() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.echoed)
}

func (c *countPainter) Invalidate()     {}
func (c *countPainter) Resize(int, int) {}
func (c *countPainter) Enter() error    { return nil }
func (c *countPainter) Leave() error    { return nil }
