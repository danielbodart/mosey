package a2ui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"unsafe"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The UI event stream's bounds. They are the bounds of the terminal's
// input stream (ui.md §6, ssp.md §10.1), restated here because this
// package imports nothing from the terminal side (G20 (2)); a test holds
// the two sets equal.
const (
	// MaxKeyEvent is the most bytes in one event's body (ssp.md §10.1,
	// ui.md §6). Act refuses an action whose body would be longer. It is
	// 16 KiB so that an editable text-info and a multi-line form field
	// fit in one action [D: Dan, 2026-12-26, B13 of
	// docs/plans/base-catalog-and-themes.md].
	MaxKeyEvent = 16 << 10
	// MaxPendingInput is how many encoded bytes of events not yet
	// consumed by the server the client lets wait before it adds no more
	// (ssp.md §10.1, ui.md §6). proto consumes an action as soon as it
	// reads it, so for this stream what is acked is what is consumed.
	// It is 4 × MaxKeyEvent [derived, ssp.md §10.1].
	MaxPendingInput = 4 * MaxKeyEvent
	// MaxDiffBytes is the most one diff may be, the server's
	// ssp.Config.MaxRemoteBytes for the UI channel (ui.md §3.6). A client
	// adds an event only while less than MaxPendingInput waits, and one
	// event is at most 1 + 3 + MaxKeyEvent bytes, so with the header (two
	// uvarints, at most 20 bytes) a diff is under 81 KiB [derived]. The
	// bound is the input stream's (ssp.md §10.1), which leaves room.
	MaxDiffBytes = 128 << 10
	// MaxDiffEvents caps the events in one diff, as for the input stream
	// (ssp.md §10.1), so a diff of small events is not costly to check.
	MaxDiffEvents = 65536
	// RetainBytes is how much of its newest events a stream keeps; older
	// ones are counted, not kept. Twice MaxDiffBytes, so a diff from the
	// acknowledged version never needs a forgotten event (ssp.md §10.1).
	RetainBytes = 256 << 10
)

// The event kinds of the UI event stream: a registry of its own (ui.md
// §6). Every event is a kind, a length and a body, as on the input
// stream, and bit 7 of the kind (tlv.Ignorable) marks an event that a
// receiver that does not know it may ignore.
const kindAction = 0x01

// ActionEvent is one press of a component's action, as the client
// resolved it (ui.md §6).
type ActionEvent struct {
	// Seq is the surface's key in the UI state (ui.md §4.1). proto finds
	// the owner and its surfaceId by it (ui.md §5.4).
	Seq uint64
	// Name is the action's name, of the grammar of an id (ui.md §4.1).
	Name string
	// Source is the id of the component that was pressed.
	Source string
	// Context is the action's context, resolved at the press from the
	// renderer's copy of the data model [A2UI]: always an object.
	Context Value
	// UserMessage is the event's userMessage, resolved at the press as a
	// context value is, when HasUserMessage says that the event has one
	// [A2UI Action.event.userMessage; renderer_to_agent.json,
	// action.userMessage] [D: Dan, 2026-12-30, B36 of
	// docs/plans/base-catalog-and-themes.md]. It is at most
	// tlv.MaxString bytes of text.
	UserMessage    string
	HasUserMessage bool
	// Edits are what the user wrote to the renderer's copy of the data
	// model, in order: A2UI's two-way binding of a TextField. The
	// renderer sends them only for a surface with sendDataModel, so that
	// proto can write the data model as the renderer holds it (ui.md
	// §5.4, §6).
	Edits []Edit
	// Bindings name the members of Context that a binding gave, and the
	// path that each binding resolved to (ui.md §6). The renderer sets
	// them at the press. The encoder sends a member as a reference to
	// the edit at its path, not as a value, when the member is a string
	// equal to that edit's value, the path is that of one edit only, and
	// no other member references that edit [D: Dan, 2026-12-27, B28 in
	// docs/plans/base-catalog-and-themes.md: one press carries a value
	// once]. An event read from the wire names in them the members that
	// came as references, so it encodes again to the bytes it took.
	Bindings []Binding
	// Secret marks an event of a surface with an obscured TextField: its
	// context or its edits may hold that field's value. Each holder
	// zeroes such an event once it is done with it, and no log shows its
	// context or its edits (ui.md §5.6) [D: Claude, 2026-12-20: one mark
	// for the event, not one for each value: a body is zeroed whole].
	Secret bool
	// held is the array that the strings of Context and Edits share,
	// when Detach made them: Wipe zeroes it.
	held []byte
}

