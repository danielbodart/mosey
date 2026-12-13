package layout

import "github.com/danielbodart/mosey/internal/ui/a2ui"

// builtinID is the surface id of the built-in layouts. An agent that
// writes the built-in layout out as a file (AppendJSON) gets this id.
const builtinID = "layout"

// Builtin is the built-in layout for mode, used when there is no layout
// file (ui.md §11). It is a Go value of the same structure as a file, so
// the binary holds no layout file, and the same rules hold it (a test
// reads its JSON back through Parse).
//
//   - Separate is a template for one window: the session's Terminal. Each
//     surface of a group with no place gets a window of its own (ui.md
//     §11), so the template needs no Surfaces.
//   - Combined is a Row of the Terminal (weight 3) and a Column with one
//     Surfaces of group "" (weight 1), as ui.md §11 gives it.
//
// Each call makes a new value, so no caller can change another's.
func Builtin(mode Mode) *Layout {
	var cs []a2ui.Component
	if mode == Combined {
		cs = []a2ui.Component{
			{ID: "root", Type: code("Row"), Props: []a2ui.Prop{children("Row", "terminal", "side")}},
			{ID: "terminal", Type: code("Terminal"), Props: []a2ui.Prop{weight("Terminal", 3)}},
			{ID: "side", Type: code("Column"), Props: []a2ui.Prop{children("Column", "surfaces"), weight("Column", 1)}},
			{ID: "surfaces", Type: code("Surfaces"), Props: []a2ui.Prop{{Index: propIndex(def("Surfaces"), "group"), Text: ""}}},
		}
	} else {
		cs = []a2ui.Component{{ID: "root", Type: code("Terminal")}}
	}
	m := &a2ui.Message{Kind: a2ui.CreateSurface, SurfaceID: builtinID, Components: cs, Data: a2ui.ObjectOf()}
	if mode == Combined {
		m.Mode = a2ui.ModeCombined
	}
	s, err := a2ui.NewSurface(0, m)
	if err != nil {
		panic("layout: the built-in layout breaks the catalog: " + err.Error())
	}
	l, err := newLayout(builtinID, mode, s)
	if err != nil {
		panic("layout: the built-in layout breaks a layout rule: " + err.Error())
	}
	return l
}

func def(name string) *a2ui.ComponentDef {
	d, ok := a2ui.LookupComponent(name)
	if !ok {
		panic("layout: catalog v1 has no " + name)
	}
	return d
}

func code(name string) uint8 { return def(name).Code }

func children(component string, ids ...string) a2ui.Prop {
	return a2ui.Prop{Index: propIndex(def(component), "children"), Children: a2ui.Children{IDs: ids}}
}

func weight(component string, w float64) a2ui.Prop {
	return a2ui.Prop{Index: propIndex(def(component), "weight"), Dyn: a2ui.Dyn{Lit: a2ui.NumberValue(w)}}
}
