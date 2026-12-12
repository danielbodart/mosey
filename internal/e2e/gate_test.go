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
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// The latency gate (ui.md §3.9, G20 (12)). It types S14's keys into a
// real client and server over netsim, in synctest, and measures each
// key's time from the client's read to the first screen at the client
// that counts it, without prediction [S14 §4.6]. Runs 1 and 2 are slice
// A's; runs 3 and 4 come with slice B.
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
	// run2 is run 2 on set 0. The gate compares run 2 with it on the
	// profiles of the second class, "known cost, recorded".
	run2 percentiles
}

// gateRecords are ui.md §3.9's [M] records, made by
// MOSEY_MEASURE_GATE=1 go test -run TestMeasureTheGateNoise ./internal/e2e
// on 2026-12-12. A commit that expects a change in key echo updates them
// and ui.md §3.9 together, and says why.
var gateRecords = map[string]gateRecord{
	"lan":         {noise: percentiles{1449 * time.Microsecond, 2082 * time.Microsecond, 5554 * time.Microsecond}, run2: percentiles{29988 * time.Microsecond, 40133 * time.Microsecond, 44007 * time.Microsecond}},
	"hotel-wifi":  {noise: percentiles{56970 * time.Microsecond, 96066 * time.Microsecond, 98110 * time.Microsecond}, run2: percentiles{213222 * time.Microsecond, 735769 * time.Microsecond, 930204 * time.Microsecond}},
	"train":       {noise: percentiles{173120 * time.Microsecond, 288746 * time.Microsecond, 294329 * time.Microsecond}, run2: percentiles{838160 * time.Microsecond, 2003329 * time.Microsecond, 2505886 * time.Microsecond}},
	"hsr":         {noise: percentiles{19215 * time.Microsecond, 49630 * time.Microsecond, 127991 * time.Microsecond}, run2: percentiles{635938 * time.Microsecond, 924907 * time.Microsecond, 1047870 * time.Microsecond}},
	"lte-driving": {noise: percentiles{1912 * time.Microsecond, 4761 * time.Microsecond, 38204 * time.Microsecond}, run2: percentiles{93476 * time.Microsecond, 116585 * time.Microsecond, 142959 * time.Microsecond}},
	"train-1mbit": {noise: percentiles{158255 * time.Microsecond, 287938 * time.Microsecond, 380783 * time.Microsecond}, run2: percentiles{886855 * time.Microsecond, 1862788 * time.Microsecond, 2429073 * time.Microsecond}},
	"train-256k":  {noise: percentiles{191960 * time.Microsecond, 206469 * time.Microsecond, 312795 * time.Microsecond}, run2: percentiles{985695 * time.Microsecond, 2099033 * time.Microsecond, 2783202 * time.Microsecond}},
}

// knownCost is the second class of ui.md §3.9, "known cost, recorded":
// the gate profiles and lte-driving, whose links have a capacity. Run 2
// is compared with its record there. On the other profiles (the first
// class, "no change expected") it is compared with run 1.
func knownCost(profile string) bool {
	return strings.HasPrefix(profile, "lte-driving") || strings.HasPrefix(profile, "train-")
}

// gateProfiles are the profiles the gate runs on: netsim.Profiles() and
// netsim.GateProfiles() (ui.md §3.9).
func gateProfiles() []netsim.Profile {
	return append(netsim.Profiles(), netsim.GateProfiles()...)
}

// gateSet is one run on one seed set: the percentiles of key to echo
// without the outage keys, and how many outage keys were left out.
type gateSet struct {
	p       percentiles
	outages int
}

// gateRunSpec is one run on one seed set: run 1 without ui, run 2 with
// it.
type gateRunSpec struct {
	name string
	set  int
	ui   bool
}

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
						copy(keys[i][j][s*gateKeys:], gateRun(t, p, seed, r.ui))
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
	var took []time.Duration
	outages := 0
	for _, k := range keys {
		if k.inOutage {
			outages++
			continue
		}
		took = append(took, k.took)
	}
	return gateSet{p: percentilesOf(took), outages: outages}
}

