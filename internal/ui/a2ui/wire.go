package a2ui

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/danielbodart/mosey/internal/ui/datetime"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The records of a UI diff on the wire (ui.md §4.2). A diff is a count,
// then the records; each record is a kind, a length and a body, and bit 7
// of the kind marks a record that a receiver may ignore.
const (
	recCreate = 0x01
	recUpdate = 0x02
	recData   = 0x03
	recDelete = 0x04
	recWrites = 0x05
)

// MaxUIRecords bounds the records of one UI diff: 1,216 [derived in
// ui.md §4.2: each surface in to gives one create, or one update, at
// most maxDataRecords data records and one writes record; each surface
// that went gives one delete; so at most 18 × MaxSurfaces + MaxSurfaces].
const MaxUIRecords = (2+maxDataRecords)*MaxSurfaces + MaxSurfaces

// maxDataRecords is the most data records that a diff sends for one
// surface; past it, one record carries the whole data model at "/"
// (ui.md §4.4) [S13 a2ui/surface.go].
const maxDataRecords = 16

// The bits of a create record's flags (ui.md §4.2). The set is open: a
// bit that this build does not know reads as 0 (versioning.md §8.2 rule
// 5), since a dropped bit only shows a frame or sends the owner less.
const (
	flagSendDataModel = 1 << 0
	flagFrameOff      = 1 << 1
	flagsKnown        = flagSendDataModel | flagFrameOff
)

// The forms of a dynamic property and of a ChildList on the wire (ui.md
// §4.2, "Properties"). The set of a ChildList is closed. The set of a
// property's dynamic value is open: a form that this build does not know
// is a later release's (ErrUnknown), so that only its surface is
// unreadable (B8 of docs/plans/base-catalog-and-themes.md, §3.4). An
// action's context takes only a literal or a binding, and is closed.
const (
	dynLiteral       = 0
	dynBinding       = 1
	dynCall          = 2
	childrenIDs      = 0
	childrenTemplate = 1
)

// The forms of an Icon's name on the wire (ui.md §4.2). The set is open:
// a form that this build does not know is a later release's (ErrUnknown),
// as for a dynamic value.
const (
	// iconName is a name: its place in the catalog's list, a uvarint.
	iconName = 0
	// iconBinding is a binding to a name: its path, a str.
	iconBinding = 1
	// iconPath is an svgPath: a string's dynamic value.
	iconPath = 2
)

// errLocalOnly is a Terminal or a Surfaces component in a catalog 1
// surface in a diff from the wire. Only the local layout may hold them, so no document from the far
// side can shape, hide or hold a frame, or show the terminal [G20 (1)]
// (ui.md §4.4). It refuses the whole diff, and so ends the session
// (screen.md §5.9).
var errLocalOnly = fmt.Errorf("%w: a component that only the local layout may hold", tlv.ErrMalformed)

// malformed is a refusal of the whole diff: a message wrapped as
// tlv.ErrMalformed.
func malformed(format string, a ...any) error {
	return fmt.Errorf("%w: %s", tlv.ErrMalformed, fmt.Sprintf(format, a...))
}

// unknown is a refusal of a component, and so of its surface's record:
// a message wrapped as tlv.ErrUnknown.
func unknown(format string, a ...any) error {
	return fmt.Errorf("%w: %s", tlv.ErrUnknown, fmt.Sprintf(format, a...))
}

// --- Encoding ---

// AppendCreate appends s's create record body (ui.md §4.2): every field
// of the spec and no tail, with the components in id order, so one
// surface has one encoding. s must be readable and its hop chain must
// pass hop.Chain.Check.
func (s *Surface) AppendCreate(b []byte) []byte {
	return appendWriteList(s.appendOwned(b), s.Writes)
}

// appendOwned appends the create record body up to the write counts:
// what MaxSurface bounds (Size).
func (s *Surface) appendOwned(b []byte) []byte {
	b = tlv.AppendUvarint(b, s.Seq)
	b = tlv.AppendUvarint(b, CatalogV1)
	b = hop.Append(b, s.Hops)
	var flags byte
	if s.SendDataModel {
		flags |= flagSendDataModel
	}
	if s.FrameOff {
		flags |= flagFrameOff
	}
	b = append(b, flags)
	b = tlv.AppendStr(b, s.Group)
	b = tlv.AppendStr(b, s.Label)
	b = tlv.AppendUvarint(b, uint64(len(s.Keys)))
	var rec []byte
	for _, k := range s.Keys {
		rec = tlv.AppendStr(rec[:0], k.Key)
		rec = wireAction(rec, k.Action, true)
		b = tlv.AppendRecord(b, rec)
	}
	b = tlv.AppendValue(b, s.Data)
	ids := slices.Sorted(maps.Keys(s.Components))
	b = tlv.AppendUvarint(b, uint64(len(ids)))
	for _, id := range ids {
		rec = appendComponent(rec[:0], s.Components[id])
		b = tlv.AppendRecord(b, rec)
	}
	return b
}

// appendWriteList appends the write counts (ui.md §4.2): a count, then a
// record for each, with its path and its number.
func appendWriteList(b []byte, w Writes) []byte {
	b = tlv.AppendUvarint(b, uint64(len(w)))
	var rec []byte
	for _, x := range w {
		rec = tlv.AppendStr(rec[:0], x.Path.String())
		rec = tlv.AppendUvarint(rec, x.N)
		b = tlv.AppendRecord(b, rec)
	}
	return b
}

func appendWrites(b []byte, seq uint64, w Writes) []byte {
	return appendWriteList(tlv.AppendUvarint(b, seq), w)
}

// Size is the length of s's create record body without its write
// counts and without the bytes of its pictures: what MaxSurface bounds
// (ui.md §4.3, §5.3 step 5). The counts are proto's, so the owner's room
// does not change with them; MaxWrites bounds them apart. The pictures
// have their own bounds (MaxSurfaceImageBytes), so a surface with
// pictures can take more than one SSP burst (§3.5 of
// docs/plans/base-catalog-and-themes.md). A picture's type and length
// still count.
func (s *Surface) Size() int { return len(s.appendOwned(nil)) - s.ImageSize() }

