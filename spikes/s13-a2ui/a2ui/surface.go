package a2ui

import (
	"fmt"
	"maps"
	"slices"
)

// Surface is the renderer's state of one A2UI surface: its components by
// id and its data model.
type Surface struct {
	ID      string
	Catalog string
	Slot    string
	Comps   map[string]Component
	Data    Value // an object
}

// Surfaces is every surface one agent has made: the state a peer keeps a
// copy of. It is what spike S13 syncs over SSP (FINDINGS §5).
type Surfaces struct {
	S map[string]*Surface
}

// NewSurfaces is an empty set.
func NewSurfaces() *Surfaces { return &Surfaces{S: map[string]*Surface{}} }

// Clone is a deep copy. Components are values whose slices are never
// changed in place, so they are shared.
func (s *Surfaces) Clone() *Surfaces {
	c := NewSurfaces()
	for id, x := range s.S {
		y := *x
		y.Comps = maps.Clone(x.Comps)
		y.Data = x.Data.Clone()
		c.S[id] = &y
	}
	return c
}

// Apply applies one message. A message that fails changes nothing: it is
// checked in full, and the change is made on copies that replace the old
// ones only at the end.
func (s *Surfaces) Apply(m *Message) error {
	return s.ApplyAll([]Message{*m})
}

// ApplyAll applies a batch, all or nothing.
func (s *Surfaces) ApplyAll(ms []Message) error {
	if len(ms) > MaxBatch {
		return fmt.Errorf("a batch of %d messages", len(ms))
	}
	for i := range ms {
		if err := ms[i].Check(); err != nil {
			return err
		}
	}
	// Only the surfaces the batch names are copied.
	work := map[string]*Surface{}
	get := func(id string) *Surface {
		if x, ok := work[id]; ok {
			return x
		}
		x := s.S[id]
		if x != nil {
			y := *x
			y.Comps = maps.Clone(x.Comps)
			x = &y
		}
		work[id] = x
		return x
	}
	for i := range ms {
		m := &ms[i]
		x := get(m.Surface)
		switch m.Kind {
		case MCreateSurface:
			// A2UI v1.0: creating a surface that exists is an error.
			if x != nil {
				return fmt.Errorf("surface %q exists", m.Surface)
			}
			x = &Surface{ID: m.Surface, Catalog: m.Catalog, Slot: m.Slot, Comps: map[string]Component{}, Data: ObjV()}
			if m.Data != nil {
				x.Data = m.Data.Clone()
			}
			work[m.Surface] = x
			if err := x.put(m.Components); err != nil {
				return err
			}
		case MUpdateComponents:
			if x == nil {
				return fmt.Errorf("no surface %q", m.Surface)
			}
			if err := x.put(m.Components); err != nil {
				return err
			}
		case MRemoveComponents:
			if x == nil {
				return fmt.Errorf("no surface %q", m.Surface)
			}
			for _, id := range m.IDs {
				if _, ok := x.Comps[id]; !ok {
					return fmt.Errorf("no component %q", id)
				}
				delete(x.Comps, id)
			}
		case MUpdateDataModel:
			if x == nil {
				return fmt.Errorf("no surface %q", m.Surface)
			}
			p, _ := ParsePointer(m.Path)
			d, err := x.Data.Set(p, m.Value)
			if err != nil {
				return err
			}
			if err := d.check(0, false); err != nil {
				return err
			}
			x.Data = d
		case MDeleteSurface:
			if x == nil {
				return fmt.Errorf("no surface %q", m.Surface)
			}
			work[m.Surface] = nil
		case MAction:
			return fmt.Errorf("an action is not for the renderer")
		}
	}
	n := len(s.S)
	for id, x := range work {
		_, had := s.S[id]
		if x == nil && had {
			n--
		} else if x != nil && !had {
			n++
		}
	}
	if n > MaxSurfaces {
		return fmt.Errorf("%d surfaces", n)
	}
	for id, x := range work {
		if x == nil {
			delete(s.S, id)
		} else {
			s.S[id] = x
		}
	}
	return nil
}

func (x *Surface) put(cs []Component) error {
	for _, c := range cs {
		x.Comps[c.ID] = c
	}
	if len(x.Comps) > MaxComponents {
		return fmt.Errorf("%d components on %q", len(x.Comps), x.ID)
	}
	return nil
}

// Equal is whether two sets hold the same surfaces.
func (s *Surfaces) Equal(o *Surfaces) bool {
	if len(s.S) != len(o.S) {
		return false
	}
	for id, x := range s.S {
		y, ok := o.S[id]
		if !ok || x.Catalog != y.Catalog || x.Slot != y.Slot || !x.Data.Equal(y.Data) || len(x.Comps) != len(y.Comps) {
			return false
		}
		for cid, c := range x.Comps {
			d, ok := y.Comps[cid]
			if !ok || !CompEqual(c, d) {
				return false
			}
		}
	}
	return true
}

