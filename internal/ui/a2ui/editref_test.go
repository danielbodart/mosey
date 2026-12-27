package a2ui

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// ui.md §6, B28: a context value that a binding gave, equal to an edit
// at the binding's path, goes as a reference to the edit.

// form is a press of a form with two fields, whose context binds both
// and holds a literal, and whose edits hold both fields' values.
func form(name, notes string) ActionEvent {
	return ActionEvent{Seq: 3, Name: "save", Source: "save",
		Context: ObjectOf(M("kind", StringValue("note")), M("name", StringValue(name)), M("notes", StringValue(notes))),
		Edits: []Edit{
			{Path: "/form/name", Value: StringValue(name)},
			{Path: "/form/notes", Value: StringValue(notes)},
		},
		Bindings: []Binding{{Key: "name", Path: "/form/name"}, {Key: "notes", Path: "/form/notes"}},
	}
}

// sent is the event as proto reads it after the client's Act, and the
// body that went on the wire.
func sent(t *testing.T, a ActionEvent) (ActionEvent, []byte) {
	t.Helper()
	client, server := NewEvents(), NewEvents()
	from := client.Clone()
	if err := client.Act(a); err != nil {
		t.Fatalf("Act: %v", err)
	}
	if err := server.Apply(client.Diff(from)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return server.Since(0)[0].Action, client.entries[0].body
}

// line is the owner's action line of a.
func line(a ActionEvent) string {
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	data := ObjectOf(M("form", ObjectOf()))
	return string(AppendActionLine(nil, "s", a, at, &data))
}

func TestAContextReferenceGivesTheOwnerTheSameLineAsTheValue(t *testing.T) {
	withRefs := form("dan", strings.Repeat("n", 300))
	literal := withRefs
	literal.Bindings = nil
	got, body := sent(t, withRefs)
	want, literalBody := sent(t, literal)
	if len(literalBody)-len(body) < 250 {
		t.Errorf("the body with references is %d bytes, the literal one %d: no value went once", len(body), len(literalBody))
	}
	if line(got) != line(want) {
		t.Errorf("the owner's line with references:\n%s\nwith values:\n%s", line(got), line(want))
	}
	if !got.Context.Equal(literal.Context) || !reflect.DeepEqual(got.Edits, literal.Edits) {
		t.Errorf("proto read %v, want %v", got, literal)
	}
}

// A reference shares the edit's bytes in the body, so a wipe of a marked
// event zeroes the context's value too (ui.md §5.6).
func TestAWipeOfAMarkedEventZeroesAReferencedValue(t *testing.T) {
	a := form("dan", "secret notes")
	a.Secret = true
	server := NewEvents()
	client := NewEvents()
	if err := client.Act(a); err != nil {
		t.Fatal(err)
	}
	if err := server.Apply(client.Diff(NewEvents())); err != nil {
		t.Fatal(err)
	}
	server.WipeSecrets(server.Len())
	got := server.Since(0)[0].Action
	if s := got.Context.O[2].V.S; s != strings.Repeat("\x00", len(s)) {
		t.Errorf("the referenced value after the wipe is %q", s)
	}
}

// contextBody is an action body with the context ctx in the form of
// AppendContext, then a mark of 0 and the edits.
func contextBody(ctx Value, refs []string, edits ...Edit) []byte {
	b := tlv.AppendUvarint(nil, 1)
	b = tlv.AppendStr(b, "save")
	b = tlv.AppendStr(b, "save")
	b = tlv.AppendContext(b, ctx, refs)
	if len(edits) == 0 {
		return b
	}
	b = tlv.AppendUvarint(append(b, 0), uint64(len(edits)))
	for _, e := range edits {
		b = tlv.AppendValue(tlv.AppendStr(b, e.Path), e.Value)
	}
	return b
}

func TestABadContextReferenceRefusesTheEventAndChangesNothing(t *testing.T) {
	x := StringValue("x")
	one := ObjectOf(M("a", NullValue()))
	two := ObjectOf(M("a", NullValue()), M("b", NullValue()))
	atA := Edit{Path: "/a", Value: x}
	nested := tlv.AppendUvarint(nil, 1)
	nested = tlv.AppendStr(nested, "save")
	nested = tlv.AppendStr(nested, "save")
	nested = append(nested, 7, 1, 1, 'a', 6, 1, tlv.TagEditRef)
	nested = tlv.AppendStr(nested, "/a")
	nested = append(nested, 0, 1)
	nested = tlv.AppendValue(tlv.AppendStr(nested, "/a"), x)
	for name, body := range map[string][]byte{
		"a path that no edit has":             contextBody(one, []string{"/b"}, atA),
		"a second reference to one edit":      contextBody(two, []string{"/a", "/a"}, atA),
		"an event with no edits":              contextBody(one, []string{"/a"}),
		"a path that two edits have":          contextBody(one, []string{"/a"}, atA, atA),
		"an edit whose value is not a string": contextBody(one, []string{"/a"}, Edit{Path: "/a", Value: NumberValue(1)}),
		"a reference inside a member's value": nested,
	} {
		e := streamOf(1)
		was, before := stateOf(e), e.Clone()
		if err := e.Apply(eventDiff(1, event(kindAction, body))); err == nil {
			t.Errorf("%s: the event is taken", name)
		}
		if !reflect.DeepEqual(stateOf(e), was) || !e.Equal(before) {
			t.Errorf("%s: the refused event changed the stream", name)
		}
	}
	// The control: the same event with a good reference is taken.
	e := streamOf(1)
	if err := e.Apply(eventDiff(1, event(kindAction, contextBody(one, []string{"/a"}, atA)))); err != nil {
		t.Errorf("a good reference: %v", err)
	}
}

func TestTheRendererReferencesAnEditOnlyWhenItIsTheSameString(t *testing.T) {
	refOf := func(a ActionEvent) []string { _, body := sent(t, a); return refsIn(t, body) }
	base := form("dan", "n")
	for name, c := range map[string]struct {
		a    func(a ActionEvent) ActionEvent
		want []string
	}{
		"both bound and equal": {func(a ActionEvent) ActionEvent { return a }, []string{"/form/name", "/form/notes"}},
		"a value that differs": {func(a ActionEvent) ActionEvent {
			a.Context.O[1].V = StringValue("other")
			return a
		}, []string{"/form/notes"}},
		"not bound": {func(a ActionEvent) ActionEvent { a.Bindings = a.Bindings[1:]; return a }, []string{"/form/notes"}},
		"a number": {func(a ActionEvent) ActionEvent {
			a.Context.O[1].V = NumberValue(1)
			a.Edits[0].Value = NumberValue(1)
			return a
		}, []string{"/form/notes"}},
		"two keys bound to one edit": {func(a ActionEvent) ActionEvent {
			a.Context.O[1].V = StringValue("n")
			a.Bindings[0].Path = "/form/notes"
			return a
		}, []string{"/form/notes"}},
		"a path that two edits have": {func(a ActionEvent) ActionEvent {
			a.Edits = append(a.Edits, Edit{Path: "/form/name", Value: StringValue("dan")})
			return a
		}, []string{"/form/notes"}},
		"no edits": {func(a ActionEvent) ActionEvent { a.Edits = nil; return a }, nil},
	} {
		a := base
		a.Context = ObjectOf(slices.Clone(base.Context.O)...)
		a.Edits = append([]Edit(nil), base.Edits...)
		a.Bindings = append([]Binding(nil), base.Bindings...)
		if got := refOf(c.a(a)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: references %q, want %q", name, got, c.want)
		}
	}
}

// refsIn is the paths of the references in an action body, in order.
func refsIn(t *testing.T, body []byte) []string {
	t.Helper()
	a, err := readActionEvent(body)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, b := range a.Bindings {
		paths = append(paths, b.Path)
	}
	return paths
}

// ui.md §6, §15: a longText value of MaxLongText goes in the context and
// in the edits of one press, as a reference, and not as the value twice.
func TestALongTextValueOfFullLengthFitsInTheContextAndTheEditsOfAPress(t *testing.T) {
	a := save(strings.Repeat("x", tlv.MaxLongText), true)
	if err := NewEvents().Act(a); err == nil {
		t.Fatal("a press with a value of MaxLongText twice in full was sent")
	}
	a.Bindings = []Binding{{Key: "notes", Path: "/notes"}}
	got, body := sent(t, a)
	if !got.Context.Equal(a.Context) {
		t.Error("proto did not read the context's long value")
	}
	if !bytes.Contains(body, append([]byte{tlv.TagEditRef}, tlv.AppendStr(nil, "/notes")...)) {
		t.Error("the context did not go as a reference")
	}
	t.Logf("the body is %d bytes, under %d", len(body), MaxKeyEvent)
}