// Edit is one write of the user to the renderer's copy of a surface's
// data model (ui.md §6): the value at Path, an absolute RFC 6901 pointer
// that names a member, not the whole data model.
type Edit struct {
	Path  string
	Value Value
}

// Binding is a member of an action's context that a binding gave: its
// key, and the path that the binding resolved to, in the form of an
// edit's path (Pointer.String).
type Binding struct {
	Key  string
	Path string
}

// SharedString is a string value whose bytes are b, not a copy of them:
// whoever zeroes b zeroes the value. The renderer writes the text of an
// obscured TextField to its copy of the data model so, and zeroes the
// text when the surface goes (ui.md §5.6). The caller does not change b
// while the value is in use, except to zero it.
func SharedString(b []byte) Value {
	if len(b) == 0 {
		return StringValue("")
	}
	return StringValue(unsafe.String(&b[0], len(b)))
}

// Detach is a copy of a whose strings, in its context and its edits, are
// in one new array of its own, which Wipe zeroes. The renderer detaches
// a press of a surface with an obscured TextField from the field's own
// bytes, which the user goes on editing, before the press leaves the
// window's event loop (ui.md §5.6). The array is made at its full size
// first, so no growth leaves a copy behind.
func (a ActionEvent) Detach() ActionEvent {
	n := stringBytes(a.Context) + len(a.UserMessage)
	for _, e := range a.Edits {
		n += len(e.Path) + stringBytes(e.Value)
	}
	held := make([]byte, 0, n)
	a.Context = detachValue(a.Context, &held)
	a.UserMessage = detachString(a.UserMessage, &held)
	if a.Edits != nil {
		edits := make([]Edit, len(a.Edits))
		for i, e := range a.Edits {
			edits[i] = Edit{Path: detachString(e.Path, &held), Value: detachValue(e.Value, &held)}
		}
		a.Edits = edits
	}
	a.held = held
	return a
}

// Wipe zeroes the array that Detach made, and so the strings of a's
// context, userMessage and edits. It does nothing to an event that Detach did not
// make.
func (a ActionEvent) Wipe() { clear(a.held) }

// stringBytes is the bytes of every string and key in v.
func stringBytes(v Value) int {
	switch v.Kind {
	case String:
		return len(v.S)
	case Array:
		n := 0
		for _, e := range v.A {
			n += stringBytes(e)
		}
		return n
	case Object:
		n := 0
		for _, m := range v.O {
			n += len(m.K) + stringBytes(m.V)
		}
		return n
	}
	return 0
}

// detachString copies s to the end of held, whose room was made first,
// and gives the copy.
func detachString(s string, held *[]byte) string {
	if s == "" {
		return ""
	}
	start := len(*held)
	*held = append(*held, s...)
	return unsafe.String(&(*held)[start], len(s))
}

func detachValue(v Value, held *[]byte) Value {
	switch v.Kind {
	case String:
		v.S = detachString(v.S, held)
	case Array:
		a := make([]Value, len(v.A))
		for i, e := range v.A {
			a[i] = detachValue(e, held)
		}
		v.A = a
	case Object:
		o := make([]Member, len(v.O))
		for i, m := range v.O {
			o[i] = Member{K: detachString(m.K, held), V: detachValue(m.V, held)}
		}
		v.O = o
	}
	return v
}

// Format prints a as a struct, with its context, its userMessage and
// its edits as [secret] when it is marked: no form of fmt shows an
// obscured TextField's value (ui.md §5.6). The userMessage, which a
// binding may fill, is quoted, so that it cannot add a line to a log.
func (a ActionEvent) Format(f fmt.State, _ rune) {
	ctx, edits, msg := "[secret]", "[secret]", "[secret]"
	if !a.HasUserMessage {
		msg = "none"
	}
	if !a.Secret {
		ctx = string(AppendValueJSON(nil, a.Context))
		if a.HasUserMessage {
			msg = strconv.Quote(a.UserMessage)
		}
		var b []byte
		for i, e := range a.Edits {
			if i > 0 {
				b = append(b, ' ')
			}
			b = append(b, e.Path...)
			b = append(b, '=')
			b = AppendValueJSON(b, e.Value)
		}
		edits = "[" + string(b) + "]"
	}
	// The name and the source are ids, which LogID escapes (B36).
	fmt.Fprintf(f, "{Seq:%d Name:%s Source:%s Context:%s UserMessage:%s Edits:%s Secret:%t}", a.Seq, LogID(a.Name), LogID(a.Source), ctx, msg, edits, a.Secret)
}