func appendUpdate(b []byte, seq uint64, cs []*Component) []byte {
	b = tlv.AppendUvarint(b, seq)
	b = tlv.AppendUvarint(b, uint64(len(cs)))
	var rec []byte
	for _, c := range cs {
		rec = appendComponent(rec[:0], c)
		b = tlv.AppendRecord(b, rec)
	}
	return b
}

func appendData(b []byte, seq uint64, p Pointer, v Value) []byte {
	b = tlv.AppendUvarint(b, seq)
	b = tlv.AppendStr(b, p.String())
	return tlv.AppendValue(b, v)
}

// appendComponent appends a component's record body: its critical length
// and critical props, then its optional props (ui.md §4.2). It has no
// tail.
func appendComponent(b []byte, c *Component) []byte {
	def := c.Def()
	crit := tlv.AppendStr(nil, c.ID)
	crit = tlv.AppendUvarint(crit, uint64(c.Type))
	var opt []byte
	for _, p := range c.Props {
		pd, _ := def.PropByIndex(p.Index)
		if pd.Critical {
			crit = wireProp(crit, pd, p)
		} else {
			opt = wireProp(opt, pd, p)
		}
	}
	// The userMessage of the action, after every prop: its index is the
	// highest (UserMessageIndex).
	for _, p := range c.Props {
		if pd, _ := def.PropByIndex(p.Index); pd.Kind == KAction && p.Action.UserMessage != nil {
			opt = tlv.AppendUvarint(opt, UserMessageIndex)
			opt = tlv.AppendBytes(opt, wireDyn(nil, *p.Action.UserMessage))
		}
	}
	b = tlv.AppendCritical(b, crit)
	return append(b, opt...)
}

// wireProp appends one prop: its index, then its value with its length
// in front, so that a reader can skip a prop it does not know.
func wireProp(b []byte, pd *PropDef, p Prop) []byte {
	var v []byte
	switch pd.Kind {
	case KString, KNumber, KBool, KStringList:
		v = wireDyn(v, p.Dyn)
	case KLitNumber, KLitBool:
		v = tlv.AppendValue(v, p.Dyn.Lit)
	case KOptions, KTabs, KChecks:
		v = wirePairs(v, p.Pairs)
	case KImage:
		v = append(v, byte(slices.Index(imageTypes, p.Image.Type)))
		v = tlv.AppendBytes(v, p.Image.Data)
	case KIcon:
		switch {
		case p.Text == IconSVGPath:
			v = wireDyn(append(v, iconPath), p.Dyn)
		case p.Dyn.Bound:
			v = tlv.AppendStr(append(v, iconBinding), p.Dyn.Path)
		default:
			v = tlv.AppendUvarint(append(v, iconName), uint64(slices.Index(pd.Enum, p.Dyn.Lit.S)))
		}
	case KEnum:
		v = tlv.AppendUvarint(v, uint64(slices.Index(pd.Enum, p.Text)))
	case KChild, KGroup:
		v = tlv.AppendStr(v, p.Text)
	case KChildren:
		if t := p.Children.Template; t != nil {
			v = append(v, childrenTemplate)
			v = tlv.AppendStr(v, t.Component)
			v = tlv.AppendStr(v, t.Path)
		} else {
			v = append(v, childrenIDs)
			v = tlv.AppendUvarint(v, uint64(len(p.Children.IDs)))
			for _, id := range p.Children.IDs {
				v = tlv.AppendStr(v, id)
			}
		}
	case KAction:
		v = wireAction(v, p.Action, false)
	case KAccess:
		v = wireAccess(v, p.Access)
	}
	b = tlv.AppendUvarint(b, uint64(p.Index))
	return tlv.AppendBytes(b, v)
}

// The members of @accessibility on the wire (KAccess, ui.md §4.2): each
// is an index, then its value with its length in front, as a prop is, so
// that a reader skips a member of a later release.
const (
	accessLabel       = 1
	accessDescription = 2
	accessLive        = 3
	accessHidden      = 4
)

// wireAccess appends @accessibility (ui.md §4.2): the members that it
// has, in index order, each an index and its value in a record. label
// and description are a string's dynamic value, live its place in
// AccessLive, and hidden a boolean's dynamic value.
func wireAccess(b []byte, a *Access) []byte {
	var v []byte
	dyn := func(i uint64, d *Dyn) {
		if d != nil {
			b = tlv.AppendUvarint(b, i)
			b = tlv.AppendBytes(b, wireDyn(v[:0], *d))
		}
	}
	dyn(accessLabel, a.Label)
	dyn(accessDescription, a.Description)
	if a.Live != "" {
		b = tlv.AppendUvarint(b, accessLive)
		b = tlv.AppendBytes(b, tlv.AppendUvarint(v[:0], uint64(slices.Index(AccessLive, a.Live))))
	}
	dyn(accessHidden, a.Hidden)
	return b
}

// wirePairs appends a list of pairs (ui.md §4.2): a count, then a record
// for each, with its label as a dynamic value and its text as a str,
// then a tail, so that a later release can add a member to an option or
// a tab.
func wirePairs(b []byte, ps []Pair) []byte {
	b = tlv.AppendUvarint(b, uint64(len(ps)))
	var rec []byte
	for _, p := range ps {
		rec = wireDyn(rec[:0], p.Label)
		rec = tlv.AppendStr(rec, p.Text)
		b = tlv.AppendRecord(b, rec)
	}
	return b
}

func wireDyn(b []byte, d Dyn) []byte {
	if d.Call != nil {
		return wireCall(append(b, dynCall), d.Call)
	}
	if d.Bound {
		return tlv.AppendStr(append(b, dynBinding), d.Path)
	}
	return tlv.AppendValue(append(b, dynLiteral), d.Lit)
}

