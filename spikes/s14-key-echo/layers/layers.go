package layers

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/spikes/s14-key-echo/ssp"
)

// The sub-state ids of ui.md §3.1.
const (
	idTerminal = 0x01
	idUI       = 0x02
)

// MaxSubStates is ui.md §3.2's bound on the count of records.
const MaxSubStates = 8

// MaxSurface is the largest surface, ui.md §4.3 and §15.
const MaxSurface = 16384

// MaxSurfaces bounds the surfaces of the toy [D: the spike uses at most
// three].
const MaxSurfaces = 16

// surface is one surface of the toy `ui` sub-state. data is never written
// once a State holds it, so clones share it. at and seq are stamps
// (ui.md §3.3): when the change entered pending, and its order. Equal and
// the diff ignore them.
type surface struct {
	data []byte
	at   time.Time
	seq  uint64
}

// Policy is the fit's settings and the container's stamps that are not
// part of its value (ui.md §3.3): the time of the last key event, of the
// last UI change of more than one fragment, and since when each waiting
// surface change has waited. Every clone of a State shares its Policy.
type Policy struct {
	// Fit says whether the State is a Fitter in effect. Without it, Fit
	// returns pending whole, as SSP numbers any object today (design 2
	// without the fit).
	Fit bool
	// Hold is UIHold and Starve is UIStarve (ui.md §3.5).
	Hold, Starve time.Duration

	mu      sync.Mutex
	lastKey time.Time
	lastBig time.Time
	waiting map[uint8]time.Time
	// Big counts the UI changes of more than one fragment the fit let go,
	// and Starved those it let go by rule 5.
	big, starved int
}

// Typed stamps a key event: proto calls it when it writes one to the pty
// (ui.md §3.3).
func (p *Policy) Typed(now time.Time) {
	p.mu.Lock()
	p.lastKey = now
	p.mu.Unlock()
}

// Counts is how many large changes the fit let go, and how many of those
// went by starvation (rule 5).
func (p *Policy) Counts() (big, starved int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.big, p.starved
}

// State is the container. Its zero value is not usable; call New.
type State struct {
	term *screen.Grid
	ui   map[uint8]surface
	pol  *Policy
	seq  *uint64
}

// New is a container with term as its terminal (nil for none, ui.md
// §3.7), no surfaces, and pol, which may be nil for no fit.
func New(term *screen.Grid, pol *Policy) *State {
	if pol == nil {
		pol = &Policy{}
	}
	return &State{term: term, ui: map[uint8]surface{}, pol: pol, seq: new(uint64)}
}

// Terminal is the terminal sub-state, for the owner to change in place.
func (s *State) Terminal() *screen.Grid { return s.term }

// Policy is the State's shared Policy.
func (s *State) Policy() *Policy { return s.pol }

// SetSurface changes surface id to data, stamped with now. The State
// keeps data; the caller must not change it later.
func (s *State) SetSurface(id uint8, data []byte, now time.Time) {
	*s.seq++
	s.ui[id] = surface{data: data, at: now, seq: *s.seq}
}

// Surface is surface id's bytes, or nil.
func (s *State) Surface(id uint8) []byte { return s.ui[id].data }

// Clone shares the surfaces and the grid's rows, which neither copy
// changes in place.
func (s *State) Clone() *State {
	c := &State{ui: maps.Clone(s.ui), pol: s.pol, seq: s.seq}
	if s.term != nil {
		c.term = s.term.Clone()
	}
	return c
}

// Equal compares the terminals and the bytes of each surface.
func (s *State) Equal(o *State) bool {
	if (s.term == nil) != (o.term == nil) || s.term != nil && !s.term.Equal(o.term) {
		return false
	}
	return sameUI(s.ui, o.ui)
}

func sameUI(a, b map[uint8]surface) bool {
	if len(a) != len(b) {
		return false
	}
	for id, x := range a {
		y, ok := b[id]
		if !ok || !sameBytes(x.data, y.data) {
			return false
		}
	}
	return true
}

// sameBytes is bytes.Equal with a fast path for a shared slice, which is
// the usual case between versions.
func sameBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) > 0 && &a[0] == &b[0] {
		return true
	}
	return bytes.Equal(a, b)
}

