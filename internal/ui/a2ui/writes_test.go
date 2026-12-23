package a2ui

import (
	"fmt"
	"math"
	"slices"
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

// ui.md §7: a write of the value that is there already changes no data,
// and the count still goes up, so the diff carries it.
func TestAWriteOfTheSameValueGoesInTheDiff(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"password":""}`, text("root")))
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
	s := surfaceOf(t, 1, dataLine(`{"a":{"b":{"x":1},"c":"y"}}`, text("root")))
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
	s := surfaceOf(t, 1, dataLine(`{"password":"x"}`, text("root")))
	edit := s.Writes.Last()
	n := writeAt(t, s, "/password", NullValue())
	if _, had := Lookup(n.Data, pointer(t, "/password")); had {
		t.Fatal("the delete left the value")
	}
	if !n.Writes.Since(pointer(t, "/password"), edit) {
		t.Fatalf("a delete is not a write: %v", n.Writes)
	}
}

// ui.md §4.1, §15: the counts stay within MaxWrites, the last write's
// count is never lost, and a write that the bound folds into the whole
// data model's count is still seen after the edit.
func TestTheCountsStayWithinTheBoundAndNoWriteIsLost(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"password":""}`, text("root")))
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
