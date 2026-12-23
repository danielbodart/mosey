package fieldedit

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// login is an owner's surface with an obscured TextField at /password,
// whose value is "".
func login(t *testing.T) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1",`+
		`"components":[{"id":"root","component":"TextField","label":"Password","value":{"@path":"/password"},"variant":"obscured"}],`+
		`"dataModel":{"password":"","user":"dan"}}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// write is s after the owner's updateDataModel of v at p, as proto
// applies it.
func write(t *testing.T, s *a2ui.Surface, p string, v a2ui.Value) *a2ui.Surface {
	t.Helper()
	ptr, err := a2ui.ParsePointer(p)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Apply(&a2ui.Message{Kind: a2ui.UpdateDataModel, SurfaceID: "s", Path: ptr, Value: v})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

var password = a2ui.Pointer{"password"}

// typed is a copy of owner with text typed at /password, and the value
// that the copy holds there, whose bytes are the field's.
func typed(t *testing.T, owner *a2ui.Surface, text string) (*Copy, a2ui.Value) {
	t.Helper()
	c := New(owner)
	c.Edit(password, func(e *secret.Entry) { e.Insert(text) })
	v, _ := a2ui.Lookup(c.Of(owner).Data, password)
	if v.S != text {
		t.Fatalf("the copy holds %q, want %q", v.S, text)
	}
	return c, v
}

func at(t *testing.T, s *a2ui.Surface, p a2ui.Pointer) string {
	t.Helper()
	v, _ := a2ui.Lookup(s.Data, p)
	return v.S
}

// The failure that the write counts fix (ui.md §7) [D: Dan, 2026-12-23]:
// the owner's value at /password is "", the user types a wrong password
// and presses OK, and the owner writes "" again to clear the field. The
// data does not change, and still the field is empty and the old text is
// zeroed.
func TestAnOwnerWriteOfTheSameValueClearsTheFieldAndZeroesTheText(t *testing.T) {
	owner := write(t, login(t), "/password", a2ui.StringValue(""))
	c, old := typed(t, owner, "wrong")
	again := write(t, owner, "/password", a2ui.StringValue(""))
	if !again.Data.Equal(owner.Data) {
		t.Fatal("the owner's data changed")
	}
	if got := at(t, c.Of(again), password); got != "" {
		t.Fatalf("the field holds %q, want it empty", got)
	}
	if old.S != strings.Repeat("\x00", len("wrong")) {
		t.Fatalf("the old text is %q, not zeroed", old.S)
	}
	if es := c.Edits(); len(es) != 0 {
		t.Fatalf("the copy still has %d edits", len(es))
	}
}

// A write at a parent of the edited path replaces it too [A2UI]: the
// whole data model, and a delete of the path.
func TestAWriteAtAParentOrADeleteDropsTheEdit(t *testing.T) {
	for name, w := range map[string]func(*a2ui.Surface) *a2ui.Surface{
		"the whole data model": func(s *a2ui.Surface) *a2ui.Surface {
			return write(t, s, "/", a2ui.ObjectOf(a2ui.M("password", a2ui.StringValue("")), a2ui.M("user", a2ui.StringValue("dan"))))
		},
		"a delete": func(s *a2ui.Surface) *a2ui.Surface { return write(t, s, "/password", a2ui.NullValue()) },
	} {
		t.Run(name, func(t *testing.T) {
			owner := login(t)
			c, old := typed(t, owner, "wrong")
			if got := at(t, c.Of(w(owner)), password); got != "" {
				t.Fatalf("the field holds %q", got)
			}
			if old.S != strings.Repeat("\x00", len("wrong")) {
				t.Fatalf("the old text is %q", old.S)
			}
		})
	}
}

// A write at another path, and any change that is not a write, keep what
// the user typed.
func TestAWriteElsewhereKeepsTheEdit(t *testing.T) {
	owner := login(t)
	c, _ := typed(t, owner, "right")
	n := write(t, owner, "/user", a2ui.StringValue("root"))
	if got := at(t, c.Of(n), password); got != "right" {
		t.Fatalf("the field holds %q, want what the user typed", got)
	}
	other := *n
	other.Label = "a new label"
	if got := at(t, c.Of(&other), password); got != "right" {
		t.Fatalf("after a change that is not a write, the field holds %q", got)
	}
}

// The user types again after the owner's write: the new edit starts from
// the owner's value, and only a later write drops it.
func TestAnEditAfterTheWriteStaysUntilTheNextWrite(t *testing.T) {
	owner := login(t)
	c, _ := typed(t, owner, "wrong")
	cleared := write(t, owner, "/password", a2ui.StringValue(""))
	c.Of(cleared)
	c.Edit(password, func(e *secret.Entry) { e.Insert("right") })
	if got := at(t, c.Of(cleared), password); got != "right" {
		t.Fatalf("the field holds %q", got)
	}
	if got := at(t, c.Of(write(t, cleared, "/password", a2ui.StringValue(""))), password); got != "" {
		t.Fatalf("after the next write the field holds %q", got)
	}
}

// Wipe zeroes the text when the surface goes (ui.md §5.6).
func TestWipeZeroesTheText(t *testing.T) {
	owner := login(t)
	c, old := typed(t, owner, "secret")
	c.Wipe()
	if old.S != strings.Repeat("\x00", len("secret")) {
		t.Fatalf("the text is %q", old.S)
	}
	if got := at(t, c.Of(owner), password); got != "" {
		t.Fatalf("after Wipe the field holds %q", got)
	}
}