// LogValue is a for slog: its context and its edits are [secret] when it
// is marked (ui.md §5.6).
func (a ActionEvent) LogValue() slog.Value { return slog.StringValue(fmt.Sprint(a)) }

// Event is one entry of the UI event stream.
type Event struct {
	// Action is the event when Other is 0.
	Action ActionEvent
	// Other is the kind of an event of a later release that this build
	// does not know and that its sender marked as one to ignore, and
	// OtherLen is its body's length. It takes its index in the stream, so
	// both ends number events alike, and does nothing (ui.md §6, ssp.md
	// §10.1).
	Other    byte
	OtherLen int
}

// Events is the UI event stream, the UI channel's object from the client
// to the server (ui.md §3.1, §6). It has the shape of the terminal's
// input stream (ssp.md §10.1): events are only ever appended, so two
// streams of one session with the same length hold the same events, and
// old ones are forgotten once RetainBytes of newer ones are kept.
//
// A stream is cloned for every version SSP numbers, so clones share the
// events they have in common, which no one changes once appended. The
// first of them to append claims the shared array's spare room and
// appends in place; any other copies first. So a Clone costs a struct
// copy, and an append is amortised constant time.
type Events struct {
	// entries are the kept events; the first is number first.
	entries []eventEntry
	first   uint64
	// total is the encoded size of every event ever appended, and kept
	// that of the kept ones.
	total uint64
	kept  int
	// room is shared with every stream whose entries share the array.
	room *eventRoom
}

// eventEntry is an event, its kind and body as they go on the wire, and
// the encoded size of every event ever appended up to and including it,
// so the encoded size of any kept run is a subtraction. The body is kept
// as received, so a received stream re-encodes to the bytes it took.
type eventEntry struct {
	Event
	kind byte
	body []byte
	end  uint64
}

func (e *eventEntry) encodedLen() int { return encodedLen(len(e.body)) }

// encodedLen is an event's size in a diff: its kind, its body's length
// and its body.
func encodedLen(body int) int {
	var buf [binary.MaxVarintLen64]byte
	return 1 + binary.PutUvarint(buf[:], uint64(body)) + body
}

// eventRoom is how much of an array's capacity past the end of the
// streams that share it no stream has yet claimed. A stream whose spare
// capacity is exactly that ends where the claimed part does, so it may
// append in place.
type eventRoom struct{ free int }

// NewEvents is the empty UI event stream, version 0 of both ends (ssp.md
// §1.3).
func NewEvents() *Events { return &Events{} }

// Act appends one action event. The renderer does not send an action
// whose event would break a bound of ui.md §6: a body over MaxKeyEvent,
// or a context deeper than MaxDepth once the context object adds its
// level. Only the press knows the resolved values, so the check is here.
// Act holds the event to the very checks that the server's Apply makes,
// so the server takes each event it appends. Act does not throttle: the
// caller adds an action only while EncodedSince of the acknowledged
// length is under MaxPendingInput (ui.md §6, ssp.md §10.1). Without that,
// a diff can grow past MaxDiffBytes, which the server refuses, or past
// RetainBytes, which Diff cannot make. On error the stream is as it was,
// and the caller logs it (ui.md §6).
func (e *Events) Act(a ActionEvent) error {
	got, body, err := a.encode()
	if err != nil {
		return err
	}
	e.append(eventEntry{Event: Event{Action: got}, kind: kindAction, body: body})
	return nil
}

// Check is the check that Act makes, with no stream: the renderer calls
// it at the press, so that it logs a press that would not be sent where
// it logs the press (ui.md §6).
//
// The body that it makes is zeroed, as it may hold an obscured
// TextField's value (ui.md §5.6).
func (a ActionEvent) Check() error {
	_, body, err := a.encode()
	clear(body)
	return err
}

