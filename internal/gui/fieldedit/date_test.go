package fieldedit

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// when is an owner's surface with a DateTimeInput at /count, whose
// value is data's.
func when(t *testing.T, data string) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1",`+
		`"components":[{"id":"root","component":"DateTimeInput","value":{"@path":"/count"}}],`+
		`"dataModel":`+data+`}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A DateTimeInput's draft shows while the path keeps the owner's value;
// a whole value is written, as a string, and a later draft keeps it
// until the next whole value (ui.md §7).
func TestADateDraftWritesOnlyAWholeValue(t *testing.T) {
	owner := when(t, `{"count":"2026-12-29"}`)
	c := New(owner)
	if err := c.EditDate(count, []byte("2027-__-__"), "", false); err != nil {
		t.Fatal(err)
	}
	if v, _ := valueAt(c, owner); v.S != "2026-12-29" {
		t.Errorf("a draft wrote %+v", v)
	}
	if b, ok := c.Text(count); !ok || string(b) != "2027-__-__" {
		t.Errorf("the draft is %q, %v", b, ok)
	}
	if len(c.Edits()) != 0 {
		t.Errorf("a draft is an edit: %+v", c.Edits())
	}
	if err := c.EditDate(count, []byte("2027-01-02"), "2027-01-02", true); err != nil {
		t.Fatal(err)
	}
	c.EditDate(count, []byte("2027-0_-02"), "", false)
	if v, _ := valueAt(c, owner); v.Kind != a2ui.String || v.S != "2027-01-02" {
		t.Errorf("the path holds %+v, want the last whole value", v)
	}
	if es := c.Edits(); len(es) != 1 || es[0].Value.S != "2027-01-02" {
		t.Errorf("the edits are %+v", es)
	}
	c.EditDate(count, []byte("____-__-__"), "", true)
	if v, _ := valueAt(c, owner); v.S != "" {
		t.Errorf("a cleared field holds %+v, want \"\"", v)
	}
}

// The copy writes only a date, a time or a date-time, or "": any other
// value is refused, and the copy does not change.
func TestADateThatIsNoDateIsRefused(t *testing.T) {
	owner := when(t, `{"count":"10:00"}`)
	c := New(owner)
	if err := c.EditDate(count, []byte("x"), "tomorrow", true); !errors.Is(err, ErrValue) {
		t.Fatalf("EditDate took %v", err)
	}
	if _, ok := c.Text(count); ok || c.Of(owner) != owner {
		t.Error("a refused value changed the copy")
	}
}

// The owner's write at the path drops the draft and the value, as for a
// TextField (ui.md §4.1, §7).
func TestTheOwnersWriteDropsADateDraft(t *testing.T) {
	owner := when(t, `{"count":""}`)
	c := New(owner)
	c.EditDate(count, []byte("2026-12-2_"), "", false)
	next := write(t, owner, "/count", a2ui.StringValue("2030-01-01"))
	if _, ok := c.Text(count); !ok {
		t.Fatal("no draft before the owner's write")
	}
	if v, _ := valueAt(c, next); v.S != "2030-01-01" {
		t.Errorf("the path holds %+v after the owner's write", v)
	}
	if _, ok := c.Text(count); ok {
		t.Error("the draft stays after the owner's write")
	}
}
