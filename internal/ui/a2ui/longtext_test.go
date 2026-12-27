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
