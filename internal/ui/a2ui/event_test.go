package a2ui

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// press is an action event as a renderer resolves it.
func press(seq uint64, name, source string, ctx ...Member) ActionEvent {
	return ActionEvent{Seq: seq, Name: name, Source: source, Context: ObjectOf(ctx...)}
}

// nested is a context whose member value nests levels arrays deep, so
// the context, with its own level, is levels+1 deep.
func nested(levels int) Value {
	v := StringValue("x")
	for range levels {
		v = ArrayOf(v)
	}
	return ObjectOf(M("plan", v))
}

// eventDiff builds a diff by hand: start, count, then kind, length and
// body for each event (ui.md §6, ssp.md §10.1).
func eventDiff(start uint64, events ...[]byte) []byte {
	b := tlv.AppendUvarint(nil, start)
	b = tlv.AppendUvarint(b, uint64(len(events)))
	for _, e := range events {
		b = append(b, e...)
	}
	return b
}

func event(kind byte, body []byte) []byte { return tlv.AppendKindRecord(nil, kind, body) }

func actionBody(a ActionEvent) []byte { return appendActionEvent(nil, a) }

// state is what a refused diff must leave as it was.
type eventsState struct {
	len, kept uint64
	since     []Event
}

func stateOf(e *Events) eventsState {
	return eventsState{e.Len(), uint64(e.EncodedSince(0)), e.Since(0)}
}

func TestAnActionEventRoundTrips(t *testing.T) {
	client, server := NewEvents(), NewEvents()
	acked := client.Clone()
	want := []ActionEvent{
		press(0, "open", "row_3", M("host", StringValue("dan-mac")), M("n", NumberValue(3))),
		press(1<<40, "approve", "ok", M("plan", ObjectOf(M("id", NumberValue(-7.5)), M("tags", ArrayOf(BoolValue(true), NullValue()))))),
		press(5, "close", "x"),
	}
	for _, a := range want {
		if err := client.Act(a); err != nil {
			t.Fatalf("Act(%+v): %v", a, err)
		}
	}
	if err := server.Apply(client.Diff(acked)); err != nil {
		t.Fatalf("the server refused the client's diff: %v", err)
	}
	if !server.Equal(client) {
		t.Fatalf("the server has %d events, the client %d", server.Len(), client.Len())
	}
	got := server.Since(0)
	if len(got) != len(want) {
		t.Fatalf("the server has %d events, want %d", len(got), len(want))
	}
	for i, e := range got {
		if e.Other != 0 || !sameAction(e.Action, want[i]) {
			t.Errorf("event %d is %+v, want %+v", i, e, want[i])
		}
	}
}

// pressOf is a press of the action name from source, whose body is n
// bytes. MaxKeyEvent is more than one string can hold (tlv.MaxString), so
// its context holds as many strings of at most MaxString as it needs:
// these tests are about the body's bound, not the value's.
func pressOf(t testing.TB, seq uint64, name, source string, n int) ActionEvent {
	t.Helper()
	var ms []Member
	for i := 0; len(ms) == 0 || len(actionBody(press(seq, name, source, ms...))) < n; i++ {
		ms = append(ms, M(fmt.Sprintf("k%d", i), StringValue(strings.Repeat("x", tlv.MaxString))))
	}
	last := &ms[len(ms)-1]
	for l := tlv.MaxString; l >= 0; l-- {
		last.V = StringValue(strings.Repeat("x", l))
		if a := press(seq, name, source, ms...); len(actionBody(a)) == n {
			return a
		}
	}
	t.Fatalf("no press of %d bytes", n)
	return ActionEvent{}
}

func TestAnActionAtMaxKeyEventIsSentAndOneByteMoreIsNot(t *testing.T) {
	at, over := pressOf(t, 0, "a", "b", MaxKeyEvent), pressOf(t, 0, "a", "b", MaxKeyEvent+1)
	e := NewEvents()
	if err := e.Act(at); err != nil {
		t.Fatalf("an action of %d bytes was not sent: %v", MaxKeyEvent, err)
	}
	before := stateOf(e)
	if err := e.Act(over); err == nil {
		t.Fatalf("an action of %d bytes was sent", MaxKeyEvent+1)
	}
	if !reflect.DeepEqual(stateOf(e), before) {
		t.Fatal("an action that was not sent changed the stream")
	}
}

