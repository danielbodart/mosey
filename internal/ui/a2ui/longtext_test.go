package a2ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// longField is a longText TextField that binds path.
func longField(id, path string) string {
	return `{"id":"` + id + `","component":"TextField","label":"Notes","value":{"@path":"` + path + `"},"variant":"longText"}`
}

// shortField is a shortText TextField that binds path.
func shortField(id, path string) string {
	return `{"id":"` + id + `","component":"TextField","label":"Name","value":{"@path":"` + path + `"}}`
}

// notes is a createSurface line of a longText field at /notes, with a
// one-line field at /name, and data as its data model.
func notes(data string) string {
	return dataLine(data, column("root", "notes", "name"), longField("notes", "/notes"), shortField("name", "/name"))
}

// longText is a JSON string of n bytes.
func longText(n int) string { return `"` + strings.Repeat("x", n) + `"` }

// jsonVerdict is what proto says of a createSurface line: nil when it
// takes the line as a surface (CheckJSONLine, NewSurface, Surfaces.With).
func jsonVerdict(t *testing.T, line string) error {
	t.Helper()
	m, err := CheckJSONLine(lf([]byte(line)), Remote)
	if err != nil {
		return err
	}
	s, err := NewSurface(1, m)
	if err != nil {
		return err
	}
	s.Hops = testHops
	_, err = NewSurfaces().With(s)
	return err
}

// wireVerdict is what the client says of a create record of the
// surface of notes with data as its data model, which no sender's check
// has seen: nil when Apply takes it.
func wireVerdict(t *testing.T, data Value) error {
	t.Helper()
	s := surfaceOf(t, 1, notes(`{}`))
	s.Data = data
	return NewSurfaces().Apply(encodeRecords(createRecord(s)))
}

// ui.md §7, §15: a longText field's value may have MaxLongText bytes, and
// no more; any other string stays within MaxString. The socket's JSON
// reader and the wire's TLV reader agree at each edge.
func TestTheJSONAndTheWireAgreeOnALongValue(t *testing.T) {
	for _, c := range []struct {
		name string
		path string
		n    int
		ok   bool
	}{
		{"MaxString at the longText field", "notes", tlv.MaxString, true},
		{"MaxString+1 at the longText field", "notes", tlv.MaxString + 1, true},
		{"MaxLongText at the longText field", "notes", tlv.MaxLongText, true},
		{"MaxLongText+1 at the longText field", "notes", tlv.MaxLongText + 1, false},
		{"MaxString at the one-line field", "name", tlv.MaxString, true},
		{"MaxString+1 at the one-line field", "name", tlv.MaxString + 1, false},
		{"MaxString+1 at no field", "other", tlv.MaxString + 1, false},
	} {
		line := notes(`{"` + c.path + `":` + longText(c.n) + `}`)
		jerr := jsonVerdict(t, line)
		werr := wireVerdict(t, ObjectOf(M(c.path, StringValue(strings.Repeat("x", c.n)))))
		if (jerr == nil) != c.ok || (werr == nil) != c.ok {
			t.Errorf("%s: the socket says %v and the wire says %v; want ok %v", c.name, jerr, werr, c.ok)
		}
		if werr != nil && !errors.Is(werr, tlv.ErrMalformed) {
			t.Errorf("%s: the wire refuses with %v, not ErrMalformed", c.name, werr)
		}
	}
}

