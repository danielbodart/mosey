package layout

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// FuzzParse holds the layout file's parser (ui.md §11, §16) to these
// invariants. A refused file gives no layout; Parse keeps no state, so
// nothing else can change. An accepted file gives a layout within
// MaxSurface whose one-line JSON reads back to the same layout, and to
// the same bytes on a second round. Its places and terminal agree with a
// reference walk from root, which finds every reachable Terminal and
// Surfaces by a breadth-first search with a parent map, and it finds
// exactly one Terminal. Combined has the
// default place. Placement puts each of a fixed set of surfaces in
// exactly one place or window, in the order of seq. Each action that the
// layout names is a local action, each of its keys routes to it, and a
// surface keeps exactly its bindings of the keys that the layout does
// not use (ui.md §12).
func FuzzParse(f *testing.F) {
	f.Add(Builtin(Separate).AppendJSON(nil))
	f.Add(Builtin(Combined).AppendJSON(nil))
	f.Add([]byte(create("", column("root", "t"), terminal("t")) + update("layout", column("root", "t", "m"), surfaces("m", "machines"))))
	f.Add([]byte(create(`"mosey_mode":"combined"`, row("root", "t", "d", "m"), terminal("t"), surfaces("d", ""), surfaces("m", "machines"))))
	f.Add([]byte(create("", `{"id":"root","component":"List","children":{"componentId":"t","path":"/rows"}}`, terminal("t"))))
	f.Add([]byte(create("", row("root", "a", "b"), surfaces("a", "x"), surfaces("b", "x"))))
	f.Add([]byte(create(`"mosey_label":"l","mosey_group":"g","mosey_keys":{"Ctrl+Shift+N":{"event":{"name":"newWindow"}}}`, terminal("root")) +
		`{"version":"1.0","updateDataModel":{"surfaceId":"layout","path":"/rows","value":[1,2]}}` + "\n"))
	f.Add([]byte(create(`"mosey_keys":{"Ctrl+Tab":{"event":{"name":"focusNext"}},"Ctrl+R":{"event":{"name":"refresh"}}}`, terminal("root"))))
	f.Add([]byte(create(`"mosey_keys":{"Ctrl+Tab":{"event":{"name":"focusNext"}},"Alt+F4":{"event":{"name":"copy"}}}`, column("root", "t", "b"), terminal("t"),
		`{"id":"b","component":"Button","child":"l","action":{"event":{"name":"paste"}}}`, `{"id":"l","component":"Text","text":"p"}`)))
	remote := &a2ui.Surface{Seq: 9, Keys: []a2ui.KeyBinding{
		{Key: "Alt+F4", Action: a2ui.Action{Name: "a"}}, {Key: "Ctrl+R", Action: a2ui.Action{Name: "r"}},
		{Key: "Ctrl+Shift+N", Action: a2ui.Action{Name: "n"}}, {Key: "Ctrl+Tab", Action: a2ui.Action{Name: "t"}},
	}}
	set := []*a2ui.Surface{surface(5, "machines"), surface(1, ""), surface(3, "sessions"), surface(2, "x"), surface(4, "machines")}
	f.Fuzz(func(t *testing.T, file []byte) {
		in := bytes.Clone(file)
		l, err := Parse(bytes.NewReader(file))
		if !bytes.Equal(in, file) {
			t.Fatal("Parse changed its input")
		}
		if err != nil {
			if l != nil {
				t.Fatal("a refused file gave a layout")
			}
			return
		}
		if size := l.Surface.Size(); size > a2ui.MaxSurface {
			t.Fatalf("a layout of %d bytes", size)
		}
		b := l.AppendJSON(nil)
		l2, err := Parse(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("the JSON of an accepted layout is refused: %v\n%s\n%s", err, file, b)
		}
		if !equalLayouts(l, l2) {
			t.Fatalf("the JSON of an accepted layout reads as another layout\n%s\n%s", file, b)
		}
		if b2 := l2.AppendJSON(nil); !bytes.Equal(b, b2) {
			t.Fatalf("the JSON changed on a second round\n%s\n%s", b, b2)
		}
		places, terminals := reachable(l.Surface)
		if len(places) != len(l.places) {
			t.Fatalf("the reference finds %d places, the layout %d", len(places), len(l.places))
		}
		for g, id := range places {
			if l.places[g] != id {
				t.Fatalf("group %q: the reference finds %q, the layout %q", g, id, l.places[g])
			}
		}
		if len(terminals) != 1 || terminals[0] != l.terminal {
			t.Fatalf("the reference finds terminals %q, the layout %q", terminals, l.terminal)
		}
		if _, ok := l.places[""]; l.Mode == Combined && !ok {
			t.Fatal("combined with no default place")
		}
		for _, k := range l.Surface.Keys {
			if !IsLocalAction(k.Action.Name) {
				t.Fatalf("%s binds %q, not a local action", k.Key, k.Action.Name)
			}
			if !Reachable(k.Key) {
				t.Fatalf("%s is accepted, but no press gives it", k.Key)
			}
			if d, a := l.Route(k.Key, remote, true, false); d != ToLocal || a.Name != k.Action.Name {
				t.Fatalf("%s routes to %v %q, not to its local action %q", k.Key, d, a.Name, k.Action.Name)
			}
		}
		keep, dropped := l.SurfaceKeys(remote)
		if len(keep)+len(dropped) != len(remote.Keys) {
			t.Fatalf("the surface's %d keys became %d kept and %d dropped", len(remote.Keys), len(keep), len(dropped))
		}
		for _, k := range remote.Keys {
			_, used := l.LocalKey(k.Key)
			d, a := l.Route(k.Key, remote, false, false)
			if used != slices.Contains(dropped, k.Key) || used == (d == ToSurface) || !used && a.Name != k.Action.Name {
				t.Fatalf("%s: used by the layout %v, dropped %q, routes to %v", k.Key, used, dropped, d)
			}
		}
		p := l.Place(slices.Values(set))
		var placed []*a2ui.Surface
		for id, ss := range p.Places {
			if !slices.IsSortedFunc(ss, bySeq) {
				t.Fatalf("place %q is not in the order of seq", id)
			}
			placed = append(placed, ss...)
		}
		if !slices.IsSortedFunc(p.Windows, bySeq) {
			t.Fatal("the windows are not in the order of seq")
		}
		if l.Mode == Combined && len(p.Windows) > 0 {
			t.Fatal("combined gave a window of its own")
		}
		placed = append(placed, p.Windows...)
		slices.SortFunc(placed, bySeq)
		if !slices.Equal(placed, slices.SortedFunc(slices.Values(set), bySeq)) {
			t.Fatalf("placement lost or doubled a surface: %v", seqs(placed))
		}
	})
}