func TestCheckRefusesWhatActRefuses(t *testing.T) {
	at, over := pressOf(t, 0, "a", "b", MaxKeyEvent), pressOf(t, 0, "a", "b", MaxKeyEvent+1)
	if err := at.Check(); err != nil {
		t.Fatalf("Check refused an action of %d bytes: %v", MaxKeyEvent, err)
	}
	if err := over.Check(); err == nil {
		t.Fatalf("Check passed an action of %d bytes", MaxKeyEvent+1)
	}
}

func TestAnEventBodyOverMaxKeyEventRefusesTheDiff(t *testing.T) {
	body := actionBody(pressOf(t, 0, "a", "b", MaxKeyEvent+1))
	e := NewEvents()
	if err := e.Apply(eventDiff(0, event(kindAction, body))); err == nil {
		t.Fatalf("the server took an event body of %d bytes", MaxKeyEvent+1)
	}
	if e.Len() != 0 {
		t.Fatal("a refused diff changed the stream")
	}
}

func TestAContextAtMaxDepthIsSentAndOneLevelDeeperIsNot(t *testing.T) {
	// The context object adds one level, so a literal of MaxDepth-1
	// levels always fits (ui.md §6).
	e := NewEvents()
	if err := e.Act(ActionEvent{Name: "a", Source: "b", Context: nested(tlv.MaxDepth - 1)}); err != nil {
		t.Fatalf("a context of %d levels was not sent: %v", tlv.MaxDepth, err)
	}
	if err := e.Act(ActionEvent{Name: "a", Source: "b", Context: nested(tlv.MaxDepth)}); err == nil {
		t.Fatalf("a context of %d levels was sent", tlv.MaxDepth+1)
	}
	deep := appendActionEvent(nil, ActionEvent{Name: "a", Source: "b", Context: nested(tlv.MaxDepth)})
	if err := NewEvents().Apply(eventDiff(0, event(kindAction, deep))); err == nil {
		t.Fatalf("the server took a context of %d levels", tlv.MaxDepth+1)
	}
}

func TestAnActionThatBreaksARuleIsNotSent(t *testing.T) {
	for name, a := range map[string]ActionEvent{
		"a name that is not an id":      press(0, "a\x7fb", "b"),
		"an empty name":                 press(0, "", "b"),
		"a source that is not an id":    press(0, "a", "b\u0085c"),
		"a name over MaxID":             press(0, strings.Repeat("a", MaxID+1), "b"),
		"a context that is not object":  {Name: "a", Source: "b", Context: ArrayOf()},
		"a null context":                {Name: "a", Source: "b"},
		"a control character":           press(0, "a", "b", M("k", StringValue("\x1b[2J"))),
		"keys out of order":             {Name: "a", Source: "b", Context: Value{Kind: Object, O: []Member{M("b", NullValue()), M("a", NullValue())}}},
		"a string over MaxLongText":     press(0, "a", "b", M("k", StringValue(strings.Repeat("x", tlv.MaxLongText+1)))),
		"a key over MaxString":          press(0, "a", "b", M(strings.Repeat("k", tlv.MaxString+1), NullValue())),
		"an array over MaxItems":        press(0, "a", "b", M("k", ArrayOf(make([]Value, tlv.MaxItems+1)...))),
		"a number that is not finite":   press(0, "a", "b", M("k", NumberValue(posInf()))),
		"an unknown kind inside a list": press(0, "a", "b", M("k", ArrayOf(Value{Kind: 9}))),
	} {
		t.Run(name, func(t *testing.T) {
			e := NewEvents()
			if err := e.Act(a); err == nil {
				t.Fatal("it was sent")
			}
			if e.Len() != 0 {
				t.Fatal("an action that was not sent changed the stream")
			}
		})
	}
}

// sameAction compares two action events, their contexts as values.
func sameAction(a, b ActionEvent) bool {
	return a.Seq == b.Seq && a.Name == b.Name && a.Source == b.Source && a.Context.Equal(b.Context)
}

func posInf() float64 { z := 0.0; return 1 / z }