// wireCall appends a call (ui.md §4.2): the function's code, a count,
// then for each argument its parameter's index and its value, a dynamic
// value, or for a list a count and the dynamic values. c passed
// checkCall, so its function and parameters are in the table.
func wireCall(b []byte, c *Call) []byte {
	def, _ := LookupFunctionCode(c.Fn)
	b = tlv.AppendUvarint(b, uint64(c.Fn))
	b = tlv.AppendUvarint(b, uint64(len(c.Args)))
	for _, a := range c.Args {
		b = tlv.AppendUvarint(b, uint64(a.Index))
		if pd, _ := def.ParamByIndex(a.Index); pd.Type != ArgBools {
			b = wireDyn(b, a.Value)
			continue
		}
		b = tlv.AppendUvarint(b, uint64(len(a.List)))
		for _, d := range a.List {
			b = wireDyn(b, d)
		}
	}
	return b
}

// wireAction appends an action (ui.md §4.2): the event form is its name
// and its context; the functionCall form is a name of 0 bytes, which no
// event has (validID), then its call. inline is true in a key's record,
// which has a tail, so the userMessage follows the context there. In a
// component, the userMessage is a record of its own (UserMessageIndex).
func wireAction(b []byte, a Action, inline bool) []byte {
	if a.Call != nil {
		return wireCall(tlv.AppendStr(b, ""), a.Call)
	}
	b = tlv.AppendStr(b, a.Name)
	b = tlv.AppendUvarint(b, uint64(len(a.Context)))
	for _, e := range a.Context {
		b = tlv.AppendStr(b, e.Key)
		b = wireDyn(b, e.Value)
	}
	// The userMessage, only when the event has one: the byte 1, then a
	// string's dynamic value. An event without one ends after its
	// context, as one from before B36 did.
	if inline && a.UserMessage != nil {
		b = wireDyn(append(b, 1), *a.UserMessage)
	}
	return b
}

// --- Decoding ---

// record is one record of a UI diff, read and checked alone. Which fields
// are set follows kind. A record that this build cannot read in full
// (ErrUnknown) has unreadable set: for a create, surface holds what the
// client keeps of it (ui.md §4.2).
type record struct {
	kind byte
	seq  uint64
	// create
	surface *Surface
	// update; an unreadable update makes its surface unreadable.
	components []*Component
	unreadable bool
	// data
	path  Pointer
	value Value
	// writes
	writes Writes
}

// decoder reads one UI diff. lossy says that the diff held a part that
// this build skipped: a tail, an unknown optional prop, an unknown flag
// bit or enum value, a key it does not know, an ignorable record or an
// unreadable surface. Only a diff that is not lossy must re-encode to the
// same bytes (ui.md §4.2, "Canonical").
type decoder struct{ lossy bool }

// decodeDiff reads a whole UI diff and checks each record alone, against
// the bounds of ui.md §15 and the catalog (§7). It changes nothing: the
// checks against the state are Apply's. An error wraps tlv.ErrMalformed,
// which refuses the whole diff.
func (d *decoder) decodeDiff(b []byte) ([]record, error) {
	r := tlv.NewReader(b)
	n := r.Count(MaxUIRecords)
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("reading the record count: %w", err)
	}
	recs := make([]record, 0, min(n, 64))
	for i := range n {
		kind, body := r.KindRecord()
		if err := r.Err(); err != nil {
			return nil, fmt.Errorf("reading record %d: %w", i, err)
		}
		rec, err := d.readRecord(kind, body)
		if err != nil {
			return nil, fmt.Errorf("reading record %d (kind %#x): %w", i, kind, err)
		}
		if rec != nil {
			recs = append(recs, *rec)
		}
	}
	r.End()
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("reading the end of the diff: %w", err)
	}
	return recs, nil
}

// readRecord reads one record's body. It gives nil and no error for an
// ignorable record that this build does not know.
func (d *decoder) readRecord(kind byte, body *tlv.Reader) (*record, error) {
	rec := &record{kind: kind}
	switch kind {
	case recCreate:
		s, err := d.readCreate(body)
		if err != nil {
			return nil, err
		}
		rec.seq, rec.surface, rec.unreadable = s.Seq, s, s.Unreadable
		return rec, nil
	case recUpdate:
		rec.seq = body.Uvarint(math.MaxUint64)
		n := body.Count(MaxComponents)
		if err := body.Err(); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, malformed("an update with no components")
		}
		cs, unreadable, err := d.readComponents(body, n)
		if err != nil {
			return nil, err
		}
		rec.components, rec.unreadable = cs, unreadable
	case recData:
		rec.seq = body.Uvarint(math.MaxUint64)
		path := body.Str(MaxPath)
		rec.value = body.LongValue()
		if err := body.Err(); err != nil {
			return nil, err
		}
		p, err := ParsePointer(path)
		if err != nil || p.String() != path {
			// One path has one form: "/" for the whole data model, never
			// "" (ui.md §4.2, "Canonical").
			return nil, malformed("the path %.64q is not an RFC 6901 pointer in its one form", path)
		}
		if len(p) == 0 && rec.value.Kind != Object && rec.value.Kind != Null {
			return nil, malformed("a data model that is not an object")
		}
		rec.path = p
	case recDelete:
		rec.seq = body.Uvarint(math.MaxUint64)
	case recWrites:
		rec.seq = body.Uvarint(math.MaxUint64)
		w, err := d.readWrites(body)
		if err != nil {
			return nil, err
		}
		rec.writes = w
	default:
		if kind&tlv.Ignorable != 0 {
			d.lossy = true
			return nil, nil
		}
		return nil, malformed("the record kind %#x", kind)
	}
	if body.Skip() > 0 {
		d.lossy = true // a later release's fields (versioning.md §8.2 rule 4)
	}
	return rec, body.Err()
}