// encode is a's body, and a as the server reads it back, or why a breaks
// a bound of ui.md §6.
func (a ActionEvent) encode() (ActionEvent, []byte, error) {
	if err := a.Context.CheckLong(); err != nil {
		return ActionEvent{}, nil, fmt.Errorf("a2ui: the action %q of component %q: %w", a.Name, a.Source, err)
	}
	// The body is made at its full size first, as Detach makes its
	// array, so that no growth leaves a copy of an obscured value in an
	// old array (ui.md §5.6).
	body := appendActionEvent(make([]byte, 0, actionEventLen(a)), a)
	if len(body) > MaxKeyEvent {
		clear(body)
		return ActionEvent{}, nil, fmt.Errorf("a2ui: the action %q of component %q is %d bytes, over %d", a.Name, a.Source, len(body), MaxKeyEvent)
	}
	got, err := readActionEvent(body)
	if err != nil {
		clear(body)
		return ActionEvent{}, nil, fmt.Errorf("a2ui: the action %q of component %q: %w", a.Name, a.Source, err)
	}
	return got, body, nil
}

// appendActionEvent appends the body of an action event (ui.md §6): seq,
// name, source component id, context, then, for an event with a mark,
// edits or a userMessage, the mark and the edits, then, for an event with
// a userMessage, the count of the edits even when it is 0, the edits, the
// byte 1 and the userMessage; and no tail. An event with none of them ends after
// its context, as one from before the mark did, and one without a
// userMessage as one from before B36 did.
func appendActionEvent(b []byte, a ActionEvent) []byte {
	b = tlv.AppendUvarint(b, a.Seq)
	b = tlv.AppendStr(b, a.Name)
	b = tlv.AppendStr(b, a.Source)
	b = tlv.AppendContext(b, a.Context, a.refs())
	if !a.Secret && len(a.Edits) == 0 && !a.HasUserMessage {
		return b
	}
	mark := byte(0)
	if a.Secret {
		mark = 1
	}
	b = append(b, mark)
	if len(a.Edits) > 0 || a.HasUserMessage {
		b = tlv.AppendUvarint(b, uint64(len(a.Edits)))
		for _, e := range a.Edits {
			b = tlv.AppendStr(b, e.Path)
			b = tlv.AppendValue(b, e.Value)
		}
	}
	if a.HasUserMessage {
		b = tlv.AppendStr(append(b, 1), a.UserMessage)
	}
	return b
}

// actionEventLen is the length that appendActionEvent appends for a.
func actionEventLen(a ActionEvent) int {
	n := uvarintLen(a.Seq) + tlv.StrLen(a.Name) + tlv.StrLen(a.Source) + tlv.ContextLen(a.Context, a.refs())
	if !a.Secret && len(a.Edits) == 0 && !a.HasUserMessage {
		return n
	}
	n++
	if len(a.Edits) > 0 || a.HasUserMessage {
		n += uvarintLen(uint64(len(a.Edits)))
		for _, e := range a.Edits {
			n += tlv.StrLen(e.Path) + tlv.ValueLen(e.Value)
		}
	}
	if a.HasUserMessage {
		n += 1 + tlv.StrLen(a.UserMessage)
	}
	return n
}

// refs is, for each member of a's context, the path of the edit that it
// goes as a reference to, or "" for a member that goes as a value; nil
// when none is a reference (ui.md §6, B28). A member is a reference only
// when a binding gave it (Bindings), it is a string, the edit at the
// binding's path is the only edit at that path, its value is the same
// string, and no other member references that edit yet. So the reader
// takes each reference, and the owner sees the same context.
func (a ActionEvent) refs() []string {
	if len(a.Bindings) == 0 || len(a.Edits) == 0 || a.Context.Kind != Object {
		return nil
	}
	edits := editsByPath(a.Edits)
	used := make([]bool, len(a.Edits))
	var refs []string
	for _, bd := range a.Bindings {
		i, ok := slices.BinarySearchFunc(a.Context.O, bd.Key, memberCmp)
		j, one := edits[bd.Path]
		if !ok || !one || j < 0 || used[j] {
			continue
		}
		m := a.Context.O[i]
		if m.V.Kind != String || !m.V.Equal(a.Edits[j].Value) {
			continue
		}
		if refs == nil {
			refs = make([]string, len(a.Context.O))
		}
		if refs[i] != "" {
			continue
		}
		used[j] = true
		refs[i] = bd.Path
	}
	return refs
}