func TestARefusedEventRefusesTheWholeDiff(t *testing.T) {
	good := event(kindAction, actionBody(press(1, "a", "b")))
	for name, bad := range map[string][]byte{
		"an unknown critical kind":   event(0x02, []byte{0}),
		"kind zero":                  event(0x00, []byte{0}),
		"an empty body":              {kindAction, 0},
		"a name that is not an id":   event(kindAction, actionBody(press(1, "\xff", "b"))),
		"a context that is a string": event(kindAction, append(tlv.AppendStr(tlv.AppendStr([]byte{1}, "a"), "b"), 5, 1, 'x')),
		"a seq that is not minimal":  event(kindAction, append([]byte{0x81, 0x00}, actionBody(press(0, "a", "b"))[1:]...)),
		"a body cut short":           event(kindAction, actionBody(press(1, "a", "b"))[:4]),
		"a length past the end":      {kindAction, 50, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := NewEvents()
			if err := e.Act(press(0, "first", "b")); err != nil {
				t.Fatal(err)
			}
			before := stateOf(e)
			if err := e.Apply(eventDiff(1, good, bad)); err == nil {
				t.Fatal("the diff was taken")
			} else if !errors.Is(err, errEventDiff) {
				t.Fatalf("the error %v is not a refused UI event diff", err)
			}
			if !reflect.DeepEqual(stateOf(e), before) {
				t.Fatal("a refused diff changed the stream")
			}
		})
	}
}

func TestADiffThatIsNotFromThisLengthIsRefused(t *testing.T) {
	good := event(kindAction, actionBody(press(1, "a", "b")))
	for name, d := range map[string][]byte{
		"from a later event":             eventDiff(1, good),
		"with bytes after it":            append(eventDiff(0, good), 0),
		"with no header":                 {},
		"with more events than it holds": append([]byte{0, 2}, good...),
	} {
		t.Run(name, func(t *testing.T) {
			e := NewEvents()
			if err := e.Apply(d); err == nil {
				t.Fatal("the diff was taken")
			}
			if e.Len() != 0 {
				t.Fatal("a refused diff changed the stream")
			}
		})
	}
}

// ui.md §6: the stream takes the input stream's diff, so no change is a
// header that counts no events (ssp.md §10.1), from either side.
func TestADiffOfNoEventsIsNoChangeAsOnTheInputStream(t *testing.T) {
	e := streamOf(2)
	d := e.Diff(e.Clone())
	if want := eventDiff(2); !bytes.Equal(d, want) {
		t.Fatalf("the diff of no change is %x, want %x", d, want)
	}
	if err := e.Apply(d); err != nil {
		t.Fatalf("the diff of no change was refused: %v", err)
	}
	if e.Len() != 2 {
		t.Fatalf("the diff of no change made the stream %d events long", e.Len())
	}
}

func TestAnIgnorableUnknownEventTakesAnIndexAndDoesNothing(t *testing.T) {
	e := NewEvents()
	d := eventDiff(0, event(0x80|0x13, []byte("later")), event(kindAction, actionBody(press(2, "a", "b"))))
	if err := e.Apply(d); err != nil {
		t.Fatalf("an ignorable unknown event refused the diff: %v", err)
	}
	got := e.Since(0)
	if len(got) != 2 || got[0].Other != 0x93 || got[0].OtherLen != 5 || got[1].Action.Seq != 2 {
		t.Fatalf("the stream holds %+v; want the unknown event at index 0 and the action at 1", got)
	}
	if e.EncodedSince(0) != len(d)-2 {
		t.Fatalf("the stream counts %d encoded bytes, want %d", e.EncodedSince(0), len(d)-2)
	}
}

func TestATailOnAnActionChangesNothing(t *testing.T) {
	a := press(4, "a", "b", M("k", NumberValue(1)))
	plain, tailed := NewEvents(), NewEvents()
	if err := plain.Apply(eventDiff(0, event(kindAction, actionBody(a)))); err != nil {
		t.Fatal(err)
	}
	// A later field follows the mark, 0 for none, the edits, 0 of
	// them, and the userMessage's mark, 0 for none (ui.md §6).
	if err := tailed.Apply(eventDiff(0, event(kindAction, append(actionBody(a), 0, 0, 0, 0xff, 0x00, 7)))); err != nil {
		t.Fatalf("a tail refused the action: %v", err)
	}
	if !sameAction(plain.Since(0)[0].Action, tailed.Since(0)[0].Action) {
		t.Fatalf("a tail changed the action: %+v, want %+v", tailed.Since(0)[0], plain.Since(0)[0])
	}
}