func bySeq(a, b *a2ui.Surface) int {
	switch {
	case a.Seq < b.Seq:
		return -1
	case a.Seq > b.Seq:
		return 1
	}
	return 0
}

// reachable is the reference walk: a breadth-first search from root, by
// the catalog's child properties, with each component's parent kept. A
// Surfaces or a Terminal counts when only Rows and Columns are above it;
// an accepted layout has no other.
func reachable(s *a2ui.Surface) (map[string]string, []string) {
	places := map[string]string{}
	var terminals []string
	root, ok := s.Components["root"]
	if !ok {
		return places, nil
	}
	parent := map[string]string{}
	queue := []*a2ui.Component{root}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		for _, p := range c.Props {
			pd, _ := c.Def().PropByIndex(p.Index)
			var kids []string
			switch pd.Kind {
			case a2ui.KChild:
				kids = []string{p.Text}
			case a2ui.KChildren:
				kids = p.Children.IDs
				if p.Children.Template != nil {
					kids = []string{p.Children.Template.Component}
				}
			}
			for _, k := range kids {
				parent[k] = c.ID
				queue = append(queue, s.Components[k])
			}
		}
		if !c.Def().LocalOnly {
			continue
		}
		for id := parent[c.ID]; id != ""; id = parent[id] {
			if n := s.Components[id].Def().Name; n != "Row" && n != "Column" {
				panic("an accepted layout has a local-only component under a " + n)
			}
		}
		if c.Def().Name == "Terminal" {
			terminals = append(terminals, c.ID)
		} else {
			p, _ := c.Prop(1)
			places[p.Text] = c.ID
		}
	}
	return places, terminals
}

// FuzzAppID holds a surface window's app_id (ui.md §11) to these
// invariants, for any group that a remote owner can send: it is
// "mosey." and 1..MaxGroup bytes of a-z, 0-9, '.', '_' and '-'; it is
// the group's first MaxGroup safe bytes in their order; and a group
// with no safe byte gives "mosey.surface".
func FuzzAppID(f *testing.F) {
	for _, g := range []string{"", "machines", "approvals-2", "MOSEY", "a b\x00\xff", "x_y.z"} {
		f.Add(g)
	}
	safe := func(c byte) bool {
		return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '.' || c == '_' || c == '-'
	}
	f.Fuzz(func(t *testing.T, g string) {
		id := AppID(g)
		rest, ok := strings.CutPrefix(id, "mosey.")
		if !ok || len(rest) == 0 || len(rest) > a2ui.MaxGroup {
			t.Fatalf("AppID(%q) = %q", g, id)
		}
		var kept []byte
		for i := 0; i < len(g); i++ {
			if safe(g[i]) {
				kept = append(kept, g[i])
			}
		}
		want := "surface"
		if len(kept) > 0 {
			want = string(kept[:min(len(kept), a2ui.MaxGroup)])
		}
		if rest != want {
			t.Fatalf("AppID(%q) = %q, want mosey.%s", g, id, want)
		}
	})
}
