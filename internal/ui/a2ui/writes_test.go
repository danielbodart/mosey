package a2ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

func pointer(t testing.TB, p string) Pointer {
	t.Helper()
	q, err := ParsePointer(p)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// writeAt is s after the owner's updateDataModel of v at p, as proto
// applies it.
func writeAt(t testing.TB, s *Surface, p string, v Value) *Surface {
	t.Helper()
	n, err := s.Apply(&Message{Kind: UpdateDataModel, SurfaceID: "s", Path: pointer(t, p), Value: v})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// field is a TextField that binds path.
func field(id, path string) string {
	return `{"id":"` + id + `","component":"TextField","label":"x","value":{"@path":"` + path + `"}}`
}

// ui.md §7: a write of the value that is there already changes no data,
// and the count still goes up, so the diff carries it.
func TestAWriteOfTheSameValueGoesInTheDiff(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"password":""}`, field("root", "/password")))
	s1 := writeAt(t, s, "/password", StringValue(""))
	s2 := writeAt(t, s1, "/password", StringValue(""))
	if !s2.Data.Equal(s.Data) {
		t.Fatal("the data changed")
	}
	if !s2.Writes.Since(pointer(t, "/password"), s1.Writes.Last()) {
		t.Fatalf("the second write is not after the first: %v, %v", s1.Writes, s2.Writes)
	}
	from, to := surfacesOf(t, s1), surfacesOf(t, s2)
	d := roundTrip(t, from, to)
	if got := recordKinds(t, d); !slices.Equal(got, []byte{recWrites}) {
		t.Fatalf("records %x, want one writes record", got)
	}
}

// ui.md §7: Since sees a write at the path and at each parent of it, the
// whole data model too, and not one at a child, a sibling or before.
func TestSinceSeesAWriteAtThePathOrAParentAfterTheEdit(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"a":{"b":{"x":1},"c":"y"}}`, field("root", "/a/b")))
	s = writeAt(t, s, "/a/b", ObjectOf(M("x", NumberValue(1))))
	edit := s.Writes.Last()
	for _, c := range []struct {
		path string
		want bool
	}{
		{"/a/b", true}, {"/a", true}, {"/", true}, {"", true},
		{"/a/c", false}, {"/a/b/x", false}, {"/z", false},
	} {
		n := writeAt(t, s, c.path, ObjectOf())
		if got := n.Writes.Since(pointer(t, "/a/b"), edit); got != c.want {
			t.Errorf("a write at %q: Since is %v, want %v", c.path, got, c.want)
		}
	}
	if s.Writes.Since(pointer(t, "/a/b"), edit) {
		t.Error("a write before the edit is after it")
	}
}