func TestADiffOverMaxDiffBytesIsRefused(t *testing.T) {
	big := event(kindAction, actionBody(press(0, "a", "b", M("k", StringValue(strings.Repeat("x", 4000))))))
	var events [][]byte
	for range MaxDiffBytes/len(big) + 1 {
		events = append(events, big)
	}
	d := eventDiff(0, events...)
	if len(d) <= MaxDiffBytes {
		t.Fatalf("the test's diff is %d bytes, not over %d", len(d), MaxDiffBytes)
	}
	e := NewEvents()
	if err := e.Apply(d); err == nil || e.Len() != 0 {
		t.Fatalf("a diff of %d bytes: %v, %d events", len(d), err, e.Len())
	}
}

// A client adds an action only while less than MaxPendingInput waits past
// what the server acknowledged (ui.md §6, ssp.md §10.1). Then every diff
// it sends is within MaxDiffBytes, and the server takes it, even when the
// server acknowledges nothing for a long time.
func TestPendingInputWithinMaxPendingInputKeepsEveryDiffWithinMaxDiffBytes(t *testing.T) {
	client, server := NewEvents(), NewEvents()
	acked := client.Clone()
	largest := pressOf(t, 1<<63, strings.Repeat("n", MaxID), strings.Repeat("s", MaxID), MaxKeyEvent)
	for round := range 3 {
		added := 0
		for client.EncodedSince(acked.Len()) < MaxPendingInput {
			if err := client.Act(largest); err != nil {
				t.Fatal(err)
			}
			added++
		}
		d := client.Diff(acked)
		if len(d) > MaxDiffBytes {
			t.Fatalf("round %d: a diff of %d bytes, over %d", round, len(d), MaxDiffBytes)
		}
		if err := server.Apply(d); err != nil {
			t.Fatalf("round %d: the server refused a diff of %d events: %v", round, added, err)
		}
		acked = client.Clone()
	}
	if !server.Equal(client) {
		t.Fatal("the server and the client hold different streams")
	}
}

func TestClonesOfAStreamAppendApart(t *testing.T) {
	a := NewEvents()
	if err := a.Act(press(0, "a", "b")); err != nil {
		t.Fatal(err)
	}
	b := a.Clone()
	if err := a.Act(press(1, "fromA", "b")); err != nil {
		t.Fatal(err)
	}
	if err := b.Act(press(2, "fromB", "b")); err != nil {
		t.Fatal(err)
	}
	if a.Since(1)[0].Action.Name != "fromA" || b.Since(1)[0].Action.Name != "fromB" {
		t.Fatalf("clones share an append: %+v, %+v", a.Since(1), b.Since(1))
	}
}

func TestAStreamForgetsItsOldestEventsPastRetainBytes(t *testing.T) {
	e := NewEvents()
	a := press(0, "a", "b", M("k", StringValue(strings.Repeat("x", 4000))))
	for range 2 * RetainBytes / 4000 {
		if err := e.Act(a); err != nil {
			t.Fatal(err)
		}
	}
	if e.EncodedSince(e.Len()-uint64(len(e.Since(0)))) > RetainBytes {
		t.Fatalf("the stream keeps %d bytes, over %d", e.EncodedSince(e.Len()-uint64(len(e.Since(0)))), RetainBytes)
	}
	if e.EncodedSince(0) < RetainBytes {
		t.Fatal("the stream says it can count from a forgotten event")
	}
	from := e.Clone()
	if err := e.Act(a); err != nil {
		t.Fatal(err)
	}
	other := NewEvents()
	// A server that has every event but the last takes the diff.
	other.first, other.total = from.Len(), from.total
	if err := other.Apply(e.Diff(from)); err != nil {
		t.Fatalf("a diff of a kept event was refused: %v", err)
	}
}