// editsByPath maps the path of each edit to its index, or to -1 for a
// path that more than one edit has: a reference to it is not one edit
// (ui.md §6).
func editsByPath(edits []Edit) map[string]int {
	m := make(map[string]int, len(edits))
	for i, e := range edits {
		if _, ok := m[e.Path]; ok {
			m[e.Path] = -1
		} else {
			m[e.Path] = i
		}
	}
	return m
}

// uvarintLen is the length of n as a uvarint.
func uvarintLen(n uint64) int {
	var buf [binary.MaxVarintLen64]byte
	return binary.PutUvarint(buf[:], n)
}

// readActionEvent reads and checks the body of an action event in full (ui.md
// §6): minimal varints, the name and the component id of the grammar of
// an id and within MaxID, and the context an object by the value rules
// of ui.md §4.2 within MaxItems and MaxDepth, the object's own level
// counted, with strings of up to tlv.MaxLongText bytes, as a longText
// field's value may be, and keys within tlv.MaxString. A member of the
// context's top level may be a reference to an edit (tlv.LongContext),
// which expand checks and fills once the edits are read. Then the mark, 0
// or 1, and the edits: each a path that is an absolute pointer to a
// member, within MaxPath, and a value by the same rules. Then a byte, 0
// for no userMessage or 1 for one, and the userMessage, text of at most
// tlv.MaxString bytes (B36). What follows is
// a later release's tail, skipped (versioning.md §8.2 rule 4). Only proto
// knows the surface, so it holds a long string to a longText field
// (Surface.CheckAction).
//
// Each string shares body (tlv.NewAliasReader), so that a wipe of the
// body zeroes the value of an obscured TextField in the event too
// (WipeSecrets).
func readActionEvent(body []byte) (ActionEvent, error) {
	r := tlv.NewAliasReader(body)
	var a ActionEvent
	a.Seq = r.Uvarint(math.MaxUint64)
	a.Name = r.Str(MaxID)
	if r.Err() == nil && !validID(a.Name) {
		r.Fail(fmt.Errorf("%w: the action name %q is not an id", tlv.ErrMalformed, a.Name))
	}
	a.Source = r.Str(MaxID)
	if r.Err() == nil && !validID(a.Source) {
		r.Fail(fmt.Errorf("%w: the source component id %q is not an id", tlv.ErrMalformed, a.Source))
	}
	var refs []tlv.Ref
	a.Context, refs = r.LongContext(MaxPath)
	if r.Err() == nil && r.Len() > 0 {
		switch r.Byte() {
		case 0:
		case 1:
			a.Secret = true
		default:
			r.Fail(fmt.Errorf("%w: the mark is neither 0 nor 1", tlv.ErrMalformed))
		}
	}
	if r.Err() == nil && r.Len() > 0 {
		n := r.Count(tlv.MaxItems)
		for range n {
			e := Edit{Path: r.Str(MaxPath)}
			if r.Err() == nil {
				if p, err := ParsePointer(e.Path); err != nil || len(p) == 0 || e.Path[0] != '/' {
					r.Fail(fmt.Errorf("%w: an edit's path %q is not a pointer to a member", tlv.ErrMalformed, e.Path))
				}
			}
			e.Value = r.LongValue()
			if r.Err() != nil {
				break
			}
			a.Edits = append(a.Edits, e)
		}
	}
	if r.Err() == nil && r.Len() > 0 {
		switch r.Byte() {
		case 0:
		case 1:
			a.UserMessage, a.HasUserMessage = r.Text(tlv.MaxString), true
		default:
			r.Fail(fmt.Errorf("%w: the userMessage mark is neither 0 nor 1", tlv.ErrMalformed))
		}
	}
	r.Skip()
	if err := r.Err(); err != nil {
		return ActionEvent{}, fmt.Errorf("reading an action event: %w", err)
	}
	if err := a.expand(refs); err != nil {
		return ActionEvent{}, fmt.Errorf("reading an action event: %w", err)
	}
	return a, nil
}