// ui.md §4.1: a delete is a write, and its count stays while the path is
// gone [D: Claude, 2026-12-23].
func TestADeleteCountsAsAWriteAndItsCountStays(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"password":"x"}`, field("root", "/password")))
	edit := s.Writes.Last()
	n := writeAt(t, s, "/password", NullValue())
	if _, had := Lookup(n.Data, pointer(t, "/password")); had {
		t.Fatal("the delete left the value")
	}
	if !n.Writes.Since(pointer(t, "/password"), edit) {
		t.Fatalf("a delete is not a write: %v", n.Writes)
	}
}

// ui.md §4.1, §15: with a field at each path, the counts stay within
// MaxWrites, the last write's count is never lost, and a write that the
// bound folds into the whole data model's count is still seen after the
// edit.
func TestTheCountsStayWithinTheBoundAndNoWriteIsLost(t *testing.T) {
	ids := []string{"p"}
	comps := []string{field("p", "/password")}
	for i := range 3 * MaxWrites {
		ids = append(ids, fmt.Sprint("f", i))
		comps = append(comps, field(fmt.Sprint("f", i), fmt.Sprintf("/k%d", i)))
	}
	s := surfaceOf(t, 1, dataLine(`{"password":""}`, append(comps, column("root", ids...))...))
	s = writeAt(t, s, "/password", StringValue(""))
	edit := s.Writes.Last()
	s = writeAt(t, s, "/password", StringValue(""))
	for i := range 3 * MaxWrites {
		s = writeAt(t, s, fmt.Sprintf("/k%d", i), NumberValue(float64(i)))
		if len(s.Writes) > MaxWrites {
			t.Fatalf("%d counts", len(s.Writes))
		}
		if s.Writes.Last() != uint64(i+3) {
			t.Fatalf("the last write is %d, want %d", s.Writes.Last(), i+3)
		}
		if !s.Writes.Since(pointer(t, "/password"), edit) {
			t.Fatalf("after %d more writes, the write at /password is lost: %v", i+1, s.Writes)
		}
	}
	if _, err := NewSurfaces().With(s); err != nil {
		t.Fatalf("the client would refuse a surface at the bound: %v", err)
	}
	// A write at the whole data model leaves one count.
	s = writeAt(t, s, "/", ObjectOf())
	if len(s.Writes) != 1 || len(s.Writes[0].Path) != 0 {
		t.Fatalf("after a write at /, the counts are %v", s.Writes)
	}
}

// ui.md §4.2: a writes record that is not in its one form refuses the
// diff, and changes nothing.
func TestAMalformedWritesRecordRefusesTheDiff(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{}`, text("root")))
	st := surfacesOf(t, s)
	rec := func(entries ...any) []byte {
		b := tlv.AppendUvarint(nil, 1)
		b = tlv.AppendUvarint(b, uint64(len(entries)/2))
		for i := 0; i < len(entries); i += 2 {
			r := tlv.AppendStr(nil, entries[i].(string))
			r = tlv.AppendUvarint(r, entries[i+1].(uint64))
			b = tlv.AppendRecord(b, r)
		}
		return tlv.AppendKindRecord(nil, recWrites, b)
	}
	many := []any{}
	for i := range MaxWrites + 1 {
		many = append(many, fmt.Sprintf("/k%02d", i), uint64(i+1))
	}
	for name, r := range map[string][]byte{
		"a count of 0":                rec("/a", uint64(0)),
		"the empty path":              rec("", uint64(1)),
		"a path that is not one":      rec("a", uint64(1)),
		"a path not in its form":      rec("/~2", uint64(1)),
		"paths out of order":          rec("/b", uint64(1), "/a", uint64(2)),
		"a path twice":                rec("/a", uint64(1), "/a", uint64(2)),
		"more than MaxWrites":         rec(many...),
		"a surface that is not there": tlv.AppendKindRecord(nil, recWrites, append(tlv.AppendUvarint(nil, 9), 0)),
	} {
		t.Run(name, func(t *testing.T) { mustNotChange(t, st, encodeRecords(r), tlv.ErrMalformed) })
	}
	if err := st.Apply(encodeRecords(rec("/", uint64(3), "/a", uint64(4)))); err != nil {
		t.Fatalf("a writes record in its one form: %v", err)
	}
}

// ui.md §15: the longest write counts are 1,621 bytes, so a surface of
// MaxSurface with them still fits the 1,846 bytes that one burst leaves
// free (§4.3).
func TestTheLongestWriteCountsAre1621Bytes(t *testing.T) {
	var w Writes
	for i := range MaxWrites {
		w = append(w, Write{Path: Pointer{fmt.Sprintf("%0*d", MaxPath-1, i)}, N: math.MaxUint64})
	}
	if n := len(appendWriteList(nil, w)); n != 1621 {
		t.Fatalf("the longest write counts are %d bytes, want 1,621", n)
	}
	if MaxSurface+1621 > 18230 {
		t.Fatal("a surface of MaxSurface with its write counts does not fit one burst")
	}
}