// readCreate reads a create record's body (ui.md §4.2). A part that this
// build does not know makes the surface unreadable: then it keeps the
// seq, the hops before the first one that it could not read, and the
// group, and reads the rest only to frame it.
func (d *decoder) readCreate(body *tlv.Reader) (*Surface, error) {
	s := &Surface{Seq: body.Uvarint(math.MaxUint64)}
	catalog := body.Uvarint(math.MaxUint64)
	if err := body.Err(); err != nil {
		return nil, err
	}
	var unreadable bool
	if catalog != CatalogV1 {
		// An open set in a critical field (versioning.md §8.2 rule 5).
		unreadable = true
	}
	before := body.Len()
	hops, err := hop.Read(body)
	switch {
	case errors.Is(err, tlv.ErrUnknown):
		unreadable, s.UnknownHop = true, true
	case err != nil:
		return nil, err
	case before-body.Len() != len(hop.Append(nil, hops)):
		// hop.Read is canonical but for what it skips: a signature,
		// which version 1 does not read, or a hop's tail.
		d.lossy = true
	}
	s.Hops = hops
	flags := body.Byte()
	if flags&^flagsKnown != 0 {
		d.lossy = true
	}
	s.SendDataModel, s.FrameOff = flags&flagSendDataModel != 0, flags&flagFrameOff != 0
	s.Group = body.Str(MaxGroup)
	s.Label = body.Text(tlv.MaxString)
	if err := body.Err(); err != nil {
		return nil, err
	}
	if s.Group != "" && !validGroup(s.Group) {
		return nil, malformed("the group %q is not a group", s.Group)
	}
	keys, err := d.readKeys(body)
	if err != nil {
		return nil, err
	}
	s.Keys = keys
	s.Data = body.LongValue()
	if err := body.Err(); err != nil {
		return nil, err
	}
	if s.Data.Kind != Object {
		return nil, malformed("a data model that is not an object")
	}
	n := body.Count(MaxComponents)
	if err := body.Err(); err != nil {
		return nil, err
	}
	if catalog != CatalogV1 {
		// A type code means something only inside its own catalog (ui.md
		// §4.2): frame the components and check their bounds, and refuse
		// no type, not even 6 or 7. An unreadable surface draws nothing,
		// so nothing in it can show the terminal.
		if err := frameComponents(body, n); err != nil {
			return nil, err
		}
		body.Skip()
		d.lossy = true
		return &Surface{Seq: s.Seq, Hops: s.Hops, UnknownHop: s.UnknownHop, Group: s.Group, Unreadable: true}, nil
	}
	cs, bad, err := d.readComponents(body, n)
	if err != nil {
		return nil, err
	}
	if s.Writes, err = d.readWrites(body); err != nil {
		return nil, err
	}
	if body.Skip() > 0 {
		d.lossy = true
	}
	if unreadable || bad {
		d.lossy = true
		return &Surface{Seq: s.Seq, Hops: s.Hops, UnknownHop: s.UnknownHop, Group: s.Group, Unreadable: true}, nil
	}
	s.Components = make(map[string]*Component, len(cs))
	for _, c := range cs {
		s.Components[c.ID] = c
	}
	if err := s.checkTree(); err != nil {
		return nil, fmt.Errorf("%w: %w", tlv.ErrMalformed, err)
	}
	return s, nil
}

// readWrites reads the write counts (ui.md §4.2): at most MaxWrites, each
// path an absolute pointer in its one form, within MaxPath, the paths
// strictly increasing, and each number at least 1. A record has a tail.
func (d *decoder) readWrites(body *tlv.Reader) (Writes, error) {
	n := body.Count(MaxWrites)
	if err := body.Err(); err != nil {
		return nil, err
	}
	var w Writes
	prev := ""
	for i := range n {
		wr := body.Record()
		if err := body.Err(); err != nil {
			return nil, err
		}
		path := wr.Str(MaxPath)
		c := wr.Uvarint(math.MaxUint64)
		if err := wr.Err(); err != nil {
			return nil, err
		}
		p, err := ParsePointer(path)
		if err != nil || p.String() != path {
			return nil, malformed("the write path %.64q is not an RFC 6901 pointer in its one form", path)
		}
		if i > 0 && path <= prev {
			return nil, malformed("the write path %.64q is not after %.64q", path, prev)
		}
		if c == 0 {
			return nil, malformed("the write count of %.64q is 0", path)
		}
		prev = path
		if wr.Skip() > 0 {
			d.lossy = true
		}
		w = append(w, Write{Path: p, N: c})
	}
	return w, nil
}

// readKeys reads mosey_keys (ui.md §4.2, §12): the field is optional, so
// a key that this build does not name, or whose action calls a function
// that it does not know, drops its binding alone (versioning.md §8.2
// rule 5): a later release may add key names and functions. The
// keys are strictly increasing, so one set has one encoding.
func (d *decoder) readKeys(body *tlv.Reader) ([]KeyBinding, error) {
	n := body.Count(MaxKeys)
	if err := body.Err(); err != nil {
		return nil, err
	}
	var ks []KeyBinding
	prev := ""
	for i := range n {
		kr := body.Record()
		if err := body.Err(); err != nil {
			return nil, err
		}
		key := kr.Text(tlv.MaxString)
		if err := kr.Err(); err != nil {
			return nil, err
		}
		if i > 0 && key <= prev {
			return nil, malformed("the key %.64q is not after %.64q", key, prev)
		}
		prev = key
		if !ValidKey(key) {
			d.lossy = true
			continue
		}
		a, err := readAction(kr, true)
		if errors.Is(err, tlv.ErrUnknown) {
			// A call to a function, or a parameter, of a later release,
			// in the key's action or its context: the binding drops
			// alone, as a key name of a later release does. The record
			// is framed, so the next key reads as before.
			d.lossy = true
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("the action of %q: %w", key, err)
		}
		if kr.Skip() > 0 {
			d.lossy = true
		}
		ks = append(ks, KeyBinding{Key: key, Action: a})
	}
	return ks, nil
}