// changed is the ids of the surfaces of to that differ from from, in
// increasing order.
func changed(from, to map[uint8]surface) []uint8 {
	var ids []uint8
	for id, x := range to {
		if y, ok := from[id]; !ok || !sameBytes(x.data, y.data) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Diff is ui.md §3.2's frame: the records of the sub-states that changed.
func (s *State) Diff(from *State) []byte {
	var term []byte
	if s.term != nil {
		term = s.term.Diff(from.term)
	}
	ids := changed(from.ui, s.ui)
	count := 0
	if len(term) > 0 {
		count++
	}
	if len(ids) > 0 {
		count++
	}
	b := binary.AppendUvarint(nil, uint64(count))
	if len(term) > 0 {
		b = binary.AppendUvarint(b, uint64(1+len(term)))
		b = append(b, idTerminal)
		b = append(b, term...)
	}
	if len(ids) > 0 {
		var sub []byte
		sub = binary.AppendUvarint(sub, uint64(len(ids)))
		for _, id := range ids {
			d := s.ui[id].data
			sub = append(sub, id)
			sub = binary.AppendUvarint(sub, uint64(len(d)))
			sub = append(sub, d...)
		}
		b = binary.AppendUvarint(b, uint64(1+len(sub)))
		b = append(b, idUI)
		b = append(b, sub...)
	}
	return b
}

// ErrInvalidDiff is what Apply's errors wrap.
var ErrInvalidDiff = errors.New("layers: invalid diff")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidDiff}, args...)...)
}

// reader reads the fields of a diff.
type reader struct {
	b   []byte
	err error
}