// ui.md §4.1: a write that reaches no TextField's path takes no count. A
// busy status area of 20 paths beside a login field, written over and
// over, leaves the counts as they were.
func TestAWriteThatReachesNoFieldTakesNoCount(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p", "t"), field("p", "/password"), text("t")))
	s = writeAt(t, s, "/password", StringValue(""))
	counts := s.Writes
	for round := range 5 {
		for i := range 20 {
			s = writeAt(t, s, fmt.Sprintf("/status/%d", i), NumberValue(float64(round)))
		}
		s = writeAt(t, s, "/status", ObjectOf())
	}
	if !s.Writes.Equal(counts) {
		t.Fatalf("the counts went from %v to %v", counts, s.Writes)
	}
}

// templates is a surface with a List over /users, whose row is a Column
// with a TextField that binds the row's "name", a TextField that binds
// the absolute /search, and a List over the row's "tags" whose row is a
// TextField that binds the tag's "label".
func templates(t *testing.T) *Surface {
	t.Helper()
	return surfaceOf(t, 1, dataLine(`{"users":[{"name":"a","age":1,"tags":[{"label":"x"}]}],"search":"","status":0}`,
		`{"id":"root","component":"List","children":{"componentId":"row","path":"/users"}}`,
		column("row", "name", "search", "tags"),
		field("name", "name"), field("search", "/search"),
		`{"id":"tags","component":"List","children":{"componentId":"tag","path":"tags"}}`,
		field("tag", "label")))
}

// ui.md §4.1 [D: Claude, 2026-12-23]: a TextField in a template reaches
// its path in every row, also in a row that is not there yet. So a write
// counts at a row's field, at the row, at the list and at each parent,
// and not at a row's other member or elsewhere. An absolute path in a
// template is the path itself, and a template in a template's row binds
// the row's list.
func TestAWriteCountsAtAFieldOfAnyTemplateRow(t *testing.T) {
	s := templates(t)
	for p, want := range map[string]bool{
		"/": true, "/users": true, "/users/0": true, "/users/0/name": true, "/users/7/name": true,
		"/users/0/tags": true, "/users/0/tags/3": true, "/users/0/tags/3/label": true, "/search": true,
		"/users/0/age": false, "/users/0/search": false, "/users/0/name/x": false, "/status": false,
		"/users/0/tags/3/x": false, "/name": false, "/label": false,
	} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}

