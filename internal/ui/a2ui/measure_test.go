package a2ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// TestMeasureTheModelFactor measures F of ui.md §15: how much larger the
// decoded Go model of a surface is than its TLV form, on the largest test
// surfaces, each a create record body of MaxSurface bytes. It decodes many
// copies, as the client's Apply does, keeps them, and reads the heap. It
// is a measurement, not a check, so it runs only with
// MOSEY_MEASURE_UI=1; ui.md §15 records its result as [M].
func TestMeasureTheModelFactor(t *testing.T) {
	if os.Getenv("MOSEY_MEASURE_UI") == "" {
		t.Skip("a measurement: run it with MOSEY_MEASURE_UI=1")
	}
	for _, c := range []struct {
		name string
		make func(n int) *Surface
	}{
		{"five long strings", func(n int) *Surface { return padTo(t, n, StringValue(strings.Repeat("x", 3000))) }},
		{"small ints in arrays", func(n int) *Surface { return padTo(t, n, NumberValue(7)) }},
		{"nulls in arrays", func(n int) *Surface { return padTo(t, n, NullValue()) }},
		{"objects of one null member", func(n int) *Surface { return padTo(t, n, ObjectOf(M("k", NullValue()))) }},
		{"512 Text components", func(n int) *Surface { return texts(t) }},
		{"512 CheckBoxes", func(n int) *Surface { return checkBoxes(t) }},
		{"a ChoicePicker, 256 options", func(n int) *Surface { return choices(t) }},
		{"a Tabs, 32 tabs", func(n int) *Surface { return manyTabs(t) }},
		{"two longText values", func(n int) *Surface { return longTexts(t, n) }},
		{"four pictures and five strings", func(n int) *Surface { return pictures(t, n) }},
		// Normal surfaces: the hosts list of the schema test data as it is,
		// and with 40 rows, the size of S14's list (S14 §4.4).
		{"hosts list, 2 rows", func(n int) *Surface { return hostsList(t, 2) }},
		{"hosts list, 40 rows", func(n int) *Surface { return hostsList(t, 40) }},
	} {
		s := c.make(MaxSurface)
		// The TLV form: Size, and the pictures, which Size leaves out.
		size := s.Size() + s.ImageSize()
		diff := encodeRecords(createRecord(s))
		const copies = 200
		kept := make([]*Surfaces, copies)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range kept {
			kept[i] = NewSurfaces()
			if err := kept[i].Apply(diff); err != nil {
				t.Fatal(err)
			}
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		f := float64(after.HeapAlloc-before.HeapAlloc) / float64(copies*size)
		t.Logf("%-30s a create record body of %5d bytes; the model is %.1f times as large", c.name, size, f)
		runtime.KeepAlive(kept)
	}
}

// hostsList is the hosts surface of testdata/schema/accept.jsonl, line 1,
// with rows hosts in its data model, each a name of 12 letters.
func hostsList(t *testing.T, rows int) *Surface {
	t.Helper()
	b, err := os.ReadFile("testdata/schema/accept.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.SplitN(b, []byte("\n"), 2)[0], &line); err != nil {
		t.Fatal(err)
	}
	hosts := make([]any, rows)
	for i := range hosts {
		hosts[i] = map[string]any{"name": fmt.Sprintf("host-%07d", i)}
	}
	line["createSurface"].(map[string]any)["dataModel"] = map[string]any{"hosts": hosts, "selected": "host-0000000"}
	out, err := json.Marshal(line)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSurface(1, mustCheck(t, string(out), Remote))
	if err != nil {
		t.Fatal(err)
	}
	s.Hops = testHops
	return s
}

// padTo is a surface with no components whose data model holds arrays of
// v, as many as fit in a create record body of n bytes.
func padTo(t *testing.T, n int, v Value) *Surface {
	t.Helper()
	s := &Surface{Seq: 1, Hops: testHops, Components: map[string]*Component{}, Data: ObjectOf()}
	var arrays []Value
	for {
		next := slicesWith(arrays, v)
		s2 := *s
		s2.Data = dataOf(next)
		if s2.Size() > n {
			return s
		}
		arrays, s = next, &s2
	}
}

// slicesWith is arrays with one more v, in a new array once the last has
// MaxItems.
func slicesWith(arrays []Value, v Value) []Value {
	out := make([]Value, len(arrays), len(arrays)+1)
	copy(out, arrays)
	if len(out) == 0 || len(out[len(out)-1].A) == tlv.MaxItems {
		return append(out, ArrayOf(v))
	}
	last := out[len(out)-1]
	out[len(out)-1] = ArrayOf(append(last.A[:len(last.A):len(last.A)], v)...)
	return out
}

func dataOf(arrays []Value) Value {
	var ms []Member
	for i, a := range arrays {
		ms = append(ms, M(fmt.Sprintf("a%02d", i), a))
	}
	return ObjectOf(ms...)
}

// texts is a surface of MaxComponents components: a Column root and Text
// children with short ids and texts.
func texts(t *testing.T) *Surface {
	t.Helper()
	s := &Surface{Seq: 1, Hops: testHops, Components: map[string]*Component{}, Data: ObjectOf()}
	var kids []string
	for i := range MaxComponents - 1 {
		id := fmt.Sprintf("t%d", i)
		kids = append(kids, id)
		s.Components[id] = &Component{ID: id, Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue("x")}}}}
	}
	s.Components["root"] = &Component{ID: "root", Type: 1, Props: []Prop{{Index: 1, Children: Children{IDs: kids}}}}
	if err := s.checkTree(); err != nil {
		t.Fatal(err)
	}
	return s
}