func (r *reader) uvarint(what string, max uint64) uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 || v > max {
		r.err = invalid("%s is not a uvarint of at most %d", what, max)
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) bytes(what string, n uint64) []byte {
	if r.err != nil {
		return nil
	}
	if n > uint64(len(r.b)) {
		r.err = invalid("%s is longer than the bytes left", what)
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

// Apply checks the whole diff, then applies the `ui` sub-diff to a copy,
// the terminal sub-diff in place (screen.Grid.Apply leaves the grid as it
// was on error), and commits the copy only if both succeed (ui.md §3.3).
func (s *State) Apply(diff []byte) error {
	r := &reader{b: diff}
	count := r.uvarint("the count", MaxSubStates)
	var term, uiSub []byte
	last := -1
	for range count {
		n := r.uvarint("a record length", uint64(len(r.b)))
		if r.err == nil && n == 0 {
			r.err = invalid("an empty record")
		}
		rec := r.bytes("a record", n)
		if r.err != nil {
			return r.err
		}
		id := int(rec[0])
		if id <= last {
			return invalid("record %#x after %#x", id, last)
		}
		last = id
		switch {
		case id == idTerminal && s.term != nil:
			term = rec[1:]
		case id == idUI:
			uiSub = rec[1:]
		case id < 0x80:
			return invalid("unknown critical sub-state %#x", id)
		}
	}
	if r.err != nil {
		return r.err
	}
	if len(r.b) != 0 {
		return invalid("%d bytes after the records", len(r.b))
	}
	ui := s.ui
	if uiSub != nil {
		ui = maps.Clone(s.ui)
		u := &reader{b: uiSub}
		n := u.uvarint("the surface count", MaxSurfaces)
		lastID := -1
		for range n {
			id := u.bytes("a surface id", 1)
			if u.err != nil {
				break
			}
			if int(id[0]) <= lastID {
				return invalid("surface %d after %d", id[0], lastID)
			}
			lastID = int(id[0])
			size := u.uvarint("a surface length", MaxSurface)
			data := u.bytes("a surface", size)
			if u.err != nil {
				break
			}
			ui[id[0]] = surface{data: bytes.Clone(data)}
		}
		if u.err != nil {
			return u.err
		}
		if len(u.b) != 0 {
			return invalid("%d bytes after the surfaces", len(u.b))
		}
		if len(ui) > MaxSurfaces {
			return invalid("%d surfaces", len(ui))
		}
	}
	if term != nil {
		if err := s.term.Apply(term); err != nil {
			return fmt.Errorf("applying the terminal record: %w", err)
		}
	}
	s.ui = ui
	return nil
}

// uvarintLen is the length of v as a uvarint.
func uvarintLen(v uint64) int {
	n := 1
	for v >= 0x80 {
		v >>= 7
		n++
	}
	return n
}

// diffLen is the length of Diff for a terminal sub-diff of termLen bytes
// and a `ui` sub-state ui, from acked's surfaces, without making it.
func diffLen(termLen int, acked, ui map[uint8]surface) int {
	count, n := 0, 0
	if termLen > 0 {
		count++
		n += uvarintLen(uint64(1+termLen)) + 1 + termLen
	}
	ids := changed(acked, ui)
	if len(ids) > 0 {
		count++
		sub := uvarintLen(uint64(len(ids)))
		for _, id := range ids {
			l := len(ui[id].data)
			sub += 1 + uvarintLen(uint64(l)) + l
		}
		n += uvarintLen(uint64(1+sub)) + 1 + sub
	}
	return uvarintLen(uint64(count)) + n
}

// changeLen is the length of the record of one surface change in the
// `ui` sub-diff: what ui.md §3.5 calls the size of a surface change.
func changeLen(data []byte) int {
	return 1 + uvarintLen(uint64(len(data))) + len(data)
}

var _ ssp.Fitter[*State] = (*State)(nil)

// Fit is ui.md §3.5's fit, rules 1 to 7. With Policy.Fit unset it
// returns pending whole, as SSP numbers an object that is not a Fitter.
func (s *State) Fit(acked, latest *State, room ssp.Room) (*State, time.Time) {
	if !s.pol.Fit {
		return s.Clone(), time.Time{}
	}
	p := s.pol
	p.mu.Lock()
	defer p.mu.Unlock()
	// Rule 7: the fit reads the time itself.
	now := time.Now()
	holdEnd := p.lastKey.Add(p.Hold)
	if e := p.lastBig.Add(p.Hold); e.After(holdEnd) {
		holdEnd = e
	}
	inHold := p.Hold > 0 && now.Before(holdEnd)

	// Rule 1: the terminal is always pending's. Rule 2: the ui starts as
	// latest's. Rule 7: next shares nothing mutable with pending (the
	// grid is copy on write, and surfaces are never written in place).
	next := &State{ui: maps.Clone(latest.ui), pol: s.pol, seq: s.seq}
	termLen := 0
	if s.term != nil {
		next.term = s.term.Clone()
		termLen = len(s.term.Diff(acked.term))
	}

	// The waiting changes: each surface whose bytes differ from latest's,
	// in the order of seq.
	waits := changed(latest.ui, s.ui)
	slices.SortFunc(waits, func(a, b uint8) int { return cmp.Compare(s.ui[a].seq, s.ui[b].seq) })
	if p.waiting == nil {
		p.waiting = map[uint8]time.Time{}
	}
	for id := range p.waiting {
		if !slices.Contains(waits, id) {
			delete(p.waiting, id)
		}
	}
	for _, id := range waits {
		// A surface that changes again while it waits keeps the time its
		// first waiting change entered pending, so that a surface that
		// changes all the time still starves out (rule 5).
		if _, ok := p.waiting[id]; !ok {
			p.waiting[id] = s.ui[id].at
		}
	}

	// Rule 3: the room.
	limit := room.Burst
	if inHold {
		limit = room.Fragment
	}
	// Rule 4: whole surface changes, in the order of seq, while the diff
	// from acked stays within the room. A change that does not fit is
	// passed over, so a small change still goes past a large one that
	// waits [D: the spike's reading of "in the order of seq"].
	added := false
	take := func(id uint8) {
		next.ui[id] = s.ui[id]
		delete(p.waiting, id)
		added = true
		if changeLen(s.ui[id].data) > room.Fragment {
			p.lastBig = now
			p.big++
		}
	}
	for _, id := range waits {
		trial := maps.Clone(next.ui)
		trial[id] = s.ui[id]
		if diffLen(termLen, acked.ui, trial) <= limit {
			take(id)
		}
	}
	// Rule 5: out of the hold, the oldest waiting change goes anyway once
	// it has waited UIStarve.
	left := slices.DeleteFunc(slices.Clone(waits), func(id uint8) bool { return sameBytes(next.ui[id].data, s.ui[id].data) })
	if !added && !inHold && len(left) > 0 {
		oldest := left[0]
		for _, id := range left {
			if p.waiting[id].Before(p.waiting[oldest]) {
				oldest = id
			}
		}
		if !now.Before(p.waiting[oldest].Add(p.Starve)) {
			take(oldest)
			p.starved++
			left = slices.DeleteFunc(left, func(id uint8) bool { return id == oldest })
		}
	}
	// Rule 7: retry is the end of the hold or the time at which the
	// oldest waiting change starves, whichever is first. In the hold no
	// change starves (rule 5), so there it is the end of the hold.
	var retry time.Time
	switch {
	case len(left) == 0:
	case inHold:
		retry = holdEnd
	default:
		for _, id := range left {
			if t := p.waiting[id].Add(p.Starve); retry.IsZero() || t.Before(retry) {
				retry = t
			}
		}
	}
	return next, retry
}