// A field inside any tab of a Tabs reaches its path, also in a tab that
// is not shown, so a write there counts as at any other field (ui.md
// §4.1, §7).
func TestAWriteCountsAtAFieldInsideAnyTab(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"a":"","b":"","status":0}`,
		`{"id":"root","component":"Tabs","tabs":[{"title":"A","child":"fa"},{"title":"B","child":"fb"}]}`,
		field("fa", "/a"), field("fb", "/b")))
	for p, want := range map[string]bool{"/a": true, "/b": true, "/status": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}

// updateComponents is s after the owner's updateComponents of the given
// components.
func updateComponents(t *testing.T, s *Surface, components ...string) *Surface {
	t.Helper()
	m, err := CheckJSONLine(lf([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+
		strings.Join(components, ",")+`]}}`)), Remote)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Apply(m)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// ui.md §4.1 [D: Claude, 2026-12-23]: a write at the path of a field
// that went takes no count, so the edit drops when the field goes. The
// components that take a field's path away count one write at that path:
// a field that goes, a field that binds another path now, and a template
// field that goes, whose count is at its list. Components that keep each
// field's path count none.
func TestComponentsThatTakeAFieldsPathAwayCountAWriteThere(t *testing.T) {
	login := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p"), field("p", "/password")))
	edit := login.Writes.Last()
	for name, c := range map[string]struct {
		s     *Surface
		comps []string
		path  string
		want  bool
	}{
		"the field goes":            {login, []string{`{"id":"root","component":"Column","children":[]}`}, "/password", true},
		"the field binds elsewhere": {login, []string{field("p", "/other")}, "/password", true},
		"a field takes its place":   {login, []string{field("p", "/password")}, "/password", false},
		"a text comes":              {login, []string{column("root", "p", "t"), text("t")}, "/password", false},
		"a template field goes":     {templates(t), []string{column("row", "search", "tags")}, "/users/0/name", true},
		"a template keeps it":       {templates(t), []string{column("row", "name", "search", "tags")}, "/users/0/name", false},
	} {
		t.Run(name, func(t *testing.T) {
			n := updateComponents(t, c.s, c.comps...)
			if got := n.Writes.Since(pointer(t, c.path), edit); got != c.want {
				t.Fatalf("Since(%s) is %v, want %v: %v", c.path, got, c.want, n.Writes)
			}
			if d := n.Writes.Last() - c.s.Writes.Last(); d > 1 {
				t.Fatalf("one message counted %d writes", d)
			}
		})
	}
	n := updateComponents(t, templates(t), column("row", "search"))
	if !slices.EqualFunc(n.Writes, Writes{{Path: pointer(t, "/users"), N: 1}}, func(a, b Write) bool { return a.N == b.N && slices.Equal(a.Path, b.Path) }) {
		t.Fatalf("two template fields that go count %v, want one write at their list", n.Writes)
	}
}

// variantField is a TextField that binds path, with that variant.
func variantField(id, path, variant string) string {
	return `{"id":"` + id + `","component":"TextField","label":"x","value":{"@path":"` + path + `"},"variant":"` + variant + `"}`
}

// ui.md §5.6 [D: Claude, 2026-12-26]: an obscured field that becomes a
// field of another variant at the same path counts as a field that
// went, so the user's secret drops and is zeroed, and never shows in
// clear. A field that becomes obscured, or stays so, keeps the edit.
func TestAnObscuredFieldThatIsNoLongerObscuredCountsAsGone(t *testing.T) {
	obscured := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p"), variantField("p", "/password", "obscured")))
	plain := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p"), variantField("p", "/password", "shortText")))
	for name, c := range map[string]struct {
		s    *Surface
		comp string
		want bool
	}{
		"obscured to shortText":     {obscured, variantField("p", "/password", "shortText"), true},
		"obscured to no variant":    {obscured, field("p", "/password"), true},
		"obscured stays obscured":   {obscured, variantField("p", "/password", "obscured"), false},
		"shortText to obscured":     {plain, variantField("p", "/password", "obscured"), false},
		"shortText stays shortText": {plain, field("p", "/password"), false},
	} {
		t.Run(name, func(t *testing.T) {
			edit := c.s.Writes.Last()
			n := updateComponents(t, c.s, c.comp)
			if got := n.Writes.Since(pointer(t, "/password"), edit); got != c.want {
				t.Fatalf("Since(/password) is %v, want %v: %v", got, c.want, n.Writes)
			}
		})
	}
	// A second obscured field at the path keeps the edit obscured.
	two := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p", "q"),
		variantField("p", "/password", "obscured"), variantField("q", "/password", "obscured")))
	edit := two.Writes.Last()
	n := updateComponents(t, two, variantField("p", "/password", "shortText"))
	if !n.Writes.Since(pointer(t, "/password"), edit) {
		t.Fatalf("the field that is no longer obscured kept the edit: %v", n.Writes)
	}
}

// A path that showed the text in clear already, beside an obscured
// field, keeps the edit when the components change around it: the owner
// chose that before the user typed.
func TestAPathThatWasNotAllObscuredKeepsItsEdit(t *testing.T) {
	mixed := surfaceOf(t, 1, dataLine(`{"password":""}`, column("root", "p", "q"),
		variantField("p", "/password", "obscured"), field("q", "/password")))
	edit := mixed.Writes.Last()
	n := updateComponents(t, mixed, column("root", "p", "q", "t"), text("t"))
	if n.Writes.Since(pointer(t, "/password"), edit) {
		t.Fatalf("a new text dropped the edit: %v", n.Writes)
	}
}