// expand puts into a's context the value of the edit that each reference
// names (ui.md §6, B28), so the owner sees the context as if each value
// came in full. It refuses the event when a reference names a path that
// no edit has, or that more than one edit has, or an edit whose value is
// not a string, or an edit that another reference names. The error names
// no path and no length: the event may be marked (ui.md §5.6). The value
// shares the edit's bytes, so a wipe of the body zeroes both.
func (a *ActionEvent) expand(refs []tlv.Ref) error {
	if len(refs) == 0 {
		return nil
	}
	edits := editsByPath(a.Edits)
	used := make([]bool, len(a.Edits))
	a.Bindings = make([]Binding, 0, len(refs))
	for _, ref := range refs {
		j, ok := edits[ref.Path]
		switch {
		case !ok:
			return fmt.Errorf("%w: a context value references an edit that the event does not have", tlv.ErrMalformed)
		case j < 0:
			return fmt.Errorf("%w: a context value references a path that more than one edit has", tlv.ErrMalformed)
		case used[j]:
			return fmt.Errorf("%w: a context value references an edit that another one references", tlv.ErrMalformed)
		case a.Edits[j].Value.Kind != String:
			return fmt.Errorf("%w: a context value references an edit whose value is not a string", tlv.ErrMalformed)
		}
		used[j] = true
		m := &a.Context.O[ref.Member]
		m.V = a.Edits[j].Value
		a.Bindings = append(a.Bindings, Binding{Key: m.K, Path: ref.Path})
	}
	return nil
}

func (e *Events) append(en eventEntry) {
	n := en.encodedLen()
	e.total += uint64(n)
	e.kept += n
	if e.room == nil || e.room.free == 0 || cap(e.entries)-len(e.entries) != e.room.free {
		// Another clone has appended past our end, or there is no room:
		// copy, which also lets go of any forgotten events the old array
		// still holds.
		grown := make([]eventEntry, len(e.entries), 2*len(e.entries)+16)
		copy(grown, e.entries)
		e.entries = grown
		e.room = &eventRoom{free: cap(grown) - len(grown)}
	}
	en.end = e.total
	e.entries = append(e.entries, en)
	e.room.free--
	drop := 0
	for e.kept > RetainBytes && drop < len(e.entries)-1 {
		e.kept -= e.entries[drop].encodedLen()
		// A forgotten event is acknowledged (the client appends only
		// under MaxPendingInput), and no diff reads it again: a marked
		// one is zeroed as it goes (ui.md §5.6).
		if e.entries[drop].Action.Secret {
			clear(e.entries[drop].body)
		}
		drop++
	}
	e.entries = e.entries[drop:]
	e.first += uint64(drop)
}

// WipeSecrets zeroes the body of each kept event before index n that
// is marked Secret (ui.md §5.6): the client calls it with
// the length that the server acknowledged, and proto with the length that
// it read. Every clone shares the bodies, so no old SSP state holds the
// value after it. No diff reads these events again: SSP diffs only from
// an acknowledged version, and the receiver only appends.
func (e *Events) WipeSecrets(n uint64) {
	for i := range e.entries {
		if e.first+uint64(i) >= n {
			break
		}
		if en := &e.entries[i]; en.Action.Secret {
			clear(en.body)
		}
	}
}

// Len is the number of events ever appended, so the server can ask for
// what it has not yet read.
func (e *Events) Len() uint64 { return e.first + uint64(len(e.entries)) }

// Since is every event from index n onwards that the stream still holds.
// If the stream has forgotten some of them, the first event returned is
// numbered Len() - len(result), above n: the server treats that as a
// client that ignored flow control (ssp.md §10.1).
func (e *Events) Since(n uint64) []Event {
	if n >= e.Len() {
		return nil
	}
	kept := e.entries[max(n, e.first)-e.first:]
	events := make([]Event, len(kept))
	for i := range kept {
		events[i] = kept[i].Event
	}
	return events
}

// EncodedSince is the encoded size of the events from index n to Len():
// how much the client has pending past n (ssp.md §10.1). An n before the
// oldest kept event counts as more than anything: the stream cannot say,
// and a client that sees it adds nothing, which is safe.
func (e *Events) EncodedSince(n uint64) int {
	switch {
	case n >= e.Len():
		return 0
	case n < e.first:
		return math.MaxInt
	case n == e.first:
		return e.kept
	}
	return int(e.total - e.entries[n-e.first-1].end)
}

