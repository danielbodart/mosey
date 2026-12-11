package keygaps

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// PauseGap is the gap above which a gap counts as a pause: Dan stops to
	// think. 2 s is Dan's choice in the S14 brief [D].
	PauseGap = 2 * time.Second
	// AwayGap is the gap above which Dan is away from the keyboard. Such
	// gaps are left out of the percentiles, because they say nothing about
	// how he types. 30 s is Dan's choice in the S14 brief [D].
	AwayGap = 30 * time.Second
)

// Read is one record line of a recording.
type Read struct {
	At     time.Duration
	Bytes  int
	Counts Counts
}

// maxLine bounds a record line. Nine fields of at most 20 digits and their
// tabs are less than 200 bytes [derived].
const maxLine = 256

// ParseRecording reads the record lines of a recording. It skips the
// lines that start with '#'.
func ParseRecording(r io.Reader) ([]Read, error) {
	var reads []Read
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, maxLine), maxLine)
	line := 0
	for s.Scan() {
		line++
		text := s.Text()
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		f := strings.Split(text, "\t")
		if len(f) != len(Columns) {
			return nil, fmt.Errorf("line %d: %d fields, want %d", line, len(f), len(Columns))
		}
		var v [9]int64
		for i, s := range f {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("line %d, field %s: not a count", line, Columns[i])
			}
			v[i] = n
		}
		reads = append(reads, Read{
			At:    time.Duration(v[0]) * time.Microsecond,
			Bytes: int(v[1]),
			Counts: Counts{
				Printable: int(v[2]), Enter: int(v[3]), Backspace: int(v[4]),
				Escape: int(v[5]), Paste: int(v[6]), PasteBytes: int(v[7]), Other: int(v[8]),
			},
		})
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("reading line %d: %w", line+1, err)
	}
	return reads, nil
}

// Stats are the statistics of one or more recordings.
type Stats struct {
	Reads int
	// Gaps are the gaps between reads up to AwayGap, sorted. The gap
	// before the first read of a recording is not a gap.
	Gaps []time.Duration
	// Away is the number of gaps longer than AwayGap.
	Away int
	// Pauses is the number of gaps longer than PauseGap, Away included.
	Pauses int
	// Bursts are the printable counts of the reads with more than one
	// printable rune, sorted.
	Bursts []int
	// Pastes is the number of bracketed pastes.
	Pastes int
}

// Summarize gives the statistics of one recording.
func Summarize(reads []Read) Stats {
	var s Stats
	s.add(reads)
	s.sort()
	return s
}

// Pool gives the statistics of several recordings together. Gaps are
// taken within each recording only.
func Pool(recordings [][]Read) Stats {
	var s Stats
	for _, r := range recordings {
		s.add(r)
	}
	s.sort()
	return s
}

func (s *Stats) add(reads []Read) {
	s.Reads += len(reads)
	for i, r := range reads {
		if r.Counts.Printable > 1 {
			s.Bursts = append(s.Bursts, r.Counts.Printable)
		}
		s.Pastes += r.Counts.Paste
		if i == 0 {
			continue
		}
		gap := r.At - reads[i-1].At
		if gap > PauseGap {
			s.Pauses++
		}
		if gap > AwayGap {
			s.Away++
			continue
		}
		s.Gaps = append(s.Gaps, gap)
	}
}

func (s *Stats) sort() {
	slices.Sort(s.Gaps)
	slices.Sort(s.Bursts)
}

// Percentile is the nearest-rank percentile p (0 < p ≤ 100) of sorted:
// the smallest value with at least p% of the values at or below it. It
// is the zero value for an empty slice.
func Percentile[T any](sorted []T, p float64) T {
	var zero T
	if len(sorted) == 0 {
		return zero
	}
	i := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	return sorted[min(max(i, 0), len(sorted)-1)]
}

// summaryPercentiles are the percentiles that Write gives.
var summaryPercentiles = []float64{50, 90, 95, 99}

func ms(d time.Duration) string {
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 1, 64)
}

// Write prints the statistics under the name.
func (s Stats) Write(w io.Writer, name string) {
	fmt.Fprintf(w, "%s\n", name)
	fmt.Fprintf(w, "  reads           %d\n", s.Reads)
	fmt.Fprintf(w, "  gaps            %d (%d gaps over %s left out: away)\n", len(s.Gaps), s.Away, AwayGap)
	if len(s.Gaps) > 0 {
		fmt.Fprintf(w, "  gap ms         ")
		for _, p := range summaryPercentiles {
			fmt.Fprintf(w, " p%g=%s", p, ms(Percentile(s.Gaps, p)))
		}
		fmt.Fprintf(w, " max=%s\n", ms(s.Gaps[len(s.Gaps)-1]))
	}
	fmt.Fprintf(w, "  pauses          %d (gaps over %s)\n", s.Pauses, PauseGap)
	share := 0.0
	if s.Reads > 0 {
		share = 100 * float64(len(s.Bursts)) / float64(s.Reads)
	}
	fmt.Fprintf(w, "  bursts          %d (%.1f%% of reads carry more than one printable rune)\n", len(s.Bursts), share)
	if len(s.Bursts) > 0 {
		fmt.Fprintf(w, "  burst runes    ")
		for _, p := range summaryPercentiles {
			fmt.Fprintf(w, " p%g=%d", p, Percentile(s.Bursts, p))
		}
		fmt.Fprintf(w, " max=%d\n", s.Bursts[len(s.Bursts)-1])
	}
	fmt.Fprintf(w, "  pastes          %d\n", s.Pastes)
}