// pictures is a surface of MaxImages pictures of MaxSurfaceImageBytes
// together, with a data model of five strings that makes its Size n.
func pictures(t *testing.T, n int) *Surface {
	t.Helper()
	var ids, comps []string
	for i := range MaxImages {
		id := string(rune('a' + i))
		ids = append(ids, id)
		b := picture(t, "image/png", 1, 1, MaxSurfaceImageBytes/MaxImages)
		b[len(b)-1] = byte(i)
		comps = append(comps, imageOf(id, dataURL("image/png", b)))
	}
	s := filled(t, surfaceOf(t, 1, dataLine(`{}`, append([]string{column("root", ids...)}, comps...)...)), n, 'p')
	s.Hops = testHops
	return s
}

// longTexts is a surface of two longText fields, at /a and /b, whose
// values fill a create record body of n bytes: /a holds MaxLongText
// bytes, and /b the rest (ui.md §7, §15).
func longTexts(t *testing.T, n int) *Surface {
	t.Helper()
	line := dataLine(`{}`, column("root", "a", "b"), longField("a", "/a"), longField("b", "/b"))
	s := surfaceOf(t, 1, line)
	a := StringValue(strings.Repeat("x", tlv.MaxLongText))
	for k := tlv.MaxLongText; k >= 0; k-- {
		x := *s
		x.Data = ObjectOf(M("a", a), M("b", StringValue(strings.Repeat("y", k))))
		if x.Size() <= n {
			return &x
		}
	}
	t.Fatal("no room for /b")
	return nil
}

// choices is a surface with one ChoicePicker of MaxOptions options, each
// with a short label and value, all chosen in a list in the data model
// (§7 of docs/plans/base-catalog-and-themes.md).
func choices(t *testing.T) *Surface {
	t.Helper()
	var opts []Pair
	var chosen []Value
	for i := range MaxOptions {
		v := fmt.Sprintf("%d", i)
		opts = append(opts, Pair{Label: Dyn{Lit: StringValue("o" + v)}, Text: v})
		chosen = append(chosen, StringValue(v))
	}
	s := &Surface{Seq: 1, Hops: testHops, Data: ObjectOf(M("c", ArrayOf(chosen...))), Components: map[string]*Component{
		"root": {ID: "root", Type: 16, Props: []Prop{
			{Index: 1, Pairs: opts},
			{Index: 2, Dyn: Dyn{Bound: true, Path: "/c"}},
			{Index: 4, Text: "multipleSelection"}}},
	}}
	if err := s.checkTree(); err != nil {
		t.Fatal(err)
	}
	return s
}

// manyTabs is a surface with one Tabs of MaxTabs tabs, each with a short
// title and a Text child (§7 of docs/plans/base-catalog-and-themes.md).
func manyTabs(t *testing.T) *Surface {
	t.Helper()
	s := &Surface{Seq: 1, Hops: testHops, Data: ObjectOf(), Components: map[string]*Component{}}
	var tabs []Pair
	for i := range MaxTabs {
		id := fmt.Sprintf("t%d", i)
		tabs = append(tabs, Pair{Label: Dyn{Lit: StringValue("Tab " + id)}, Text: id})
		s.Components[id] = &Component{ID: id, Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue("x")}}}}
	}
	s.Components["root"] = &Component{ID: "root", Type: 12, Props: []Prop{{Index: 1, Pairs: tabs}}}
	if err := s.checkTree(); err != nil {
		t.Fatal(err)
	}
	return s
}

// checkBoxes is a surface of MaxComponents components: a Column root and
// CheckBoxes with short ids and labels, each bound to a path of its own
// (§7 of docs/plans/base-catalog-and-themes.md).
func checkBoxes(t *testing.T) *Surface {
	t.Helper()
	s := &Surface{Seq: 1, Hops: testHops, Components: map[string]*Component{}, Data: ObjectOf()}
	var kids []string
	for i := range MaxComponents - 1 {
		id := fmt.Sprintf("c%d", i)
		kids = append(kids, id)
		s.Components[id] = &Component{ID: id, Type: 15, Props: []Prop{
			{Index: 1, Dyn: Dyn{Lit: StringValue("x")}},
			{Index: 2, Dyn: Dyn{Bound: true, Path: "/" + id}}}}
	}
	s.Components["root"] = &Component{ID: "root", Type: 1, Props: []Prop{{Index: 1, Children: Children{IDs: kids}}}}
	if err := s.checkTree(); err != nil {
		t.Fatal(err)
	}
	return s
}