// Clone is a copy that later appends to either do not affect.
func (e *Events) Clone() *Events {
	c := *e
	return &c
}

// Equal compares lengths: events are only appended, so two streams of one
// session with the same length hold the same events.
func (e *Events) Equal(other *Events) bool { return e.Len() == other.Len() }

// Diff is every event from from.Len() to e.Len(), in the form of ssp.md
// §10.1: start, count, then a kind, a length and a body for each event.
// from must be an earlier version of e whose events e still keeps; SSP
// diffs only from what the server acknowledged, which RetainBytes keeps,
// so anything else is a bug. No change is a diff of no events, as on the
// input stream (ssp.md §10.1, ui.md §6: the same diff).
func (e *Events) Diff(from *Events) []byte {
	start := from.Len()
	if start > e.Len() {
		panic(fmt.Sprintf("a2ui: a UI event diff from %d events to %d", start, e.Len()))
	}
	if start < e.first {
		panic(fmt.Sprintf("a2ui: a UI event diff from event %d, which the stream has forgotten (it keeps from %d)", start, e.first))
	}
	entries := e.entries[start-e.first:]
	// The diff is made at its full size first: a body can hold an
	// obscured value, and a growth would leave a copy of it (ui.md §5.6).
	n := uvarintLen(start) + uvarintLen(uint64(len(entries)))
	for i := range entries {
		n += entries[i].encodedLen()
	}
	b := tlv.AppendUvarint(make([]byte, 0, n), start)
	b = tlv.AppendUvarint(b, uint64(len(entries)))
	for i := range entries {
		b = tlv.AppendKindRecord(b, entries[i].kind, entries[i].body)
	}
	return b
}

// errEventDiff marks every refusal of a UI event diff.
var errEventDiff = errors.New("a2ui: a UI event diff refused")

// Apply appends the events of a diff made from a stream of exactly this
// length. The diff is the client's, so it is hostile input to proto
// (ui.md §6): it is checked in full before anything is appended, a
// refused event refuses the whole diff, and on error the stream is as it
// was. A diff of no events is no change; an empty diff has no header, so
// it is refused, as on the input stream (ssp.md §10.1).
func (e *Events) Apply(diff []byte) error {
	if len(diff) > MaxDiffBytes {
		return fmt.Errorf("%w: %d bytes, over %d", errEventDiff, len(diff), MaxDiffBytes)
	}
	r := tlv.NewReader(diff)
	start := r.Uvarint(math.MaxUint64)
	n := r.Uvarint(MaxDiffEvents)
	if err := r.Err(); err != nil {
		return fmt.Errorf("%w: reading its header: %w", errEventDiff, err)
	}
	if start != e.Len() {
		return fmt.Errorf("%w: it starts at event %d, but the stream has %d", errEventDiff, start, e.Len())
	}
	// Every event is at least 3 bytes, so the count can make us
	// allocate no more than the diff's own length does.
	if n > uint64(r.Len()/3) {
		return fmt.Errorf("%w: %d events in %d bytes", errEventDiff, n, r.Len())
	}
	events := make([]eventEntry, 0, n)
	for i := range n {
		kind, body := r.Byte(), r.Bytes(MaxKeyEvent)
		if err := r.Err(); err != nil {
			return fmt.Errorf("%w: reading event %d: %w", errEventDiff, start+i, err)
		}
		if len(body) == 0 {
			return fmt.Errorf("%w: event %d has an empty body", errEventDiff, start+i)
		}
		en := eventEntry{kind: kind, body: bytes.Clone(body)}
		switch {
		case kind == kindAction:
			a, err := readActionEvent(en.body)
			if err != nil {
				return fmt.Errorf("%w: event %d: %w", errEventDiff, start+i, err)
			}
			en.Action = a
		case kind&tlv.Ignorable != 0:
			// A later release's event, marked as one to ignore: it keeps
			// its index and does nothing (ui.md §6).
			en.Other, en.OtherLen = kind, len(body)
		default:
			return fmt.Errorf("%w: event %d has the unknown critical kind %#02x", errEventDiff, start+i, kind)
		}
		events = append(events, en)
	}
	r.End()
	if err := r.Err(); err != nil {
		return fmt.Errorf("%w: %w", errEventDiff, err)
	}
	for _, en := range events {
		e.append(en)
	}
	return nil
}
