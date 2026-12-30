package fieldedit

import (
	"errors"
	"fmt"
	"math"
	"strconv"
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

// A busy surface: a status area beside the login field writes 20
// different paths, over and over, while the user has typed in the field.
// Those writes reach no TextField, so proto counts none of them (ui.md
// §4.1), and the field keeps what the user typed.
func TestABusySurfaceKeepsWhatTheUserTyped(t *testing.T) {
	owner := login(t)
	c, _ := typed(t, owner, "typing")
	counts := owner.Writes
	for round := range 5 {
		for i := range 20 {
			owner = write(t, owner, fmt.Sprintf("/status%d", i), a2ui.NumberValue(float64(round)))
			if got := at(t, c.Of(owner), password); got != "typing" {
				t.Fatalf("after the write of /status%d in round %d, the field holds %q", i, round, got)
			}
		}
	}
	if !owner.Writes.Equal(counts) {
		t.Fatalf("the counts changed from %v to %v", counts, owner.Writes)
	}
}

// rows is an owner's surface with a List over /users, whose template
// row has a TextField that binds its row's "name".
func rows(t *testing.T) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1",`+
		`"components":[{"id":"root","component":"List","children":{"componentId":"row","path":"/users"}},`+
		`{"id":"row","component":"TextField","label":"Name","value":{"@path":"name"}}],`+
		`"dataModel":{"users":[{"name":"a","age":1},{"name":"b","age":2}],"status":0}}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A TextField in a template (ui.md §4.1): a write at a row's field, at
// the row, or at the list drops the edit of that row; a write at another
// row's field, at a row's other member, or elsewhere keeps it.
func TestAWriteAtATemplateRowsFieldDropsItsEdit(t *testing.T) {
	name := a2ui.Pointer{"users", "1", "name"}
	for _, c := range []struct {
		path string
		v    a2ui.Value
		drop bool
	}{
		{"/users/1/name", a2ui.StringValue("b"), true},
		{"/users/1", a2ui.ObjectOf(a2ui.M("name", a2ui.StringValue("b"))), true},
		{"/users", a2ui.ArrayOf(a2ui.ObjectOf(), a2ui.ObjectOf(a2ui.M("name", a2ui.StringValue("b")))), true},
		{"/users/0/name", a2ui.StringValue("a"), false},
		{"/users/1/age", a2ui.NumberValue(3), false},
		{"/status", a2ui.NumberValue(1), false},
	} {
		t.Run(c.path, func(t *testing.T) {
			owner := rows(t)
			cp := New(owner)
			cp.Edit(name, func(e *secret.Entry) { e.Insert("x") })
			want := "bx"
			if c.drop {
				want = "b"
			}
			if got := at(t, cp.Of(write(t, owner, c.path, c.v)), name); got != want {
				t.Fatalf("the field holds %q, want %q", got, want)
			}
		})
	}
}

// components is s after the owner's updateComponents, as proto applies
// it.
func components(t *testing.T, s *a2ui.Surface, comps string) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+comps+`]}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Apply(m)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The field goes, the owner writes its path while no field shows it, and
// the field comes back (ui.md §4.1) [D: Claude, 2026-12-23]: the write
// took no count, so the edit dropped when the field went, and the field
// shows the owner's value.
func TestAnEditDoesNotOutliveItsField(t *testing.T) {
	owner := login(t)
	c, old := typed(t, owner, "wrong")
	field := `{"id":"root","component":"TextField","label":"Password","value":{"@path":"/password"},"variant":"obscured"}`
	gone := components(t, owner, `{"id":"root","component":"Text","text":"wait"}`)
	c.Of(gone)
	if old.S != strings.Repeat("\x00", len("wrong")) {
		t.Fatalf("after the field went, the old text is %q", old.S)
	}
	written := write(t, gone, "/password", a2ui.StringValue("new"))
	back := components(t, written, field)
	if got := at(t, c.Of(back), password); got != "new" {
		t.Fatalf("the field holds %q, want the owner's value", got)
	}
	// Also when the renderer sees only the last state.
	c2, _ := typed(t, owner, "wrong")
	if got := at(t, c2.Of(back), password); got != "new" {
		t.Fatalf("from the last state alone, the field holds %q", got)
	}
}

var (
	agree  = a2ui.Pointer{"agree"}
	volume = a2ui.Pointer{"volume"}
	picked = a2ui.Pointer{"picked"}
	colour = a2ui.Pointer{"colour"}
	files  = a2ui.Pointer{"files"}
)

