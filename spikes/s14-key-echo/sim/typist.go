package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danielbodart/mosey/spikes/s14-key-echo/keygaps"
)

// Typist makes a person's keys: each read of the keyboard is a gap and
// the bytes the read brings.
type Typist interface {
	// Next is the gap before the next read and its bytes.
	Next() (time.Duration, []byte)
}

// TypistSource makes a Typist for a run's seed, so every design of one
// seed types the same keys at the same times.
type TypistSource struct {
	Name string
	New  func(seed uint64) Typist
}

// The keys a typist types. The echo server writes a printable byte at the
// cursor, a CR as a new line, and a DEL as a backspace.
const (
	keyEnter     = '\r'
	keyBackspace = 0x7f
)

// gapTypist is S5's typist (padding.md §4), as typistGaps in
// internal/ssp/chaff_netsim_test.go has it, rewritten here: log-normal
// gaps with a 140 ms median and σ 0.6, at least 30 ms, and one key in 40
// an Enter, after which the gap is a pause of 0.3 to 6 s.
type gapTypist struct {
	r     *rand.Rand
	i     int
	pause bool
}

// LogNormal is S5's typist.
var LogNormal = TypistSource{Name: "lognormal", New: func(seed uint64) Typist {
	return &gapTypist{r: rand.New(rand.NewPCG(seed, 0x7479))}
}}

func (g *gapTypist) Next() (time.Duration, []byte) {
	ms := max(30, 140*math.Exp(0.6*g.r.NormFloat64()))
	if g.pause {
		ms = 300 + g.r.Float64()*5700
	}
	g.pause = g.r.IntN(40) == 0
	g.i++
	if g.pause {
		return dur(ms), []byte{keyEnter}
	}
	return dur(ms), []byte{byte('a' + g.i%26)}
}

func dur(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }

// draw is one read of a recording: the gap before it and what it held.
type draw struct {
	gap                    time.Duration
	letters, enter, backsp int
}

// recordedTypist replays the gaps and the sizes of the reads of a
// recording, drawn from its empirical distribution with the run's seed:
// each read is a gap and its read, taken together, so a dictated burst
// keeps the gap that came before it.
type recordedTypist struct {
	r     *rand.Rand
	draws []draw
	i     int
}

// Recorded is a typist from the reads of keygaps recordings. A read of N
// printable runes is N bytes in one read, as dictation sends them.
func Recorded(name string, reads [][]keygaps.Read) (TypistSource, error) {
	var draws []draw
	for _, rs := range reads {
		for i := 1; i < len(rs); i++ {
			c := rs[i].Counts
			d := draw{gap: rs[i].At - rs[i-1].At, enter: c.Enter, backsp: c.Backspace}
			// A printable rune is one byte, as dictation sends them; an
			// escape sequence, a pasted byte and any other key are typed as
			// one letter each: the echo server writes each at the cursor,
			// so each read has an echo to wait for, as a shell's cursor
			// move or redraw is.
			d.letters = c.Printable + c.Escape + c.PasteBytes + c.Other
			if d.letters+d.enter+d.backsp == 0 {
				d.letters = 1
			}
			if d.gap < 0 {
				continue
			}
			draws = append(draws, d)
		}
	}
	if len(draws) == 0 {
		return TypistSource{}, fmt.Errorf("recordings %s: no gaps between reads", name)
	}
	return TypistSource{Name: name, New: func(seed uint64) Typist {
		return &recordedTypist{r: rand.New(rand.NewPCG(seed, 0x726563)), draws: draws}
	}}, nil
}

func (t *recordedTypist) Next() (time.Duration, []byte) {
	d := t.draws[t.r.IntN(len(t.draws))]
	var b []byte
	for range d.backsp {
		b = append(b, keyBackspace)
	}
	for range d.letters {
		b = append(b, byte('a'+t.i%26))
		t.i++
	}
	for range d.enter {
		b = append(b, keyEnter)
	}
	return d.gap, b
}

// LoadRecordings reads every recordings/*.tsv under dir, one typist for
// each label in the file names (keygaps-LABEL-....tsv). It returns none,
// and no error, when there are no files.
func LoadRecordings(dir string) ([]TypistSource, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.tsv"))
	if err != nil {
		return nil, fmt.Errorf("listing the recordings: %w", err)
	}
	byLabel := map[string][][]keygaps.Read{}
	for _, f := range files {
		reads, err := readRecording(f)
		if err != nil {
			return nil, err
		}
		byLabel[label(filepath.Base(f))] = append(byLabel[label(filepath.Base(f))], reads)
	}
	var labels []string
	for l := range byLabel {
		labels = append(labels, l)
	}
	sort.Strings(labels)
	var out []TypistSource
	for _, l := range labels {
		s, err := Recorded("recorded-"+l, byLabel[l])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func readRecording(name string) ([]keygaps.Read, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("opening a recording: %w", err)
	}
	defer f.Close()
	reads, err := keygaps.ParseRecording(f)
	if err != nil {
		return nil, fmt.Errorf("reading recording %s: %w", filepath.Base(name), err)
	}
	return reads, nil
}

// label is the LABEL of keygaps-LABEL-YYYYMMDD-HHMMSS.tsv, or the file's
// name without .tsv when it is not named so.
func label(base string) string {
	name := strings.TrimSuffix(base, ".tsv")
	if rest, ok := strings.CutPrefix(name, "keygaps-"); ok {
		// The date and the time follow the label, each after a '-'.
		if parts := splitLast(rest, 2); parts != nil {
			return parts[0]
		}
	}
	return name
}

// splitLast splits s at its last n '-'.
func splitLast(s string, n int) []string {
	var tail []string
	for range n {
		i := len(s) - 1
		for i >= 0 && s[i] != '-' {
			i--
		}
		if i < 0 {
			return nil
		}
		tail = append([]string{s[i+1:]}, tail...)
		s = s[:i]
	}
	return append([]string{s}, tail...)
}