// readComponents reads n component records, in strictly increasing id
// order. unreadable says that one of
// them is of a type, or has a critical prop, that this build does not
// know (ErrUnknown): that refuses the surface's record, and the rest are
// still framed and read, so that a malformed one or a Terminal refuses
// the diff (versioning.md §8.2 rule 6).
func (d *decoder) readComponents(body *tlv.Reader, n int) (cs []*Component, unreadable bool, err error) {
	cs = make([]*Component, 0, min(n, 64))
	for i := range n {
		cr := body.Record()
		if err := body.Err(); err != nil {
			return nil, false, err
		}
		c, err := d.readComponent(cr)
		switch {
		case errors.Is(err, tlv.ErrUnknown):
			unreadable, d.lossy = true, true
			continue
		case err != nil:
			return nil, false, fmt.Errorf("component %d: %w", i, err)
		}
		// The ids are strictly increasing, as the encoder writes them, so
		// one record has one encoding and no id comes twice.
		if len(cs) > 0 && c.ID <= cs[len(cs)-1].ID {
			return nil, false, malformed("the component %q is not after %q", c.ID, cs[len(cs)-1].ID)
		}
		cs = append(cs, c)
	}
	return cs, unreadable, nil
}

// frameComponents frames n component records of a catalog other than 1
// and reads each one's id and type only within their bounds (ui.md
// §4.2). It refuses no type code: a code means something only inside its
// own catalog, so 6 and 7 are Terminal and Surfaces only in catalog 1
// (Dan, 2026-12-12).
func frameComponents(body *tlv.Reader, n int) error {
	for i := range n {
		cr := body.Record()
		if err := body.Err(); err != nil {
			return err
		}
		crit := cr.Critical()
		crit.Str(MaxID)
		crit.Uvarint(math.MaxUint64)
		if err := crit.Err(); err != nil {
			return fmt.Errorf("component %d: %w", i, err)
		}
	}
	return nil
}

// readComponent reads one component record (ui.md §4.2): the critical
// length, the id, the type and the critical props, then the optional
// props to the end. A component has no tail.
func (d *decoder) readComponent(cr *tlv.Reader) (*Component, error) {
	crit := cr.Critical()
	c := &Component{ID: crit.Str(MaxID)}
	code := crit.Uvarint(math.MaxUint64)
	if err := crit.Err(); err != nil {
		return nil, err
	}
	if !validID(c.ID) {
		return nil, malformed("the component id %.64q is outside the grammar", c.ID)
	}
	// lid is the id as errors show it (LogID, B36).
	lid := LogID(c.ID)
	def, ok := LookupCode(uint8(code))
	if code > math.MaxUint8 || !ok {
		return nil, unknown("%s: the component type %d", lid, code)
	}
	if def.LocalOnly {
		return nil, fmt.Errorf("%s: %s: %w", lid, def.Name, errLocalOnly)
	}
	c.Type = def.Code
	var last uint64
	for crit.Len() > 0 {
		idx := crit.Uvarint(math.MaxUint64)
		if err := crit.Err(); err != nil {
			return nil, err
		}
		if idx <= last {
			return nil, malformed("%s: the prop index %d is not after %d", lid, idx, last)
		}
		last = idx
		pd, ok := def.PropByIndex(uint8(idx))
		if idx > math.MaxUint8 || !ok {
			// A critical prop of a later release (ui.md §4.2): refuse the
			// component, and read no more of it.
			return nil, unknown("%s: the critical prop index %d", lid, idx)
		}
		if !pd.Critical {
			return nil, malformed("%s: the optional prop %s in the critical section", lid, pd.Name)
		}
		p, keep, err := d.readProp(crit.Record(), pd, crit)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", lid, pd.Name, err)
		}
		if keep {
			c.Props = append(c.Props, p)
		}
	}
	// Every critical prop of version 1 is required, so a critical
	// section that ends before one is malformed (versioning.md §8.2 rule
	// 3).
	for _, pd := range def.Props {
		if _, ok := c.Prop(pd.Index); pd.Critical && !ok {
			return nil, malformed("%s: %s needs %s", lid, def.Name, pd.Name)
		}
	}
	last = 0
	for cr.Len() > 0 {
		idx := cr.Uvarint(math.MaxUint64)
		if err := cr.Err(); err != nil {
			return nil, err
		}
		if idx <= last {
			return nil, malformed("%s: the prop index %d is not after %d", lid, idx, last)
		}
		last = idx
		if idx == UserMessageIndex {
			if err := c.readUserMessage(cr.Record(), cr); err != nil {
				return nil, fmt.Errorf("%s: the userMessage: %w", lid, err)
			}
			continue
		}
		pd, ok := def.PropByIndex(uint8(idx))
		if idx > math.MaxUint8 || !ok {
			// An optional prop of a later release: skip it (ui.md §4.2).
			cr.Record()
			if err := cr.Err(); err != nil {
				return nil, err
			}
			d.lossy = true
			continue
		}
		if pd.Critical {
			return nil, malformed("%s: the critical prop %s in the optional section", lid, pd.Name)
		}
		p, keep, err := d.readProp(cr.Record(), pd, cr)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", lid, pd.Name, err)
		}
		if keep {
			c.Props = append(c.Props, p)
		}
	}
	return c, nil
}

// readUserMessage reads the record of the userMessage of c's action
// (UserMessageIndex), a string's dynamic value that fills the record. c
// must have an action in its event form. The props are read already:
// the index is past each of them.
func (c *Component) readUserMessage(r, parent *tlv.Reader) error {
	if err := parent.Err(); err != nil {
		return err
	}
	d, err := readTypedDyn(r, KString)
	if err != nil {
		return err
	}
	if err := r.Err(); err != nil {
		return err
	}
	if r.Len() > 0 {
		return malformed("%d bytes after the userMessage", r.Len())
	}
	def := c.Def()
	for i, p := range c.Props {
		if pd, _ := def.PropByIndex(p.Index); pd.Kind == KAction && p.Action.Call == nil {
			c.Props[i].Action.UserMessage = &d
			return nil
		}
	}
	return malformed("a userMessage with no event")
}