// Each typed value goes to its path in the copy and in the edits, as a
// text does (docs/plans/base-catalog-and-themes.md §3.3).
func TestATypedValueGoesToItsPathAndToTheEdits(t *testing.T) {
	owner := login(t)
	c := New(owner)
	c.SetBool(agree, true)
	if err := c.SetNumber(volume, -0.0); err != nil {
		t.Fatal(err)
	}
	if err := c.SetChoices(picked, []string{"b", "a"}, []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetColour(colour, "#5FE3b8"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPaths(files, []string{"/b/", "/a b.txt"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]a2ui.Value{
		"/files":  a2ui.ArrayOf(a2ui.StringValue("/b/"), a2ui.StringValue("/a b.txt")),
		"/agree":  a2ui.BoolValue(true),
		"/volume": a2ui.NumberValue(0),
		"/picked": a2ui.ArrayOf(a2ui.StringValue("b"), a2ui.StringValue("a")),
		"/colour": a2ui.StringValue("#5fe3b8"),
	}
	local := c.Of(owner)
	for _, e := range c.Edits() {
		w, ok := want[e.Path]
		if !ok || !e.Value.Equal(w) {
			t.Errorf("the edit at %s is %v, want %v", e.Path, e.Value, w)
		}
		p, _ := a2ui.ParsePointer(e.Path)
		if v, _ := a2ui.Lookup(local.Data, p); !v.Equal(w) {
			t.Errorf("the copy holds %v at %s, want %v", v, e.Path, w)
		}
		delete(want, e.Path)
	}
	if len(want) != 0 {
		t.Errorf("no edits at %v", want)
	}
}

// A value that its control cannot make is refused, and changes nothing.
func TestAValueThatNoControlCanMakeIsRefusedAndChangesNothing(t *testing.T) {
	owner := login(t)
	c := New(owner)
	for name, err := range map[string]error{
		"NaN":               c.SetNumber(volume, math.NaN()),
		"infinity":          c.SetNumber(volume, math.Inf(-1)),
		"a choice not here": c.SetChoices(picked, []string{"z"}, []string{"a"}),
		"a choice twice":    c.SetChoices(picked, []string{"a", "a"}, []string{"a", "b"}),
		"more choices":      c.SetChoices(picked, []string{"a", "a"}, []string{"a"}),
		"a short colour":    c.SetColour(colour, "#fff"),
		"a named colour":    c.SetColour(colour, "red"),
		"a colour's alpha":  c.SetColour(colour, "#ffffff80"),
		"a colour not hex":  c.SetColour(colour, "#gggggg"),
		"an empty path":     c.SetPaths(files, []string{""}),
		"a path with a tab": c.SetPaths(files, []string{"/a\tb"}),
		"a path twice":      c.SetPaths(files, []string{"/a", "/a"}),
		"too many paths":    c.SetPaths(files, manyPaths(a2ui.MaxOptions+1)),
	} {
		if !errors.Is(err, ErrValue) {
			t.Errorf("%s: %v, want ErrValue", name, err)
		}
	}
	if len(c.Edits()) != 0 || c.Of(owner) != owner {
		t.Fatal("a refused value changed the copy")
	}
}

// The owner's write at a typed path wins, as it does at a text's
// (ui.md §7). The write counts track paths only, so the rule is the same
// for every type. Catalog v1 counts the writes at a TextField's path, so
// the test writes a typed value there.
func TestAnOwnerWriteAtATypedPathWins(t *testing.T) {
	owner := login(t)
	c := New(owner)
	c.SetBool(password, true)
	again := write(t, owner, "/password", a2ui.BoolValue(false))
	if v, _ := a2ui.Lookup(c.Of(again).Data, password); !v.Equal(a2ui.BoolValue(false)) {
		t.Fatalf("the copy holds %v at /password, want the owner's false", v)
	}
	if len(c.Edits()) != 0 {
		t.Fatal("the edit stayed")
	}
}

// A typed value in place of a text zeroes the text first, so no old
// copy of it stays (ui.md §5.6).
func TestATypedValueInPlaceOfATextZeroesTheText(t *testing.T) {
	owner := login(t)
	c, old := typed(t, owner, "secret")
	c.SetBool(password, true)
	if old.S != strings.Repeat("\x00", len("secret")) {
		t.Fatalf("the old text is %q, want it zeroed", old.S)
	}
	if v, _ := a2ui.Lookup(c.Of(owner).Data, password); !v.Equal(a2ui.BoolValue(true)) {
		t.Fatalf("the copy holds %v", v)
	}
}

// notesOwner is an owner's surface with a longText field at /notes,
// whose value is long.
func notesOwner(t *testing.T, long string) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1",`+
		`"components":[{"id":"root","component":"TextField","label":"Notes","value":{"@path":"/notes"},"variant":"longText"}],`+
		`"dataModel":{"notes":"`+long+`"}}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ui.md §7: a longText field's text starts as the owner's value, of up to
// MaxLongText bytes, and takes lines; a field of one line does not take
// such a value.
func TestALongTextFieldStartsAsTheOwnersLongValue(t *testing.T) {
	long := strings.Repeat("x", secret.MaxLongText-1)
	owner := notesOwner(t, long)
	notes := a2ui.Pointer{"notes"}
	c := New(owner)
	c.EditLong(notes, func(e *secret.Entry) {
		if !e.Insert("\n") {
			t.Error("a longText field refuses a line")
		}
	})
	if v, _ := a2ui.Lookup(c.Of(owner).Data, notes); v.S != long+"\n" {
		t.Errorf("the copy holds %d bytes, want %d", len(v.S), len(long)+1)
	}
	short := New(owner)
	short.Edit(notes, func(e *secret.Entry) {})
	if v, _ := a2ui.Lookup(short.Of(owner).Data, notes); v.S != "" {
		t.Errorf("a field of one line starts with %d bytes of a long value", len(v.S))
	}
}

// ui.md §5.6, §7: when a field of one line becomes a longText field, its
// text moves to the longer buffer, and the old bytes are zeroed.
func TestAFieldThatBecomesLongTextKeepsItsTextAndZeroesTheOldBytes(t *testing.T) {
	owner := login(t)
	c, old := typed(t, owner, "abc")
	c.EditLong(password, func(e *secret.Entry) {
		if !e.Long() {
			t.Error("the text is not a longText field's")
		}
		e.Insert("\ndef")
	})
	if old.S != "\x00\x00\x00" {
		t.Errorf("the old text is %q, want it zeroed", old.S)
	}
	if v, _ := a2ui.Lookup(c.Of(owner).Data, password); v.S != "abc\ndef" {
		t.Errorf("the copy holds %q", v.S)
	}
}

// manyPaths are n different paths.
func manyPaths(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "/" + strconv.Itoa(i)
	}
	return out
}
