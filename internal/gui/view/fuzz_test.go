package view

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// FuzzBuild holds Build to its invariants on any surface that the checks
// of ui.md §5.3 and §4.4 accept: the lines of a createSurface and its
// updates, as an owner sends them. Every surface from the wire is such a
// surface (FuzzDecode in ui/a2ui holds each readable one to the JSON
// checks), so this reaches what a hostile owner can make the renderer
// read. Build never panics, makes at most MaxNodes nodes, says that the
// tree is whole only when it stopped nowhere, gives each node a key of
// its own, keeps every weight in its bounds, shows no Terminal or
// Surfaces in a remote surface, gives each action the surface's seq and
// an object as its context, does the same each time, and never changes
// the surface. KeyAction does the same for each mosey_keys binding.
func FuzzBuild(f *testing.F) {
	f.Add([]byte(createLine(hostsList, `{"hosts":[{"name":"localhost"},{"name":"dan-mac"}]}`)))
	f.Add([]byte(createLine(`{"id":"root","component":"List","children":{"componentId":"inner","path":"/r"}},`+
		`{"id":"inner","component":"Column","children":{"componentId":"cell","path":"/r"}},`+
		`{"id":"cell","component":"Text","text":{"@path":"/r/0"}}`, `{"r":[1,2,3]}`)))
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["a"],"justify":"spaceBetween"},{"id":"a","component":"Text","text":"a","weight":{"@path":"/w"}}`, `{"w":2}`) +
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/w","value":-1}}` + "\n"))
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["t"]},{"id":"t","component":"Terminal"}`, "")))
	f.Add([]byte(strings.Replace(createLine(hostsList, `{"sel":{"a":[1]}}`), `"components"`,
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+R":{"event":{"name":"refresh","context":{"s":{"@path":"/sel"}}}}}}},"components"`, 1)))
	f.Fuzz(func(t *testing.T, in []byte) {
		for _, scope := range []a2ui.Scope{a2ui.Remote, a2ui.Local} {
			s := surfaceFrom(in, scope)
			if s == nil {
				continue
			}
			// A second surface from the same lines shares no memory with
			// s, so a change that Build makes anywhere in s shows.
			before := surfaceFrom(in, scope)
			local := scope == a2ui.Local
			root, full := Build(s, local)
			if !s.Equal(before) {
				t.Fatal("Build changed the surface")
			}
			again, full2 := Build(s, local)
			if full != full2 || !reflect.DeepEqual(root, again) {
				t.Fatal("two builds of one surface differ")
			}
			n, keys := 0, map[uint64]bool{}
			var walk func(*Node)
			walk = func(x *Node) {
				n++
				if keys[x.Key] {
					t.Fatalf("two nodes share the key %x", x.Key)
				}
				keys[x.Key] = true
				if x.Weight < 0 || x.Weight > MaxWeight || x.Weight != x.Weight {
					t.Fatalf("weight %v", x.Weight)
				}
				if !local && (x.Type == "Terminal" || x.Type == "Surfaces") {
					t.Fatalf("a remote surface shows a %s", x.Type)
				}
				if x.Type == "Button" && (x.Action.Seq != s.Seq || x.Action.Context.Kind != a2ui.Object) {
					t.Fatalf("action %+v", x.Action)
				}
				for _, c := range x.Children {
					walk(c)
				}
			}
			if root != nil {
				walk(root)
			}
			if n > MaxNodes || !full && n != MaxNodes {
				t.Fatalf("%d nodes, full=%v", n, full)
			}
			for _, k := range s.Keys {
				a := KeyAction(s, k.Action)
				if a.Seq != s.Seq || a.Name != k.Action.Name || a.Source != KeySource || a.Context.Kind != a2ui.Object {
					t.Fatalf("the key %s gives %+v", k.Key, a)
				}
			}
			if !s.Equal(before) {
				t.Fatal("KeyAction changed the surface")
			}
		}
	})
}

// surfaceFrom is the surface that the lines in make, or nil when the
// first line is not an accepted createSurface. A later line that is
// refused leaves the surface as it was, as proto does.
func surfaceFrom(in []byte, scope a2ui.Scope) *a2ui.Surface {
	var s *a2ui.Surface
	for line := range bytes.Lines(in) {
		m, err := a2ui.CheckJSONLine(line, scope)
		if err != nil {
			if s == nil {
				return nil
			}
			continue
		}
		if s == nil {
			if m.Kind != a2ui.CreateSurface {
				return nil
			}
			if s, err = a2ui.NewSurface(3, m); err != nil {
				return nil
			}
			continue
		}
		if next, err := s.Apply(m); err == nil && next.Size() <= a2ui.MaxSurface {
			s = next
		}
	}
	return s
}