// ui.md §7: only the value of a longText field takes the larger bound. A
// key of the data model, and a string of the line outside its data
// model, such as a label, stay within MaxString.
func TestOnlyAValueOfTheDataModelTakesTheLargerBound(t *testing.T) {
	for name, line := range map[string]string{
		"a long key": notes(`{` + longText(tlv.MaxString+1) + `:"x"}`),
		"a long label": dataLine(`{}`, column("root", "notes"),
			`{"id":"notes","component":"TextField","label":`+longText(tlv.MaxString+1)+`,"value":{"@path":"/notes"},"variant":"longText"}`),
		"a long surface label": strings.Replace(notes(`{}`), `"dataModel"`, `"metadata":{"extensions":{"mosey_label":`+longText(tlv.MaxString+1)+`}},"dataModel"`, 1),
	} {
		if err := jsonVerdict(t, line); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// ui.md §7: a longText field in a template binds a path in each row, so
// each row's value may be long; a long value elsewhere in the row is not
// a field's.
func TestALongTextFieldInATemplateTakesALongValueInEachRow(t *testing.T) {
	list := func(data string) string {
		return dataLine(data, `{"id":"root","component":"List","children":{"componentId":"row","path":"/rows"}}`,
			`{"id":"row","component":"TextField","label":"Notes","value":{"@path":"text"},"variant":"longText"}`)
	}
	long := longText(tlv.MaxString + 1)
	if err := jsonVerdict(t, list(`{"rows":[{"text":`+long+`},{"text":`+long+`}]}`)); err != nil {
		t.Errorf("a long value in each row: %v", err)
	}
	if err := jsonVerdict(t, list(`{"rows":[{"text":"a","other":`+long+`}]}`)); err == nil {
		t.Error("a long value beside the row's field is taken")
	}
}

// ui.md §7: the owner sends the field before a long value at its path,
// and takes the long value away before the field. A message that would
// leave a long value with no longText field changes nothing.
func TestALongValueNeedsItsFieldBeforeAndAfter(t *testing.T) {
	long := longText(tlv.MaxString + 1)
	bare := surfaceOf(t, 1, dataLine(`{}`, column("root", "name"), shortField("name", "/name")))
	early := mustCheck(t, `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/notes","value":`+long+`}}`, Remote)
	if _, err := bare.Apply(early); err == nil {
		t.Error("a long value before its field is taken")
	}
	withField := mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+
		column("root", "notes", "name")+`,`+longField("notes", "/notes")+`]}}`, Remote)
	s, err := bare.Apply(withField)
	if err != nil {
		t.Fatal(err)
	}
	if s, err = s.Apply(early); err != nil {
		t.Fatalf("a long value after its field: %v", err)
	}
	drop := mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+column("root", "name")+`]}}`, Remote)
	if _, err := s.Apply(drop); err == nil {
		t.Error("an update that takes the field away from its long value is taken")
	}
	short := mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+shortField("notes", "/notes")+`]}}`, Remote)
	if _, err := s.Apply(short); err == nil {
		t.Error("an update that makes the long value's field a one-line field is taken")
	}
}

// ui.md §4.4: a data record of the wire may set a long value at a
// longText field's path, and nowhere else, and a refused diff changes
// nothing.
func TestADataRecordTakesALongValueOnlyAtALongTextField(t *testing.T) {
	s := surfaceOf(t, 1, notes(`{}`))
	st := surfacesOf(t, s)
	long := StringValue(strings.Repeat("x", tlv.MaxLongText))
	data := func(path string) []byte {
		p, err := ParsePointer(path)
		if err != nil {
			t.Fatal(err)
		}
		return encodeRecords(tlv.AppendKindRecord(nil, recData, appendData(nil, 1, p, long)))
	}
	mustNotChange(t, st, data("/name"), tlv.ErrMalformed)
	if err := st.Apply(data("/notes")); err != nil {
		t.Fatalf("a long value at the longText field: %v", err)
	}
}

// ui.md §4.1: a path that had a longText field and now has only a
// one-line field went, so the user's long text there drops.
func TestAFieldThatIsNoLongerLongTextCountsAsGone(t *testing.T) {
	s := surfaceOf(t, 1, notes(`{}`))
	m := mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+shortField("notes", "/notes")+`]}}`, Remote)
	n, err := s.Apply(m)
	if err != nil {
		t.Fatal(err)
	}
	if !n.Writes.Since(Pointer{"notes"}, s.Writes.Last()) {
		t.Error("a longText field that became a one-line field counts no write at its path")
	}
}

// save is a press of a Save button on the notes surface: its context
// carries notes, and with edits the user's text goes in them too.
func save(notes string, edits bool) ActionEvent {
	a := ActionEvent{Seq: 1, Name: "save", Source: "save", Context: ObjectOf(M("notes", StringValue(notes)))}
	if edits {
		a.Edits = []Edit{{Path: "/notes", Value: StringValue(notes)}}
	}
	return a
}