// FuzzEventsApply holds Apply to ui.md §6 and versioning.md §7 on hostile
// diffs: a refused diff changes no state; an accepted diff re-encodes to
// the same bytes, each action's fields re-encode to its body with only a
// tail after them, and a second stream takes the same diff alike.
func FuzzEventsApply(f *testing.F) {
	seedFrom := func(prefix int, acts ...ActionEvent) []byte {
		e := streamOf(prefix)
		from := e.Clone()
		for _, a := range acts {
			if err := e.Act(a); err != nil {
				f.Fatal(err)
			}
		}
		return append([]byte{byte(prefix)}, e.Diff(from)...)
	}
	f.Add([]byte{0})
	f.Add(append([]byte{2}, eventDiff(2)...))
	f.Add(seedFrom(0, press(0, "open", "row", M("host", StringValue("h")))))
	f.Add(seedFrom(2, press(9, "a", "b"), ActionEvent{Name: "deep", Source: "c", Context: nested(tlv.MaxDepth - 1)}))
	f.Add(append([]byte{0}, eventDiff(0, event(0x93, []byte("later")))...))
	f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), 1, 2, 3)))...))
	f.Add(append([]byte{0}, eventDiff(0, event(0x02, []byte{0}))...))
	// Marked actions and edits (ui.md §5.6, §6): a mark with edits, a
	// mark alone, no mark with a tail, and an edit with a tail.
	f.Add(seedFrom(1, ActionEvent{Seq: 4, Name: "ok", Source: "ok", Context: ObjectOf(M("p", StringValue("pw é"))), Secret: true,
		Edits: []Edit{{Path: "/p", Value: StringValue("pw é")}}}))
	f.Add(seedFrom(0, ActionEvent{Name: "ok", Source: "ok", Context: ObjectOf(), Secret: true}))
	// A2UI's userMessage (B36): alone, marked with an edit, empty, and
	// a mark of none with a tail after it.
	f.Add(seedFrom(0, ActionEvent{Name: "sent", Source: "b", Context: ObjectOf(), UserMessage: "Sent 3 files", HasUserMessage: true}))
	f.Add(seedFrom(0, ActionEvent{Name: "send it.now", Source: "é 名前", Context: ObjectOf()}))
	f.Add(seedFrom(1, ActionEvent{Seq: 2, Name: "ok", Source: "ok", Context: ObjectOf(M("p", StringValue("pw"))), Secret: true,
		Edits: []Edit{{Path: "/p", Value: StringValue("pw")}}, UserMessage: "pw", HasUserMessage: true}))
	f.Add(seedFrom(0, ActionEvent{Name: "e", Source: "b", Context: ObjectOf(), HasUserMessage: true}))
	f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), 0, 0, 0, 7)))...))
	f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), 0, 0, 2, 7)))...))
	f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), 0, 9)))...))
	f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), 1, 1, 2, '/', 'p', 0x03, 1, 'x', 7)))...))
	f.Add(append([]byte{1}, eventDiff(1, event(kindAction, actionBody(press(1, "a", "b", M("z", ArrayOf(NumberValue(0.5), StringValue("y")))))))...))
	// A longText field's value (ui.md §6, §15): at MaxLongText in the
	// context and in an edit, and one byte over it in each.
	for _, n := range []int{tlv.MaxLongText, tlv.MaxLongText + 1} {
		long := StringValue(strings.Repeat("x", n))
		f.Add(append([]byte{0}, eventDiff(0, event(kindAction, actionBody(press(1, "a", "b", M("notes", long)))))...))
		f.Add(append([]byte{0}, eventDiff(0, event(kindAction, append(actionBody(press(1, "a", "b")), editField("/notes", tlv.AppendValue(nil, long))...)))...))
	}
	// References to edits (ui.md §6, B28): good ones, a marked one, a
	// full longText value, and each kind of bad one.
	f.Add(seedFrom(0, form("dan", "notes")))
	marked := form("dan", "pw")
	marked.Secret = true
	f.Add(seedFrom(1, marked))
	longForm := save(strings.Repeat("x", tlv.MaxLongText), true)
	longForm.Bindings = []Binding{{Key: "notes", Path: "/notes"}}
	f.Add(seedFrom(0, longForm))
	one := ObjectOf(M("a", NullValue()))
	atA := Edit{Path: "/a", Value: StringValue("x")}
	for _, body := range [][]byte{
		contextBody(one, []string{"/b"}, atA),
		contextBody(ObjectOf(M("a", NullValue()), M("b", NullValue())), []string{"/a", "/a"}, atA),
		contextBody(one, []string{"/a"}),
		contextBody(one, []string{"/a"}, atA, atA),
		contextBody(one, []string{"/a"}, Edit{Path: "/a", Value: NumberValue(1)}),
	} {
		f.Add(append([]byte{0}, eventDiff(0, event(kindAction, body))...))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		if len(in) == 0 {
			return
		}
		e := streamOf(int(in[0] % 3))
		diff := in[1:]
		before := e.Clone()
		was := stateOf(e)
		err := e.Apply(diff)
		if err != nil {
			if !reflect.DeepEqual(stateOf(e), was) || !e.Equal(before) {
				t.Fatalf("a refused diff (%v) changed the stream", err)
			}
			return
		}
		if got := e.Diff(before); !bytes.Equal(got, diff) {
			t.Fatalf("an accepted diff re-encodes to %x, want %x", got, diff)
		}
		for i := range e.entries[before.Len()-e.first:] {
			en := &e.entries[before.Len()-e.first+uint64(i)]
			if en.kind != kindAction {
				continue
			}
			b := appendActionEvent(nil, en.Action)
			if !bytes.HasPrefix(en.body, b) {
				t.Fatalf("an action re-encodes to %x, not a prefix of its body %x", b, en.body)
			}
			if n := actionEventLen(en.Action); n != len(b) {
				t.Fatalf("actionEventLen is %d, the body %d bytes", n, len(b))
			}
			// The same event with each reference as its value reads the
			// same, so the owner's line is the same (ui.md §6, B28).
			literal := en.Action
			literal.Bindings = nil
			got, err := readActionEvent(appendActionEvent(nil, literal))
			if err != nil {
				t.Fatalf("the event with values in place of its references is refused: %v", err)
			}
			at := time.Unix(0, 0)
			if a, b := AppendActionLine(nil, "s", en.Action, at, nil), AppendActionLine(nil, "s", got, at, nil); !bytes.Equal(a, b) {
				t.Fatalf("the owner's line with references:\n%s\nwith values:\n%s", a, b)
			}
		}
		again := before.Clone()
		if err := again.Apply(diff); err != nil || !reflect.DeepEqual(again.Since(0), e.Since(0)) {
			t.Fatalf("a second stream took the same diff otherwise: %v", err)
		}
	})
}

