package sim

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danielbodart/mosey/spikes/s14-key-echo/keygaps"
)

func TestTheLogNormalTypistHasS5sMedianGapAndOneEnterInForty(t *testing.T) {
	ty := LogNormal.New(1)
	var gaps []time.Duration
	enters := 0
	const n = 20000
	for range n {
		gap, keys := ty.Next()
		if gap < 30*time.Millisecond {
			t.Fatalf("a gap of %v, under the 30 ms floor", gap)
		}
		if keys[0] == keyEnter {
			enters++
			continue
		}
		gaps = append(gaps, gap)
	}
	if m := percentiles(gaps).p50; m < 130*time.Millisecond || m > 150*time.Millisecond {
		t.Errorf("median gap %v, want about 140 ms", m)
	}
	if enters < n/50 || enters > n/30 {
		t.Errorf("%d Enters in %d keys, want about one in 40", enters, n)
	}
}

func TestTheSameSeedTypesTheSameKeys(t *testing.T) {
	a, b := LogNormal.New(7), LogNormal.New(7)
	for range 100 {
		ga, ka := a.Next()
		gb, kb := b.Next()
		if ga != gb || string(ka) != string(kb) {
			t.Fatal("two typists of one seed differ")
		}
	}
}

func TestARecordedTypistReplaysAReadOfManyRunesAsOneBurst(t *testing.T) {
	reads := []keygaps.Read{
		{At: 0, Bytes: 1, Counts: keygaps.Counts{Printable: 1}},
		{At: 200 * time.Millisecond, Bytes: 12, Counts: keygaps.Counts{Printable: 12}},
	}
	src, err := Recorded("test", [][]keygaps.Read{reads})
	if err != nil {
		t.Fatal(err)
	}
	ty := src.New(1)
	ty.Next() // the run's first read, after a pause
	gap, keys := ty.Next()
	if gap != 200*time.Millisecond || len(keys) != 12 {
		t.Errorf("got a gap of %v and %d bytes, want 200ms and 12", gap, len(keys))
	}
}

func TestARecordedTypistKeepsEachPhraseWholeAndDrawsThePausesBetween(t *testing.T) {
	ms := time.Millisecond
	one := keygaps.Counts{Printable: 1}
	reads := []keygaps.Read{
		{At: 0, Bytes: 1, Counts: one},
		{At: 14 * ms, Bytes: 1, Counts: one},
		{At: 28 * ms, Bytes: 1, Counts: one},
		{At: 2028 * ms, Bytes: 1, Counts: one}, // a 2 s pause, then a phrase
		{At: 2042 * ms, Bytes: 1, Counts: one},
		{At: 2056 * ms, Bytes: 1, Counts: one},
		{At: 2070 * ms, Bytes: 1, Counts: one},
		{At: 99999 * ms, Bytes: 1, Counts: one}, // away: no pause drawn from it
	}
	src, err := Recorded("test", [][]keygaps.Read{reads})
	if err != nil {
		t.Fatal(err)
	}
	ty := src.New(3)
	for range 1000 {
		gap, _ := ty.Next()
		if gap != 14*ms && gap != 2*time.Second {
			t.Fatalf("a gap of %v: want 14 ms inside a phrase, or the 2 s pause before one", gap)
		}
	}
}

func TestLoadRecordingsNamesATypistForEachLabel(t *testing.T) {
	dir := t.TempDir()
	body := keygaps.Header("typing") + "0\t1\t1\t0\t0\t0\t0\t0\t0\n150000\t1\t1\t0\t0\t0\t0\t0\t0\n"
	if err := os.WriteFile(filepath.Join(dir, "keygaps-typing-20261211-101010.tsv"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	srcs, err := LoadRecordings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) != 1 || srcs[0].Name != "recorded-typing" {
		t.Errorf("typists %v, want one named recorded-typing", srcs)
	}
	none, err := LoadRecordings(t.TempDir())
	if err != nil || len(none) != 0 {
		t.Errorf("an empty directory gave %d typists, %v", len(none), err)
	}
}