// readProp reads one prop's value, which fills its record exactly. parent
// holds the error of the record's framing. keep is false for an optional
// enum value that this build does not know: it reads as the default, so
// the prop is dropped (versioning.md §8.2 rule 5, ui.md §7).
func (d *decoder) readProp(vr *tlv.Reader, pd *PropDef, parent *tlv.Reader) (p Prop, keep bool, err error) {
	if err := parent.Err(); err != nil {
		return Prop{}, false, err
	}
	p = Prop{Index: pd.Index}
	switch pd.Kind {
	case KString, KNumber, KBool, KStringList:
		p.Dyn, err = readTypedDyn(vr, pd.Kind)
		if err == nil && pd.DateTime && !p.Dyn.Bound && p.Dyn.Call == nil && !datetime.Valid(p.Dyn.Lit.S) {
			err = malformed("not an ISO 8601 date, time or date-time")
		}
		if err == nil && pd.Colour && !p.Dyn.Bound && p.Dyn.Call == nil && !IsColour(p.Dyn.Lit.S) {
			err = malformed("not a colour #rrggbb")
		}
	case KLitNumber, KLitBool:
		v := vr.Value()
		switch {
		case vr.Err() != nil:
		case v.Kind != literalKind[pd.Kind]:
			err = malformed("not a literal of its type")
		case pd.Whole && !wholeCount(v.N):
			err = malformed("not a whole number of at least 1")
		}
		p.Dyn = Dyn{Lit: v}
	case KOptions:
		p.Pairs, err = d.readPairs(vr, 0, MaxOptions, func(r *tlv.Reader) (string, error) {
			return r.Text(tlv.MaxString), r.Err()
		})
	case KChecks:
		p.Pairs, err = d.readChecks(vr)
	case KIcon:
		p.Dyn, p.Text, err = readIcon(vr, pd)
	case KImage:
		p.Image, err = readImage(vr)
	case KTabs:
		p.Pairs, err = d.readPairs(vr, 1, MaxTabs, func(r *tlv.Reader) (string, error) {
			id := r.Str(MaxID)
			if r.Err() == nil && !validID(id) {
				return "", malformed("a tab's child id outside the grammar")
			}
			return id, r.Err()
		})
	case KEnum:
		i := vr.Uvarint(math.MaxUint64)
		if vr.Err() == nil && i >= uint64(len(pd.Enum)) {
			vr.End()
			d.lossy = true
			return Prop{}, false, vr.Err()
		}
		p.Text = pd.Enum[i]
	case KChild:
		p.Text = vr.Str(MaxID)
		if vr.Err() == nil && !validID(p.Text) {
			err = malformed("a child id outside the grammar")
		}
	case KGroup:
		p.Text = vr.Str(MaxGroup)
		if vr.Err() == nil && p.Text != "" && !validGroup(p.Text) {
			err = malformed("not a group")
		}
	case KChildren:
		p.Children, err = readChildren(vr)
	case KAction:
		p.Action, err = readAction(vr, false)
	case KAccess:
		p.Access, err = d.readAccess(vr)
	}
	if err == nil && vr.Err() == nil {
		if why := pathRule(pd, &p); why != "" {
			err = malformed("%s", why)
		}
	}
	if err != nil {
		return Prop{}, false, err
	}
	vr.End()
	if err := vr.Err(); err != nil {
		return Prop{}, false, err
	}
	return p, true, nil
}

