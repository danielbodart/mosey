package view

import (
	"math"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// A ProgressBar holds its value held to 0 to 1 and its variant: a value
// outside the range shows at the nearest end, and a value that is no
// number or none shows as 0 (§3.1 of
// plans/base-catalog-and-themes.md). The variant is determinate when the
// surface gives none.
func TestAProgressBarBuildsWithItsValueHeldToZeroToOne(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c","d","e"]},`+
		`{"id":"a","component":"ProgressBar","value":{"@path":"/p"}},`+
		`{"id":"b","component":"ProgressBar","value":7},`+
		`{"id":"c","component":"ProgressBar","value":-2},`+
		`{"id":"d","component":"ProgressBar","value":{"@path":"/name"}},`+
		`{"id":"e","component":"ProgressBar","variant":"indeterminate","value":0.5}`,
		`{"p":0.25,"name":"half"}`)
	root, _ := Build(s, false)
	want := []struct {
		number  float64
		variant string
	}{{0.25, "determinate"}, {1, "determinate"}, {0, "determinate"}, {0, "determinate"}, {0.5, "indeterminate"}}
	if len(root.Children) != len(want) {
		t.Fatalf("%d children", len(root.Children))
	}
	for i, w := range want {
		if k := root.Children[i]; k.Number != w.number || k.Variant != w.variant || k.Path != nil {
			t.Errorf("%s = %+v, want %v %s", k.ID, k, w.number, w.variant)
		}
	}
}

// A determinate bar fills from the start of its track to its value,
// whatever the phase.
func TestADeterminateBarFillsToItsValue(t *testing.T) {
	n := &Node{Type: "ProgressBar", Variant: "determinate", Number: 0.3}
	for _, phase := range []float64{0, 0.5, 0.99} {
		if from, to := ProgressFill(n, phase, 0.4); from != 0 || to != 0.3 {
			t.Errorf("phase %v: [%v, %v]", phase, from, to)
		}
	}
}

// An indeterminate fill comes in at the start and goes out at the end
// at one speed: it is empty at the start of a cycle, share wide in the
// middle of the track at StillPhase, and always inside the track.
func TestAnIndeterminateFillSlidesAcrossTheTrack(t *testing.T) {
	n := &Node{Type: "ProgressBar", Variant: "indeterminate", Number: 1}
	if from, to := ProgressFill(n, 0, 0.4); from != 0 || to != 0 {
		t.Errorf("at the start [%v, %v]", from, to)
	}
	if from, to := ProgressFill(n, StillPhase, 0.4); math.Abs(from-0.3) > 1e-12 || math.Abs(to-0.7) > 1e-12 {
		t.Errorf("still [%v, %v], want the middle", from, to)
	}
	last := -1.0
	for i := range 1000 {
		from, to := ProgressSlide(float64(i)/1000, 0.4)
		if from < 0 || to > 1 || from > to || to-from > 0.4+1e-12 {
			t.Fatalf("phase %v: [%v, %v]", float64(i)/1000, from, to)
		}
		if to < last {
			t.Fatalf("phase %v: the front went back from %v to %v", float64(i)/1000, last, to)
		}
		last = to
	}
	for _, c := range [][2]float64{{math.NaN(), 0.4}, {0.5, math.NaN()}, {-1, 2}, {math.Inf(1), math.Inf(-1)}} {
		if from, to := ProgressSlide(c[0], c[1]); from < 0 || to > 1 || from > to || math.IsNaN(from) || math.IsNaN(to) {
			t.Errorf("ProgressSlide(%v, %v) = [%v, %v]", c[0], c[1], from, to)
		}
	}
}

// The phase is where now is in its cycle, the same for the same time,
// and in [0, 1) also before the epoch.
func TestTheSlidesPhaseIsWhereNowIsInItsCycle(t *testing.T) {
	cycle := 2 * time.Second
	at := time.Unix(1000, int64(500*time.Millisecond))
	if p := ProgressPhase(at, cycle); p != 0.25 {
		t.Errorf("the phase at 1000.5 s is %v", p)
	}
	if p := ProgressPhase(time.Unix(-1, 0), cycle); p != 0.5 {
		t.Errorf("the phase before the epoch is %v", p)
	}
	if p := ProgressPhase(at, 0); p != 0 {
		t.Errorf("a cycle of 0 has the phase %v", p)
	}
}

// The next frame is when the fill has moved one pixel: a wider track
// asks sooner, and every frame asks for a later one, also with a cycle
// of 0, so the bar never asks for the frame that it is in.
func TestTheNextFrameIsWhenTheFillMovesAPixel(t *testing.T) {
	now := time.Unix(0, 0)
	if got := ProgressNext(now, 1400*time.Millisecond, 100, 0.4); got.Sub(now) != 10*time.Millisecond {
		t.Errorf("100 px: the next frame after %v", got.Sub(now))
	}
	if wide, narrow := ProgressNext(now, time.Second, 1000, 0.4), ProgressNext(now, time.Second, 10, 0.4); !wide.Before(narrow) {
		t.Errorf("a wide track asks at %v, a narrow one at %v", wide, narrow)
	}
	for _, c := range []struct {
		cycle time.Duration
		width int
	}{{0, 100}, {-time.Second, 100}, {time.Nanosecond, 1 << 30}, {time.Second, 0}, {time.Second, -5}} {
		if got := ProgressNext(now, c.cycle, c.width, 0.4); !got.After(now) {
			t.Errorf("cycle %v, width %d: the next frame is not after now", c.cycle, c.width)
		}
	}
}
