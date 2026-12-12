package a2ui

import (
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
	} {
		s := c.make(MaxSurface)
		size := s.Size()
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
		t.Logf("%-28s a create record body of %5d bytes; the model is %.1f times as large", c.name, size, f)
		runtime.KeepAlive(kept)
	}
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
