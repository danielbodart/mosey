package a2ui

import (
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// MaxUIDiff is the largest UI diff the client takes from the server: the
// client's Config.MaxRemoteBytes on the UI channel (ui.md §3.6, §15)
// [derived in ui.md §15: 64 surfaces of one create record each, with
// their write counts and MaxSurfaceImageBytes of pictures, 64 deletes
// and the count, rounded up to 5 MiB + 104 KiB].
const MaxUIDiff = 5_349_376

// Surfaces is the UI state, all the surfaces of a session, which the
// server sends on the UI channel (ui.md §3.1, §4). It satisfies ssp.State:
// Diff writes the TLV records of ui.md §4.2, and Apply reads them.
//
// A Surfaces is a map from seq to surface, and a surface is never changed
// in place (ui.md §4.4, copy on write). So Clone copies the map of
// pointers only, and the versions that SSP keeps share their surfaces.
type Surfaces struct {
	m map[uint64]*Surface
}

// NewSurfaces is the empty UI state, version 0 of both ends (ssp.md
// §1.3).
func NewSurfaces() *Surfaces { return &Surfaces{} }

// Clone is a copy. It shares the surfaces, which nothing changes in place.
func (s *Surfaces) Clone() *Surfaces { return &Surfaces{m: maps.Clone(s.m)} }

// Equal says whether two versions hold the same surfaces.
func (s *Surfaces) Equal(o *Surfaces) bool {
	return maps.EqualFunc(s.m, o.m, func(a, b *Surface) bool { return a == b || a.Equal(b) })
}

// Len is the number of surfaces.
func (s *Surfaces) Len() int { return len(s.m) }

// Get is the surface with the given seq.
func (s *Surfaces) Get(seq uint64) (*Surface, bool) {
	x, ok := s.m[seq]
	return x, ok
}

// All is the surfaces in the order of seq, the order of creation (ui.md
// §4.1, §11: surfaces in one place stack in that order).
func (s *Surfaces) All() iter.Seq[*Surface] {
	return func(yield func(*Surface) bool) {
		for _, seq := range slices.Sorted(maps.Keys(s.m)) {
			if !yield(s.m[seq]) {
				return
			}
		}
	}
}

// errState is every refusal of a change to the sender's UI state that
// the client would refuse (ui.md §4.4).
var errState = errors.New("a2ui: a UI state that the client would refuse")

// With is s with x added, or in place of the surface with its seq. It is
// the sender's way in: it refuses what the client would refuse, so the
// server never sends a diff that ends the session (ui.md §4.4). It reads
// x's create record back as the client would, and wants x again: so x is
// readable, with a hop chain that passes hop.Chain.Check, a strict
// component tree of catalog v1 with no local-only component, and a data
// model within the bounds. Then x's create record body is at most
// MaxSurface, and the state at most MaxSurfaces surfaces. x's components
// come from NewSurface or Surface.Apply. s does not change.
func (s *Surfaces) With(x *Surface) (*Surfaces, error) {
	if x.Unreadable {
		return nil, fmt.Errorf("%w: surface %d is unreadable", errState, x.Seq)
	}
	if err := x.Hops.Check(); err != nil {
		return nil, fmt.Errorf("%w: surface %d: %w", errState, x.Seq, err)
	}
	if err := x.checkData(); err != nil {
		return nil, fmt.Errorf("%w: surface %d: a data model that is not an object within the bounds: %v", errState, x.Seq, err)
	}
	body := x.AppendCreate(nil)
	var d decoder
	got, err := d.readCreate(tlv.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: surface %d: %w", errState, x.Seq, err)
	}
	if d.lossy || !got.Equal(x) {
		return nil, fmt.Errorf("%w: surface %d does not read back as itself", errState, x.Seq)
	}
	if n := x.Size(); n > MaxSurface {
		return nil, fmt.Errorf("%w: surface %d is %d bytes, over %d", errState, x.Seq, n, MaxSurface)
	}
	if _, ok := s.m[x.Seq]; !ok && len(s.m) >= MaxSurfaces {
		return nil, fmt.Errorf("%w: more than %d surfaces", errState, MaxSurfaces)
	}
	n := s.Clone()
	if n.m == nil {
		n.m = map[uint64]*Surface{}
	}
	n.m[x.Seq] = x
	return n, nil
}

// Without is s with no surface of the given seq. s does not change.
func (s *Surfaces) Without(seq uint64) *Surfaces {
	n := s.Clone()
	delete(n.m, seq)
	return n
}

// Diff is the UI diff that turns from into s (ui.md §4.4): in the order of
// seq, a delete for each surface that went, a create for each new one, and
// for each that changed the shortest of a create and an update with data
// records. It is empty when nothing changed. Only the sender diffs, and
// the sender holds no unreadable surface (With refuses one).
func (s *Surfaces) Diff(from *Surfaces) []byte {
	seqs := slices.Sorted(maps.Keys(s.m))
	for seq := range from.m {
		if _, ok := s.m[seq]; !ok {
			seqs = append(seqs, seq)
		}
	}
	slices.Sort(seqs)
	var (
		body  []byte
		count uint64
		rec   []byte
	)
	for _, seq := range seqs {
		x, inTo := s.m[seq]
		y, inFrom := from.m[seq]
		switch {
		case !inTo:
			rec = tlv.AppendUvarint(rec[:0], seq)
			body = tlv.AppendKindRecord(body, recDelete, rec)
			count++
		case x.Unreadable:
			// Not on the sender (With refuses one); nothing to write.
		case inFrom && (x == y || x.Equal(y)):
		default:
			var n uint64
			body, n = appendChange(body, x, y)
			count += n
		}
	}
	if count == 0 {
		return nil
	}
	return append(tlv.AppendUvarint(nil, count), body...)
}

// appendChange appends the records that turn y (nil when new) into x, and
// gives their count (ui.md §4.4). A new surface, a change to its fields
// other than the components and the data model, or a component that went
// gives create. Else an update with the changed and new components, data
// records at the deepest changed paths, and a writes record when the
// write counts changed, unless those together are
// longer than the create record: so a surface change is never longer than
// its create record, and a diff stays within MaxUIDiff.
func appendChange(b []byte, x, y *Surface) ([]byte, uint64) {
	create := tlv.AppendKindRecord(nil, recCreate, x.AppendCreate(nil))
	if y == nil || y.Unreadable || !sameFields(x, y) {
		return append(b, create...), 1
	}
	var changed []*Component
	for _, id := range slices.Sorted(maps.Keys(x.Components)) {
		c := x.Components[id]
		if old, ok := y.Components[id]; !ok || old != c && !old.Equal(c) {
			changed = append(changed, c)
		}
	}
	for id := range y.Components {
		if _, ok := x.Components[id]; !ok {
			// There is no record that removes a component (ui.md §4.2).
			return append(b, create...), 1
		}
	}
	var (
		recs []byte
		n    uint64
	)
	if len(changed) > 0 {
		recs = tlv.AppendKindRecord(recs, recUpdate, appendUpdate(nil, x.Seq, changed))
		n++
	}
	var data []dataChange
	diffData(nil, y.Data, x.Data, &data)
	if len(data) > maxDataRecords {
		data = []dataChange{{path: Pointer{}, value: x.Data}}
	}
	for _, d := range data {
		recs = tlv.AppendKindRecord(recs, recData, appendData(nil, x.Seq, d.path, d.value))
		n++
	}
	if !x.Writes.Equal(y.Writes) {
		recs = tlv.AppendKindRecord(recs, recWrites, appendWrites(nil, x.Seq, x.Writes))
		n++
	}
	if len(recs) > len(create) {
		return append(b, create...), 1
	}
	return append(b, recs...), n
}

// sameFields says whether two surfaces agree in all but their components
// and data model: what an update and data records cannot change.
func sameFields(x, y *Surface) bool {
	return x.Seq == y.Seq && x.Hops.Equal(y.Hops) && x.SendDataModel == y.SendDataModel &&
		x.Group == y.Group && x.Label == y.Label && x.FrameOff == y.FrameOff &&
		slices.EqualFunc(x.Keys, y.Keys, func(a, b KeyBinding) bool { return a.Key == b.Key && a.Action.equal(b.Action) })
}

// dataChange is one data record: the value to set at a path, or null to
// delete what is there [A2UI updateDataModel].
type dataChange struct {
	path  Pointer
	value Value
}

// diffData appends the data changes that turn a into b at p, at the
// deepest paths that changed (ui.md §4.4) [S13 a2ui/surface.go]: into
// objects, and into arrays of the same length; a member that went is a
// null. A change that a data record cannot say sets the whole value at p
// in its place: a null value, since a null at a path deletes [A2UI], and
// a member whose key is "", since no pointer reaches it (ParsePointer).
// b is never null where this sets it: the root is an object, and each
// call below this one is for a value that is not null. A path longer
// than MaxPath, which the client refuses (readRecord), also sets the
// whole value at p: a key may be up to MaxString bytes. p itself always
// fits: "/" does, and each call below this one checks its own path.
func diffData(p Pointer, a, b Value, out *[]dataChange) {
	if a.Equal(b) {
		return
	}
	switch {
	case a.Kind == Object && b.Kind == Object && deepObject(a, b) && objectPathsFit(p, a, b):
		for _, m := range a.O {
			if _, ok := get(b, m.K); !ok {
				*out = append(*out, dataChange{path: child(p, m.K), value: NullValue()})
			}
		}
		for _, m := range b.O {
			old, _ := get(a, m.K)
			diffData(child(p, m.K), old, m.V, out)
		}
	case a.Kind == Array && b.Kind == Array && len(a.A) == len(b.A) && deepArray(a, b) &&
		pathFits(child(p, strconv.Itoa(len(b.A)-1))):
		for i := range b.A {
			diffData(child(p, strconv.Itoa(i)), a.A[i], b.A[i], out)
		}
	default:
		*out = append(*out, dataChange{path: slices.Clone(p), value: b})
	}
}

// deepObject says whether the changes from object a to object b can go
// at the members' paths: no member whose key is "" changed, and no
// member's new value is null.
func deepObject(a, b Value) bool {
	for _, m := range b.O {
		if old, ok := get(a, m.K); !ok || !old.Equal(m.V) {
			if m.K == "" || m.V.Kind == Null {
				return false
			}
		}
	}
	for _, m := range a.O {
		if _, ok := get(b, m.K); !ok && m.K == "" {
			return false
		}
	}
	return true
}

// deepArray says whether the changes from array a to array b, of one
// length, can go at the items' paths: no item's new value is null, as a
// null at an index removes the item [A2UI].
func deepArray(a, b Value) bool {
	for i := range b.A {
		if b.A[i].Kind == Null && !a.A[i].Equal(b.A[i]) {
			return false
		}
	}
	return true
}

// objectPathsFit says whether the path of each member that changed or
// went, from object a to object b, is at most MaxPath bytes (ui.md §4.4).
// A deeper path is longer still, so a member whose path fits is the only
// kind that diffData goes into.
func objectPathsFit(p Pointer, a, b Value) bool {
	for _, m := range b.O {
		if old, ok := get(a, m.K); (!ok || !old.Equal(m.V)) && !pathFits(child(p, m.K)) {
			return false
		}
	}
	for _, m := range a.O {
		if _, ok := get(b, m.K); !ok && !pathFits(child(p, m.K)) {
			return false
		}
	}
	return true
}

// pathFits says whether a data record can carry p: the client reads its
// path with a bound of MaxPath (readRecord, ui.md §4.2).
func pathFits(p Pointer) bool { return len(p.String()) <= MaxPath }

func child(p Pointer, t string) Pointer { return append(slices.Clone(p), t) }

// Apply turns s into the version that the diff was made towards (ui.md
// §4.4). The diff is the server's and so hostile: Apply reads and checks
// every record in full and applies them to a copy, then checks the result,
// and commits all of them or none. On an error s is exactly as it was.
//
// The result checks bound what many versions can build up: each changed
// surface's data model is within the bounds of a value, its create record
// body is at most MaxSurface, and the state holds at most MaxSurfaces
// surfaces. A Terminal or a Surfaces component in a catalog 1 surface
// refuses the diff (errLocalOnly), and so ends the session (screen.md
// §5.9). In a surface of another catalog, codes 6 and 7 are not those
// components, so they refuse nothing (ui.md §4.2).
func (s *Surfaces) Apply(diff []byte) error {
	if len(diff) == 0 {
		return nil
	}
	if len(diff) > MaxUIDiff {
		return fmt.Errorf("a2ui: %w", malformed("a UI diff of %d bytes, over %d", len(diff), MaxUIDiff))
	}
	var d decoder
	recs, err := d.decodeDiff(diff)
	if err != nil {
		return fmt.Errorf("a2ui: reading a UI diff: %w", err)
	}
	work := maps.Clone(s.m)
	if work == nil {
		work = map[uint64]*Surface{}
	}
	changed := map[uint64]bool{}
	for i := range recs {
		if err := applyRecord(work, &recs[i]); err != nil {
			return fmt.Errorf("a2ui: applying record %d of a UI diff: %w", i, err)
		}
		changed[recs[i].seq] = true
	}
	if len(work) > MaxSurfaces {
		return fmt.Errorf("a2ui: %w", malformed("a UI diff that leaves %d surfaces, over %d", len(work), MaxSurfaces))
	}
	for seq := range changed {
		if x, ok := work[seq]; ok && !x.Unreadable {
			if err := x.checkData(); err != nil {
				return fmt.Errorf("a2ui: %w", malformed("a UI diff that leaves surface %d's data model outside the bounds: %v", seq, err))
			}
			if n := x.Size(); n > MaxSurface {
				return fmt.Errorf("a2ui: %w", malformed("a UI diff that leaves surface %d at %d bytes, over %d", seq, n, MaxSurface))
			}
		}
	}
	s.m = work
	return nil
}

// applyRecord applies one record to work, a copy of the state's map. It
// makes a new surface for each change, and never changes one in place.
func applyRecord(work map[uint64]*Surface, r *record) error {
	if r.kind == recCreate {
		work[r.seq] = r.surface
		return nil
	}
	x, ok := work[r.seq]
	if !ok {
		return malformed("no surface %d", r.seq)
	}
	switch {
	case r.kind == recDelete:
		delete(work, r.seq)
		return nil
	case x.Unreadable:
		// Other records for an unreadable surface are skipped (ui.md
		// §4.2).
		return nil
	}
	switch r.kind {
	case recUpdate:
		if r.unreadable {
			work[r.seq] = &Surface{Seq: x.Seq, Hops: x.Hops, Group: x.Group, Unreadable: true}
			return nil
		}
		n := *x
		n.Components = maps.Clone(x.Components)
		if n.Components == nil {
			n.Components = map[string]*Component{}
		}
		for _, c := range r.components {
			n.Components[c.ID] = c
		}
		if err := n.checkTree(); err != nil {
			return fmt.Errorf("%w: surface %d: %w", tlv.ErrMalformed, r.seq, err)
		}
		work[r.seq] = &n
	case recData:
		v, err := Set(x.Data, r.path, r.value)
		if err == nil && v.Kind != Object {
			err = errors.New("the data model is not an object")
		}
		// The data model's bounds are checked once for each surface, on
		// the result (Apply): a check after each record would read the
		// whole model up to MaxUIRecords times.
		if err != nil {
			return fmt.Errorf("%w: surface %d at %s: %w", tlv.ErrMalformed, r.seq, r.path, err)
		}
		n := *x
		n.Data = v
		work[r.seq] = &n
	case recWrites:
		n := *x
		n.Writes = r.writes
		work[r.seq] = &n
	}
	return nil
}