// Messages is the batch that turns from into s: the diff, as A2UI
// messages (FINDINGS §5). It is deterministic: surfaces and components in
// id order, data paths in key order.
func (s *Surfaces) Messages(from *Surfaces) []Message {
	var out []Message
	for _, id := range slices.Sorted(maps.Keys(from.S)) {
		if _, ok := s.S[id]; !ok {
			out = append(out, Message{Kind: MDeleteSurface, Surface: id})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.S)) {
		x := s.S[id]
		y, ok := from.S[id]
		if ok && (y.Catalog != x.Catalog || y.Slot != x.Slot) {
			out = append(out, Message{Kind: MDeleteSurface, Surface: id})
			ok = false
		}
		if !ok {
			d := x.Data.Clone()
			out = append(out, Message{Kind: MCreateSurface, Surface: id, Catalog: x.Catalog, Slot: x.Slot,
				Components: sortedComps(x.Comps, nil), Data: &d})
			continue
		}
		if cs := sortedComps(x.Comps, y.Comps); len(cs) > 0 {
			out = append(out, Message{Kind: MUpdateComponents, Surface: id, Components: cs})
		}
		var gone []string
		for _, cid := range slices.Sorted(maps.Keys(y.Comps)) {
			if _, ok := x.Comps[cid]; !ok {
				gone = append(gone, cid)
			}
		}
		if len(gone) > 0 {
			out = append(out, Message{Kind: MRemoveComponents, Surface: id, IDs: gone})
		}
		var data []Message
		diffData(id, nil, y.Data, x.Data, &data)
		if len(data) > maxDataMsgs {
			// Many small changes cost more than the whole model.
			data = []Message{{Kind: MUpdateDataModel, Surface: id, Path: "/", Value: x.Data.Clone()}}
		}
		out = append(out, data...)
	}
	return out
}

// maxDataMsgs is the most updateDataModel messages a diff sends for one
// surface before it sends the whole model instead [D].
const maxDataMsgs = 16

// sortedComps is the components of to that are not equal in from.
func sortedComps(to, from map[string]Component) []Component {
	var cs []Component
	for _, id := range slices.Sorted(maps.Keys(to)) {
		if f, ok := from[id]; !ok || !CompEqual(f, to[id]) {
			cs = append(cs, to[id])
		}
	}
	return cs
}

// diffData emits the updateDataModel messages that turn a into b at p:
// recursing into objects and into arrays of the same length, replacing
// the rest, deleting what went.
func diffData(surface string, p Pointer, a, b Value, out *[]Message) {
	if a.Equal(b) {
		return
	}
	set := func(v Value) {
		*out = append(*out, Message{Kind: MUpdateDataModel, Surface: surface, Path: p.String(), Value: v.Clone()})
	}
	switch {
	case a.Kind == Obj && b.Kind == Obj:
		for _, f := range a.O {
			if _, ok := b.Get(f.K); !ok {
				*out = append(*out, Message{Kind: MUpdateDataModel, Surface: surface, Path: append(slices.Clone(p), f.K).String(), Value: NullV()})
			}
		}
		for _, f := range b.O {
			old, _ := a.Get(f.K)
			diffData(surface, append(slices.Clone(p), f.K), old, f.V, out)
		}
	case a.Kind == Arr && b.Kind == Arr && len(a.A) == len(b.A):
		for i := range b.A {
			diffData(surface, append(slices.Clone(p), fmt.Sprint(i)), a.A[i], b.A[i], out)
		}
	default:
		set(b)
	}
}

// CompEqual is deep equality of components.
func CompEqual(a, b Component) bool {
	return a.ID == b.ID && a.Type == b.Type && slices.EqualFunc(a.Props, b.Props, propEqual)
}

func propEqual(a, b Prop) bool {
	return a.Name == b.Name && dynEqual(a.Dyn, b.Dyn) && a.Enum == b.Enum && a.Child == b.Child &&
		slices.Equal(a.Children.IDs, b.Children.IDs) && a.Children.Template == b.Children.Template &&
		a.Children.Comp == b.Children.Comp && a.Children.Path == b.Children.Path &&
		a.Action.Event == b.Action.Event && argsEqual(a.Action.Context, b.Action.Context) && callEqual(a.Action.Call, b.Action.Call)
}

func dynEqual(a, b Dyn) bool {
	return a.Kind == b.Kind && a.Lit.Equal(b.Lit) && a.Path == b.Path && callEqual(a.Call, b.Call)
}

func callEqual(a, b *Call) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Fn == b.Fn && argsEqual(a.Args, b.Args)
}

func argsEqual(a, b []Arg) bool {
	return slices.EqualFunc(a, b, func(x, y Arg) bool { return x.K == y.K && dynEqual(x.V, y.V) })
}

// MsgEqual is deep equality of messages.
func MsgEqual(a, b Message) bool {
	dataEq := (a.Data == nil) == (b.Data == nil) && (a.Data == nil || a.Data.Equal(*b.Data))
	return a.Kind == b.Kind && a.Surface == b.Surface && a.Catalog == b.Catalog && a.Slot == b.Slot &&
		slices.EqualFunc(a.Components, b.Components, CompEqual) && dataEq && a.Path == b.Path &&
		a.Value.Equal(b.Value) && slices.Equal(a.IDs, b.IDs) && a.Name == b.Name && a.Source == b.Source &&
		Value{Kind: Obj, O: a.Context}.Equal(Value{Kind: Obj, O: b.Context})
}