// TestTheUIChannelKeepsKeyEchoLatency is the latency gate, runs 1 and 2
// (ui.md §3.9): on every profile, the terminal with the UI channel and
// no surfaces echoes keys as fast as the terminal alone, within the
// recorded noise. On the profiles of known cost it is no slower than its
// record.
func TestTheUIChannelKeepsKeyEchoLatency(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	profiles := gateProfiles()
	res := runGateSets(t, profiles, []gateRunSpec{{"run1", 0, false}, {"run2", 0, true}})

	var table strings.Builder
	fmt.Fprintf(&table, "set 0, %d seeds of %d keys; ms, p50 / p95 / p99; outage keys left out\n", gateSeeds, gateKeys)
	fmt.Fprintf(&table, "| profile | run 1 | run 2 | against | tolerance | difference | outage keys, runs 1 and 2 | verdict |\n|---|---|---|---|---|---|---|---|\n")
	for i, p := range profiles {
		run1, run2 := res[i][0], res[i][1]
		rec, ok := gateRecords[p.Name]
		if !ok {
			t.Errorf("%s: no record; measure it with MOSEY_MEASURE_GATE=1 and record it in ui.md §3.9", p.Name)
			continue
		}
		tol := rec.noise
		for q := range tol {
			tol[q] = max(tol[q], gateFloor)
		}
		against, what := run1.p, "run 1"
		if knownCost(p.Name) {
			against, what = rec.run2, "its record"
		}
		delta := run2.p.diff(against)
		v := gateVerdictOf(delta, tol, knownCost(p.Name))
		fmt.Fprintf(&table, "| %s | %v | %v | %s, %v | %v | %v | %d, %d | %s |\n",
			p.Name, run1.p, run2.p, what, against, tol, delta, run1.outages, run2.outages, v)
		switch v {
		case gateClose:
			t.Logf("%s: run 2 differs from %s by %v ms, within %d times the tolerance %v ms: it passes, and nobody works on it (ui.md §3.9)", p.Name, what, delta, gateBigJumpFactor, tol)
		case gateBigJump:
			t.Errorf("%s: run 2 differs from %s by %v ms, more than %d times the tolerance %v ms. This is Dan's decision [D: Dan, 2026-12-12]: stop and tell him, with these numbers (ui.md §3.9). Do not change SSP's timing or the tolerance to pass", p.Name, what, delta, gateBigJumpFactor, tol)
		}
	}
	t.Logf("the latency gate, runs 1 and 2 (ui.md §3.9):\n%s", table.String())
}

// TestMeasureTheGateNoise makes the [M] records of ui.md §3.9 and
// gateRecords. For each profile it runs run 1 on gateNoisePairs pairs of
// seed sets: the largest difference in each percentile is the noise. It
// also runs runs 1 and 2 on set 0, the gate's own. The gate does not
// measure the noise on each run (ui.md §3.9), so this runs only when
// asked.
func TestMeasureTheGateNoise(t *testing.T) {
	if os.Getenv("MOSEY_MEASURE_GATE") == "" {
		t.Skip("a measurement for ui.md §3.9; set MOSEY_MEASURE_GATE=1 to run it")
	}
	skipUntilBuilt(t, allPackages...)
	profiles := gateProfiles()
	// Run 1 on sets 0 to 2*gateNoisePairs-1, then run 2 on set 0.
	var runs []gateRunSpec
	for s := range 2 * gateNoisePairs {
		runs = append(runs, gateRunSpec{fmt.Sprintf("run1-set%d", s), s, false})
	}
	runs = append(runs, gateRunSpec{"run2-set0", 0, true})
	res := runGateSets(t, profiles, runs)

	var table, code strings.Builder
	fmt.Fprintf(&table, "%d pairs of seed sets; a set is %d seeds of %d keys; ms, p50 / p95 / p99; outage keys left out\n", gateNoisePairs, gateSeeds, gateKeys)
	fmt.Fprintf(&table, "| profile | noise | run 1, set 0 | run 2, set 0 | outage keys, set 0 | outage keys, all sets of run 1 |\n|---|---|---|---|---|---|\n")
	for i, p := range profiles {
		var noise percentiles
		outages := 0
		for k := range gateNoisePairs {
			a, b := res[i][2*k], res[i][2*k+1]
			noise = noise.max(a.p.diff(b.p).abs())
			outages += a.outages + b.outages
		}
		run1, run2 := res[i][0], res[i][len(runs)-1]
		fmt.Fprintf(&table, "| %s | %v | %v | %v | %d | %d of %d |\n", p.Name, noise, run1.p, run2.p, run1.outages, outages, 2*gateNoisePairs*gateSeeds*gateKeys)
		fmt.Fprintf(&code, "\t%q: {noise: %s, run2: %s},\n", p.Name, noise.goString(), run2.p.goString())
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
// screen at the client that counts it, and whether it was typed while an
// outage window of the profile was open.
type gateKey struct {
	took     time.Duration
	inOutage bool
}

// gateRun is one seed of one run on p: it types gateKeys keys with the
// typist's gaps. With ui the client offers ui, and the run fails unless
// the connection carries it.
func gateRun(t *testing.T, p netsim.Profile, seed uint64, ui bool) []gateKey {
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
		served := n.serve(t, ctx, prog)
		connected := n.connectWith(ctx, term, func(s *client.Session) {
			s.Painter = paint
			// The echo, not a prediction of it [S14 §4.6].
			s.Predict = predict.Never
			if ui {
				offerUI(s)
			}
		})
		defer func() {
			cancel()
			close(term.keys)
			prog.Close()
			<-served
			<-connected
		}()

		// Let the session settle and go idle, so what follows is typing.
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
		read, echoed := term.times(), paint.times()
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
			out[i] = gateKey{took: echoed[i].Sub(read[i]), inOutage: isOutageKey(outages, at)}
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
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	return copy(p, fmt.Appendf(nil, "\r%0*d", counterDigits, n)), nil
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
