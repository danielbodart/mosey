package keygaps

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func readsAt(ms []int, printable []int) []Read {
	r := make([]Read, len(ms))
	for i := range ms {
		r[i] = Read{
			At:     time.Duration(ms[i]) * time.Millisecond,
			Bytes:  printable[i],
			Counts: Counts{Printable: printable[i]},
		}
	}
	return r
}

func TestPercentileIsTheNearestRank(t *testing.T) {
	v := []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	for _, c := range []struct {
		p    float64
		want int
	}{{50, 50}, {90, 90}, {95, 100}, {99, 100}, {100, 100}, {1, 10}} {
		if got := Percentile(v, c.p); got != c.want {
			t.Errorf("p%g: got %d, want %d", c.p, got, c.want)
		}
	}
	if got := Percentile([]int(nil), 50); got != 0 {
		t.Errorf("empty: got %d, want 0", got)
	}
}

func TestGapsOverThirtySecondsAreLeftOutOfThePercentiles(t *testing.T) {
	// Gaps: 100, 200, 300, 3000 (a pause), 40000 (away), 100 ms.
	s := Summarize(readsAt(
		[]int{0, 100, 300, 600, 3600, 43600, 43700},
		[]int{1, 1, 5, 1, 1, 12, 1},
	))
	wantGaps := []time.Duration{100, 100, 200, 300, 3000}
	if len(s.Gaps) != len(wantGaps) {
		t.Fatalf("gaps %v, want %v ms", s.Gaps, wantGaps)
	}
	for i, g := range wantGaps {
		if s.Gaps[i] != g*time.Millisecond {
			t.Errorf("gap %d: got %v, want %v ms", i, s.Gaps[i], g)
		}
	}
	if s.Away != 1 || s.Pauses != 2 || s.Reads != 7 {
		t.Errorf("away %d pauses %d reads %d, want 1 2 7", s.Away, s.Pauses, s.Reads)
	}
	if got := Percentile(s.Gaps, 50); got != 200*time.Millisecond {
		t.Errorf("p50 %v, want 200ms", got)
	}
	if got := Percentile(s.Gaps, 90); got != 3*time.Second {
		t.Errorf("p90 %v, want 3s", got)
	}
	if len(s.Bursts) != 2 || s.Bursts[0] != 5 || s.Bursts[1] != 12 {
		t.Errorf("bursts %v, want [5 12]", s.Bursts)
	}
}

func TestPooledGapsAreTakenWithinEachRecording(t *testing.T) {
	a := readsAt([]int{0, 100}, []int{1, 1})
	// b starts at 0 again: the step from a's end to b's start is no gap.
	b := readsAt([]int{0, 300}, []int{1, 1})
	s := Pool([][]Read{a, b})
	if len(s.Gaps) != 2 || s.Gaps[0] != 100*time.Millisecond || s.Gaps[1] != 300*time.Millisecond {
		t.Errorf("gaps %v, want [100ms 300ms]", s.Gaps)
	}
}

func TestTheSummarySaysThatAwayGapsAreLeftOut(t *testing.T) {
	s := Summarize(readsAt([]int{0, 100, 60100}, []int{1, 3, 1}))
	var out bytes.Buffer
	s.Write(&out, "f")
	for _, want := range []string{"1 gaps over 30s left out", "p50=100.0", "pauses          1", "33.3% of reads"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary has no %q:\n%s", want, out.String())
		}
	}
}

func TestARecordLineWithAWordInItIsRefused(t *testing.T) {
	_, err := ParseRecording(strings.NewReader("# h\n1\t2\t3\t4\t5\t6\t7\t8\tsecret\n"))
	if err == nil {
		t.Error("a line with a word was taken")
	}
}