// streamOf is a client's stream with n events already in it.
func streamOf(n int) *Events {
	e := NewEvents()
	for i := range n {
		if err := e.Act(press(uint64(i), "pre", "c", M("i", NumberValue(float64(i))))); err != nil {
			panic(err)
		}
	}
	return e
}

// A marked event's body, and a diff that holds it, are each one array
// made at its full size: no growth leaves a copy of the obscured value
// in an old array (ui.md §5.6).
func TestAMarkedEventIsEncodedWithNoGrowth(t *testing.T) {
	secret := StringValue(strings.Repeat("s3cret", 40))
	a := ActionEvent{Seq: 7, Name: "ok", Source: "ok", Secret: true,
		Context: ObjectOf(M("passphrase", secret), M("n", NumberValue(1.5))),
		Edits:   []Edit{{Path: "/passphrase", Value: secret}}}
	var body []byte
	if allocs := testing.AllocsPerRun(20, func() {
		_, body, _ = a.encode()
	}); allocs > 1+readAllocs(t, a) {
		t.Errorf("encoding a marked event allocates %v times", allocs)
	}
	if len(body) != cap(body) {
		t.Errorf("the body is %d bytes in an array of %d", len(body), cap(body))
	}
	e := NewEvents()
	from := e.Clone()
	if err := e.Act(a); err != nil {
		t.Fatal(err)
	}
	var diff []byte
	if allocs := testing.AllocsPerRun(20, func() { diff = e.Diff(from) }); allocs != 1 {
		t.Errorf("a diff of a marked event allocates %v times", allocs)
	}
	if len(diff) != cap(diff) {
		t.Errorf("the diff is %d bytes in an array of %d", len(diff), cap(diff))
	}
}

// readAllocs is how many allocations encode's read back of a makes, which
// are not of the body.
func readAllocs(t *testing.T, a ActionEvent) float64 {
	t.Helper()
	body := appendActionEvent(make([]byte, 0, actionEventLen(a)), a)
	return testing.AllocsPerRun(20, func() {
		if _, err := readActionEvent(body); err != nil {
			t.Fatal(err)
		}
	})
}