// ui.md §6: a longText field's value of MaxLongText bytes goes in an
// action, in its context or in an edit, and the server reads it as it
// was. A value one byte longer is not sent.
func TestALongTextValueGoesInAnAction(t *testing.T) {
	long := strings.Repeat("x", tlv.MaxLongText)
	for _, a := range []ActionEvent{save(long, false), {Seq: 1, Name: "save", Source: "save", Context: ObjectOf(),
		Edits: []Edit{{Path: "/notes", Value: StringValue(long)}}}} {
		client, server := NewEvents(), NewEvents()
		if err := client.Act(a); err != nil {
			t.Fatal(err)
		}
		if err := server.Apply(client.Diff(NewEvents())); err != nil {
			t.Fatal(err)
		}
		got := server.Since(0)[0].Action
		if !got.Context.Equal(a.Context) || len(got.Edits) != len(a.Edits) {
			t.Errorf("the server read another action")
		}
	}
	if err := NewEvents().Act(save(long+"x", false)); err == nil {
		t.Error("a value of MaxLongText+1 bytes was sent")
	}
}

// ui.md §6, §15: one action event is at most MaxKeyEvent, two values of
// MaxLongText. So a press that carries a value of MaxLongText bytes in its
// context and in its edits does not fit, and is not sent. The test logs
// the longest value that fits twice with these short ids.
func TestALongTextValueOfFullLengthDoesNotFitTwiceInAnAction(t *testing.T) {
	if err := NewEvents().Act(save(strings.Repeat("x", tlv.MaxLongText), true)); err == nil {
		t.Fatal("a press with a value of MaxLongText in its context and its edits was sent")
	}
	n := tlv.MaxLongText
	for n > 0 && NewEvents().Act(save(strings.Repeat("x", n), true)) != nil {
		n--
	}
	if n < tlv.MaxLongText-64 {
		t.Errorf("only %d bytes fit twice", n)
	}
	t.Logf("the longest value that fits in the context and in the edits: %d bytes", n)
}

// ui.md §6: proto holds a long string of an action to the surface that
// it has: in an edit only at a longText field's path, and in the context
// only on a surface with a longText field.
func TestProtoTakesALongStringOfAnActionOnlyForALongTextField(t *testing.T) {
	long := strings.Repeat("x", tlv.MaxString+1)
	withField := surfaceOf(t, 1, notes(`{}`))
	without := surfaceOf(t, 1, dataLine(`{}`, column("root", "name"), shortField("name", "/name")))
	if err := withField.CheckAction(save(long, true)); err != nil {
		t.Errorf("a long value of the longText field: %v", err)
	}
	if err := without.CheckAction(save(long, false)); err == nil {
		t.Error("a long context on a surface with no longText field is taken")
	}
	atName := ActionEvent{Seq: 1, Name: "save", Source: "save", Context: ObjectOf(), Edits: []Edit{{Path: "/name", Value: StringValue(long)}}}
	if err := withField.CheckAction(atName); err == nil {
		t.Error("a long edit at the one-line field is taken")
	}
	if err := without.CheckAction(save("short", true)); err != nil {
		t.Errorf("an action with no long string: %v", err)
	}
}

// ui.md §5.4: the action line's data model takes a long edit at a
// longText field's path, and keeps proto's copy for one elsewhere.
func TestTheActionLinesDataModelTakesALongEditOnlyAtALongTextField(t *testing.T) {
	s := surfaceOf(t, 1, notes(`{"name":"n","notes":"a"}`))
	long := StringValue(strings.Repeat("x", tlv.MaxLongText))
	if m := save(long.S, true).DataModel(s); !m.Equal(ObjectOf(M("name", StringValue("n")), M("notes", long))) {
		t.Error("a long edit at the longText field is not in the data model")
	}
	atName := ActionEvent{Edits: []Edit{{Path: "/name", Value: long}}}
	if m := atName.DataModel(s); !m.Equal(s.Data) {
		t.Error("a long edit at the one-line field is in the data model")
	}
}
