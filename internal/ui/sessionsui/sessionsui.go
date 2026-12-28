package sessionsui

import (
	"errors"
	"fmt"
	"maps"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

const (
	// Group is the sessions list's group (ui.md §7.1, §11).
	Group = "sessions"
	// Label is the sessions list's label.
	Label = "sessions"
	// Attach is the action of a press on a session. Its context holds
	// the session's name as "session" (ui.md §10: a row binds its value,
	// never its position).
	Attach = "attach"
	// New is the action of the list's fixed "New session" row, with no
	// context.
	New = "new"
	// NewLabel is the text of the fixed row.
	NewLabel = "New session"
)

// states are the words of a session's state (server.md §3.3, the
// spawner's records): ipc.SessionState's names.
var states = map[string]bool{"new": true, "attached": true, "detached": true}

// Message is the sessions list's createSurface with no rows, as a Go
// value [D: Dan, 2026-12-13: no JSON in proto for its own surface]: a
// Column of the fixed "New session" row over a List over /sessions, each
// row a Button whose label is the session's name and its state as a
// chip (ui.md §7.1). NewSurface holds it to the catalog's tree rules.
// The default of align is stretch (B32), so the Column and the List set
// start and the Row center: the alignments of before B32, which keep the
// look.
func Message() *a2ui.Message {
	bound := func(path string) a2ui.Dyn { return a2ui.Dyn{Bound: true, Path: path} }
	comp := func(id, typ string, props ...a2ui.Prop) a2ui.Component {
		def, _ := a2ui.LookupComponent(typ)
		return a2ui.Component{ID: id, Type: def.Code, Props: props}
	}
	idx := func(typ, prop string) uint8 {
		def, _ := a2ui.LookupComponent(typ)
		p, _ := def.Prop(prop)
		return p.Index
	}
	return &a2ui.Message{
		Kind:  a2ui.CreateSurface,
		Group: Group,
		Label: Label,
		Data:  a2ui.ObjectOf(a2ui.M("sessions", a2ui.ArrayOf())),
		Components: []a2ui.Component{
			comp("root", "Column",
				a2ui.Prop{Index: idx("Column", "children"), Children: a2ui.Children{IDs: []string{"new", "list"}}},
				a2ui.Prop{Index: idx("Column", "align"), Text: "start"}),
			comp("new", "Button",
				a2ui.Prop{Index: idx("Button", "child"), Text: "newLabel"},
				a2ui.Prop{Index: idx("Button", "action"), Action: a2ui.Action{Name: New}},
				a2ui.Prop{Index: idx("Button", "variant"), Text: "borderless"}),
			comp("newLabel", "Text", a2ui.Prop{Index: idx("Text", "text"), Dyn: a2ui.Dyn{Lit: a2ui.StringValue(NewLabel)}}),
			// The list takes what the fixed row leaves, and scrolls.
			comp("list", "List",
				a2ui.Prop{Index: idx("List", "children"), Children: a2ui.Children{Template: &a2ui.Template{Component: "row", Path: "/sessions"}}},
				a2ui.Prop{Index: idx("List", "weight"), Dyn: a2ui.Dyn{Lit: a2ui.NumberValue(1)}},
				a2ui.Prop{Index: idx("List", "align"), Text: "start"}),
			comp("row", "Button",
				a2ui.Prop{Index: idx("Button", "child"), Text: "label"},
				a2ui.Prop{Index: idx("Button", "action"), Action: a2ui.Action{Name: Attach,
					Context: []a2ui.ContextEntry{{Key: "session", Value: bound("name")}}}},
				a2ui.Prop{Index: idx("Button", "variant"), Text: "borderless"}),
			comp("label", "Row",
				a2ui.Prop{Index: idx("Row", "children"), Children: a2ui.Children{IDs: []string{"name", "state"}}},
				a2ui.Prop{Index: idx("Row", "justify"), Text: "spaceBetween"},
				a2ui.Prop{Index: idx("Row", "align"), Text: "center"}),
			comp("name", "Text", a2ui.Prop{Index: idx("Text", "text"), Dyn: bound("label")}),
			comp("state", "Text",
				a2ui.Prop{Index: idx("Text", "text"), Dyn: bound("state")},
				a2ui.Prop{Index: idx("Text", "variant"), Text: "chip"}),
		},
	}
}

// Row is the row of the session name in the state: its name, which the
// action binds, its label, the name escaped, which the Text binds, and
// its state. A Text reads Markdown (B12), so a name such as "a._b_"
// would show "b" in italic; escaped, it shows exactly, as the hosts
// list's names do (ui.md §7.1).
func Row(name, state string) a2ui.Value {
	return a2ui.ObjectOf(a2ui.M("name", a2ui.StringValue(name)),
		a2ui.M("label", a2ui.StringValue(markdown.Escape(name))),
		a2ui.M("state", a2ui.StringValue(state)))
}

// Check is the sessions list s as moseygui draws it, or an error when s
// does not have the shape of ui.md §7.1. The shape is Message's group,
// label and components, with no sendDataModel and no frame-off, and a
// data model that is only {"sessions": [...]}, where each row is
// {"name": a session name, "label": the name escaped, "state": a state}
// (Row). A session name passes
// bootstrap.ValidSessionName, and a state is new, attached or detached.
// The result has no mosey_keys: a host cannot bind a key on the list
// (ui.md §7.1) [D: Claude, 2026-12-16]. Check never changes s.
func Check(s *a2ui.Surface) (*a2ui.Surface, error) {
	if s == nil {
		return nil, errors.New("there is no surface")
	}
	if s.Unreadable {
		return nil, errors.New("the surface is unreadable")
	}
	want, err := a2ui.NewSurface(s.Seq, Message())
	if err != nil {
		return nil, fmt.Errorf("making the sessions list's shape: %w", err)
	}
	switch {
	case s.Group != want.Group || s.Label != want.Label:
		return nil, fmt.Errorf("the group %q and the label %q are not the sessions list's", s.Group, s.Label)
	case s.SendDataModel || s.FrameOff:
		return nil, errors.New("the surface asks for sendDataModel or no frame")
	case !maps.EqualFunc(s.Components, want.Components, (*a2ui.Component).Equal):
		return nil, errors.New("the components are not the sessions list's")
	}
	if err := checkData(s.Data); err != nil {
		return nil, err
	}
	c := *s
	c.Keys = nil
	return &c, nil
}

// checkData holds the data model d to {"sessions": [rows]}, each row a
// name, its label and a state (Row). A label that is not the name
// escaped is refused: it could show a name that the action does not
// attach to, or marks.
func checkData(d a2ui.Value) error {
	if d.Kind != a2ui.Object || len(d.O) != 1 || d.O[0].K != "sessions" || d.O[0].V.Kind != a2ui.Array {
		return errors.New(`the data model is not {"sessions": [...]}`)
	}
	for i, r := range d.O[0].V.A {
		if r.Kind != a2ui.Object || len(r.O) != 3 {
			return fmt.Errorf("the row %d is not a name, a label and a state", i)
		}
		var name, label, state string
		var haveName, haveLabel, haveState bool
		for _, m := range r.O {
			if m.V.Kind != a2ui.String {
				return fmt.Errorf("the row %d holds a value that is not a string", i)
			}
			switch m.K {
			case "name":
				name, haveName = m.V.S, true
			case "label":
				label, haveLabel = m.V.S, true
			case "state":
				state, haveState = m.V.S, true
			}
		}
		if !haveName || !haveLabel || !haveState {
			return fmt.Errorf("the row %d is not a name, a label and a state", i)
		}
		if !bootstrap.ValidSessionName(name) {
			return fmt.Errorf("the row %d's name is not a session name", i)
		}
		if label != markdown.Escape(name) {
			return fmt.Errorf("the row %d's label is not its name escaped", i)
		}
		if !states[state] {
			return fmt.Errorf("the row %d's state is not new, attached or detached", i)
		}
	}
	return nil
}