// readAccess reads @accessibility (wireAccess), with the rules that the
// JSON checks hold it to (reader.access). A member of a later release, or
// a live that this build does not know, is skipped (versioning.md §8.2
// rule 5): each only describes the component to a screen reader.
func (d *decoder) readAccess(vr *tlv.Reader) (*Access, error) {
	a := &Access{}
	var last uint64
	for vr.Len() > 0 {
		idx := vr.Uvarint(math.MaxUint64)
		mr := vr.Record()
		if err := vr.Err(); err != nil {
			return nil, err
		}
		if idx <= last {
			return nil, malformed("the accessibility member %d is not after %d", idx, last)
		}
		last = idx
		var err error
		switch idx {
		case accessLabel, accessDescription:
			var x Dyn
			if x, err = readTypedDyn(mr, KString); err == nil {
				if idx == accessLabel {
					a.Label = &x
				} else {
					a.Description = &x
				}
			}
		case accessHidden:
			var x Dyn
			if x, err = readTypedDyn(mr, KBool); err == nil {
				a.Hidden = &x
			}
		case accessLive:
			i := mr.Uvarint(math.MaxUint64)
			if mr.Err() == nil && i < uint64(len(AccessLive)) {
				a.Live = AccessLive[i]
			} else if mr.Err() == nil {
				d.lossy = true
				mr.Skip()
			}
		default:
			d.lossy = true
			mr.Skip()
		}
		if err != nil {
			return nil, err
		}
		mr.End()
		if err := mr.Err(); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// readIcon reads an Icon's name in one of its forms, with the rules that
// the JSON checks hold it to (reader.icon). A name's place past the
// catalog's list, or a form that this build does not know, is a later
// release's (ErrUnknown): the name is critical, so the component is
// refused.
func readIcon(vr *tlv.Reader, pd *PropDef) (Dyn, string, error) {
	switch form := vr.Byte(); form {
	case iconName:
		i := vr.Uvarint(math.MaxUint64)
		if err := vr.Err(); err != nil {
			return Dyn{}, "", err
		}
		if i >= uint64(len(pd.Enum)) {
			return Dyn{}, "", unknown("the icon %d", i)
		}
		return Dyn{Lit: StringValue(pd.Enum[i])}, "", nil
	case iconBinding:
		d, err := readDynForm(vr, dynBinding)
		return d, "", err
	case iconPath:
		d, err := readTypedDyn(vr, KString)
		if err == nil && !d.Bound && d.Call == nil {
			if perr := checkSVGPath(d.Lit.S); perr != nil {
				err = malformed("an svgPath: %v", perr)
			}
		}
		return d, IconSVGPath, err
	default:
		if err := vr.Err(); err != nil {
			return Dyn{}, "", err
		}
		return Dyn{}, "", unknown("the icon form %d", form)
	}
}

// readImage reads an Image's picture: its type's place in imageTypes, a
// u8, then its bytes, at most MaxImageBytes, held to their type's header
// (checkImage), as the JSON checks hold them. A type that this build does
// not know is a later release's (ErrUnknown): url is critical, so the
// component is refused.
func readImage(vr *tlv.Reader) (*Image, error) {
	t := vr.Byte()
	b := vr.Bytes(MaxImageBytes)
	if err := vr.Err(); err != nil {
		return nil, err
	}
	if int(t) >= len(imageTypes) {
		return nil, unknown("the picture type %d", t)
	}
	img, err := checkImage(imageTypes[t], bytes.Clone(b))
	if err != nil {
		return nil, malformed("%v", err)
	}
	return img, nil
}

// readTypedDyn reads a dynamic value of the kind k, whose literal must
// be of its type, as the JSON checks hold it (typedDyn). A call is held
// to checkCall.
func readTypedDyn(vr *tlv.Reader, k PropKind) (Dyn, error) {
	d, err := readPropDyn(vr, 0)
	switch {
	case err != nil:
	case d.Call != nil:
		if cerr := checkCall(d.Call, literalKind[k], 1); cerr != nil {
			err = malformed("a call: %v", cerr)
		}
	case !d.Bound && (d.Lit.Kind != literalKind[k] || k == KStringList && !stringList(d.Lit)):
		err = malformed("a literal of the wrong type")
	}
	return d, err
}

// readPropDyn reads a property's dynamic value, inside calls depth deep:
// a literal, a binding or a call. A form that this build does not know
// is a later release's: ErrUnknown, not malformed, so a later build
// fails soft (§3.4 of docs/plans/base-catalog-and-themes.md). A call
// deeper than MaxCallDepth is refused before it is read, which bounds
// the reader's recursion.
func readPropDyn(vr *tlv.Reader, depth int) (Dyn, error) {
	switch form := vr.Byte(); form {
	case dynLiteral, dynBinding:
		return readDynForm(vr, form)
	case dynCall:
		if depth >= MaxCallDepth {
			return Dyn{}, malformed("calls nested more than %d deep", MaxCallDepth)
		}
		c, err := readCall(vr, depth+1)
		return Dyn{Call: c}, err
	default:
		if err := vr.Err(); err != nil {
			return Dyn{}, err
		}
		return Dyn{}, unknown("the dynamic form %d", form)
	}
}

// readCall reads a call at the level depth (wireCall) into the model.
// A function or a parameter that this build does not know is a later
// release's (ErrUnknown). The caller holds the call to checkCall, as the
// JSON checks do.
func readCall(vr *tlv.Reader, depth int) (*Call, error) {
	code := vr.Uvarint(math.MaxUint64)
	n := vr.Count(MaxCallArgs)
	if err := vr.Err(); err != nil {
		return nil, err
	}
	def, ok := LookupFunctionCode(uint8(code))
	if code > math.MaxUint8 || !ok {
		return nil, unknown("the function %d", code)
	}
	c := &Call{Fn: def.Code, Args: make([]Arg, 0, n)}
	for range n {
		idx := vr.Uvarint(math.MaxUint64)
		if err := vr.Err(); err != nil {
			return nil, err
		}
		pd, ok := def.ParamByIndex(uint8(idx))
		if idx > math.MaxUint8 || !ok {
			return nil, unknown("%s: the parameter %d", def.Name, idx)
		}
		a := Arg{Index: pd.Index}
		if pd.Type == ArgBools {
			m := vr.Count(MaxCallArgs)
			if err := vr.Err(); err != nil {
				return nil, err
			}
			a.List = make([]Dyn, 0, m)
			for range m {
				x, err := readPropDyn(vr, depth)
				if err != nil {
					return nil, err
				}
				a.List = append(a.List, x)
			}
		} else {
			x, err := readPropDyn(vr, depth)
			if err != nil {
				return nil, err
			}
			a.Value = x
		}
		c.Args = append(c.Args, a)
	}
	return c, nil
}

// readChecks reads a KChecks (wirePairs): at most MaxChecks records,
// each a condition, a binding or a call that gives a boolean, then a
// message str, then a tail.
func (d *decoder) readChecks(vr *tlv.Reader) ([]Pair, error) {
	n := vr.Count(MaxChecks)
	if err := vr.Err(); err != nil {
		return nil, err
	}
	ps := make([]Pair, 0, n)
	for range n {
		pr := vr.Record()
		if err := vr.Err(); err != nil {
			return nil, err
		}
		cond, err := readPropDyn(pr, 0)
		if err != nil {
			return nil, err
		}
		switch {
		case cond.Call != nil:
			if err := checkCall(cond.Call, Bool, 1); err != nil {
				return nil, malformed("a check's call: %v", err)
			}
		case !cond.Bound:
			return nil, malformed("a check's condition is not a binding or a call")
		}
		msg := pr.Text(tlv.MaxString)
		if pr.Skip() > 0 {
			d.lossy = true
		}
		if err := pr.Err(); err != nil {
			return nil, err
		}
		ps = append(ps, Pair{Label: cond, Text: msg})
	}
	return ps, nil
}

// readPairs reads a list of lo to hi pairs (wirePairs): each record a
// label, a string or a binding, then the text that text reads, then a
// tail.
func (d *decoder) readPairs(vr *tlv.Reader, lo, hi int, text func(*tlv.Reader) (string, error)) ([]Pair, error) {
	n := vr.Count(hi)
	if err := vr.Err(); err != nil {
		return nil, err
	}
	if n < lo {
		return nil, malformed("a list of %d, under %d", n, lo)
	}
	ps := make([]Pair, 0, n)
	for range n {
		pr := vr.Record()
		if err := vr.Err(); err != nil {
			return nil, err
		}
		label, err := readTypedDyn(pr, KString)
		if err != nil {
			return nil, err
		}
		t, err := text(pr)
		if err != nil {
			return nil, err
		}
		if pr.Skip() > 0 {
			d.lossy = true // a later release's members (versioning.md §8.2 rule 4)
		}
		if err := pr.Err(); err != nil {
			return nil, err
		}
		ps = append(ps, Pair{Label: label, Text: t})
	}
	return ps, nil
}

func readChildren(vr *tlv.Reader) (Children, error) {
	switch form := vr.Byte(); form {
	case childrenIDs:
		n := vr.Count(MaxComponents)
		var ids []string
		for range n {
			id := vr.Str(MaxID)
			if vr.Err() != nil {
				break
			}
			if !validID(id) {
				return Children{}, malformed("a child id outside the grammar")
			}
			ids = append(ids, id)
		}
		return Children{IDs: ids}, vr.Err()
	case childrenTemplate:
		t := &Template{Component: vr.Str(MaxID), Path: vr.Str(MaxPath)}
		if err := vr.Err(); err != nil {
			return Children{}, err
		}
		if !validID(t.Component) {
			return Children{}, malformed("a template's component id outside the grammar")
		}
		if err := checkBindingPath(t.Path); err != nil {
			return Children{}, malformed("a template's path: %v", err)
		}
		return Children{Template: t}, nil
	default:
		if err := vr.Err(); err != nil {
			return Children{}, err
		}
		return Children{}, malformed("the children form %d", form)
	}
}

// readDyn reads a dynamic value of an action's context: a literal, or a
// binding to a path that is an RFC 6901 pointer (ui.md §7). Its forms
// are closed: a call there is malformed.
func readDyn(vr *tlv.Reader) (Dyn, error) {
	return readDynForm(vr, vr.Byte())
}

// readDynForm reads the rest of a dynamic value of the form form, a
// literal or a binding.
func readDynForm(vr *tlv.Reader, form byte) (Dyn, error) {
	switch form {
	case dynLiteral:
		v := vr.Value()
		return Dyn{Lit: v}, vr.Err()
	case dynBinding:
		p := vr.Str(MaxPath)
		if err := vr.Err(); err != nil {
			return Dyn{}, err
		}
		if err := checkBindingPath(p); err != nil {
			return Dyn{}, malformed("a binding: %v", err)
		}
		return Dyn{Bound: true, Path: p}, nil
	default:
		if err := vr.Err(); err != nil {
			return Dyn{}, err
		}
		return Dyn{}, malformed("the dynamic form %d", form)
	}
}

// readContextDyn reads a context entry's value: a literal, a binding or
// a call (B24), which is held to checkCall as any value. The form is
// closed: another is malformed, as for children (ui.md §4.2).
func readContextDyn(vr *tlv.Reader) (Dyn, error) {
	form := vr.Byte()
	if form != dynCall {
		return readDynForm(vr, form)
	}
	c, err := readCall(vr, 1)
	if err != nil {
		return Dyn{}, err
	}
	if err := checkCall(c, Null, 1); err != nil {
		return Dyn{}, malformed("a context call: %v", err)
	}
	return Dyn{Call: c}, nil
}

// readAction reads an action (wireAction): in its event form a name in
// the id grammar and a context sorted by key, and in its functionCall
// form a call, with the rules that the JSON checks hold each to, so that
// the wire takes no action that a socket line could not give.
func readAction(r *tlv.Reader, inline bool) (Action, error) {
	a := Action{Name: r.Str(MaxID)}
	if err := r.Err(); err != nil {
		return Action{}, err
	}
	if a.Name == "" {
		c, err := readCall(r, 1)
		if err != nil {
			return Action{}, err
		}
		if err := checkCall(c, inAction, 1); err != nil {
			return Action{}, malformed("an action's call: %v", err)
		}
		return Action{Call: c}, nil
	}
	n := r.Count(tlv.MaxItems)
	if err := r.Err(); err != nil {
		return Action{}, err
	}
	if !validID(a.Name) {
		return Action{}, malformed("an action's name outside the grammar")
	}
	for i := range n {
		e := ContextEntry{Key: r.Text(tlv.MaxString)}
		if err := r.Err(); err != nil {
			return Action{}, err
		}
		if i > 0 && e.Key <= a.Context[i-1].Key {
			return Action{}, malformed("the context key %.64q is not after the one before it", e.Key)
		}
		v, err := readContextDyn(r)
		if err != nil {
			return Action{}, err
		}
		if v.Call == nil && !v.Bound {
			switch {
			case v.Lit.Kind == Null:
				return Action{}, malformed("a context value is null")
			case v.Lit.Kind == Object && hasBindingKey(v.Lit):
				return Action{}, malformed("a context literal with a binding's member")
			}
			// As the JSON checks: the literal is a member of the context
			// object that an event carries (ui.md §6).
			if err := ObjectOf(M(e.Key, v.Lit)).Check(); err != nil {
				return Action{}, malformed("a context value: %v", err)
			}
		}
		e.Value = v
		a.Context = append(a.Context, e)
	}
	// The userMessage (wireAction): none at the end of the action, or
	// the byte 1 and a string's dynamic value, held to the rules of a
	// typed value as the JSON checks hold it (B36). In a key's record
	// the action ends where its record does. In a prop it is not here
	// (UserMessageIndex), so bytes after the context are malformed.
	if inline && r.Len() > 0 {
		if m := r.Byte(); r.Err() == nil && m != 1 {
			return Action{}, malformed("the userMessage mark %d", m)
		}
		if err := r.Err(); err != nil {
			return Action{}, err
		}
		d, err := readTypedDyn(r, KString)
		if err != nil {
			return Action{}, err
		}
		a.UserMessage = &d
	}
	return a, nil
}
