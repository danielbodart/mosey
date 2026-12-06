package a2ui

import (
	"fmt"
	"slices"
	"strings"
)

// DynKind is which form a dynamic property takes (A2UI v1.0
// common_types.json, DynamicValue): a literal, {"@path": ...} or
// {"@call": ...}.
type DynKind uint8

const (
	DLit DynKind = iota
	DPath
	DCall
)

// Dyn is a dynamic value.
type Dyn struct {
	Kind DynKind
	Lit  Value
	Path string // absolute, or relative inside a template
	Call *Call
}

// Call is a catalog function call. Args are sorted by key.
type Call struct {
	Fn   string
	Args []Arg
}

// Arg is one argument of a call, or one context entry of an event.
type Arg struct {
	K string
	V Dyn
}

// Children is A2UI's ChildList: a list of ids, or a template.
type Children struct {
	IDs      []string
	Template bool
	Comp     string // the template's componentId
	Path     string // the data-model list it ranges over
}

// Action is A2UI's Action: an event for the agent, or a local call.
type Action struct {
	Event   string // the event name; "" for a local call
	Context []Arg  // sorted by key
	Call    *Call
}

// Prop is one property. Which field is set follows the catalog's kind.
type Prop struct {
	Name     string
	Dyn      Dyn      // KString, KNumber, KBool
	Enum     string   // KEnum
	Child    string   // KChild
	Children Children // KChildren
	Action   Action   // KAction
}

// Component is one entry of A2UI's adjacency list.
type Component struct {
	ID    string
	Type  string
	Props []Prop // in catalog order
}

// Get is the property named n.
func (c *Component) Get(n string) (*Prop, bool) {
	for i := range c.Props {
		if c.Props[i].Name == n {
			return &c.Props[i], true
		}
	}
	return nil, false
}

// MsgKind is the A2UI message.
type MsgKind uint8

const (
	MCreateSurface MsgKind = iota + 1
	MUpdateComponents
	MUpdateDataModel
	MDeleteSurface
	// MRemoveComponents is mosey's: A2UI v1.0 has no way to remove one
	// component, but a synced state must say when one goes (FINDINGS §5).
	MRemoveComponents
	// MAction is A2UI's renderer-to-agent action.
	MAction
)

// Message is one A2UI message (agent to renderer), or an action.
type Message struct {
	Kind       MsgKind
	Surface    string
	Catalog    string      // create
	Slot       string      // create: metadata.extensions.mosey_slot
	Components []Component // create, update
	Data       *Value      // create: the initial data model
	Path       string      // update data
	Value      Value       // update data; null deletes
	IDs        []string    // remove
	// Action fields (A2UI "action"): name, the source component and the
	// resolved context. Timestamp is left out: SSP orders events.
	Name    string
	Source  string
	Context []Field
}

// validID is a conservative subset of A2UI's UAX #31 rule: ASCII letters,
// digits and "_", not starting with a digit.
func validID(s string) bool {
	if s == "" || len(s) > MaxID || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func checkPath(p string, relOK bool) error {
	if len(p) > MaxPath {
		return fmt.Errorf("path of %d bytes", len(p))
	}
	if strings.HasPrefix(p, "/") || p == "" {
		_, err := ParsePointer(p)
		return err
	}
	if !relOK {
		return fmt.Errorf("relative path %q outside a template", p)
	}
	_, err := ParsePointer("/" + p)
	return err
}

func (d Dyn) check(depth int) error {
	if depth > MaxDepth {
		return fmt.Errorf("calls nested deeper than %d", MaxDepth)
	}
	switch d.Kind {
	case DLit:
		return d.Lit.check(0, false)
	case DPath:
		return checkPath(d.Path, true)
	case DCall:
		if d.Call == nil || FuncCode(d.Call.Fn) == 0 {
			return fmt.Errorf("unknown function")
		}
		return checkArgs(d.Call.Args, depth+1)
	}
	return fmt.Errorf("dynamic kind %d", d.Kind)
}

func checkArgs(as []Arg, depth int) error {
	if len(as) > MaxProps {
		return fmt.Errorf("%d arguments", len(as))
	}
	for i, a := range as {
		if a.K == "" || len(a.K) > MaxID {
			return fmt.Errorf("argument name of %d bytes", len(a.K))
		}
		if i > 0 && as[i-1].K >= a.K {
			return fmt.Errorf("arguments not sorted and unique")
		}
		if err := a.V.check(depth); err != nil {
			return err
		}
	}
	return nil
}

// Check holds a component to the catalog: a known type, known
// properties in catalog order, each of its kind.
func (c *Component) Check() error {
	if !validID(c.ID) {
		return fmt.Errorf("bad component id %q", c.ID)
	}
	def, ok := Lookup(c.Type)
	if !ok {
		return fmt.Errorf("%s: unknown component %q", c.ID, c.Type)
	}
	last := -1
	for _, p := range c.Props {
		i, pd := def.Prop(p.Name)
		if pd == nil {
			return fmt.Errorf("%s: %s has no property %q", c.ID, c.Type, p.Name)
		}
		if i <= last {
			return fmt.Errorf("%s: properties out of catalog order", c.ID)
		}
		last = i
		if err := checkProp(pd, &p); err != nil {
			return fmt.Errorf("%s.%s: %w", c.ID, p.Name, err)
		}
	}
	return nil
}

func checkProp(pd *PropDef, p *Prop) error {
	switch pd.Kind {
	case KString, KNumber, KBool:
		if err := p.Dyn.check(0); err != nil {
			return err
		}
		if p.Dyn.Kind == DLit {
			want := map[PropKind]Kind{KString: Str, KNumber: Num, KBool: Bool}[pd.Kind]
			if p.Dyn.Lit.Kind != want {
				return fmt.Errorf("literal of the wrong type")
			}
		}
	case KEnum:
		if !slices.Contains(pd.Enum, p.Enum) {
			return fmt.Errorf("%q is not one of %v", p.Enum, pd.Enum)
		}
	case KChild:
		if !validID(p.Child) {
			return fmt.Errorf("bad child id")
		}
	case KChildren:
		ch := p.Children
		if ch.Template {
			if !validID(ch.Comp) || len(ch.IDs) > 0 {
				return fmt.Errorf("bad template")
			}
			return checkPath(ch.Path, true)
		}
		if len(ch.IDs) > MaxItems || ch.Comp != "" || ch.Path != "" {
			return fmt.Errorf("bad child list")
		}
		for _, id := range ch.IDs {
			if !validID(id) {
				return fmt.Errorf("bad child id")
			}
		}
	case KAction:
		a := p.Action
		if (a.Event == "") == (a.Call == nil) {
			return fmt.Errorf("an action is an event or a call")
		}
		if a.Call != nil {
			if len(a.Context) > 0 {
				return fmt.Errorf("a call has no context")
			}
			return Dyn{Kind: DCall, Call: a.Call}.check(0)
		}
		if !validID(a.Event) {
			return fmt.Errorf("bad event name")
		}
		return checkArgs(a.Context, 0)
	}
	return nil
}

// Check holds a message to the catalog and the bounds. It looks at the
// message alone; Surface.Apply checks it against the state.
func (m *Message) Check() error {
	if !validID(m.Surface) {
		return fmt.Errorf("bad surface id %q", m.Surface)
	}
	comps := func() error {
		if len(m.Components) > MaxComponents {
			return fmt.Errorf("%d components", len(m.Components))
		}
		for i := range m.Components {
			if err := m.Components[i].Check(); err != nil {
				return err
			}
		}
		return nil
	}
	switch m.Kind {
	case MCreateSurface:
		if m.Catalog != CatalogID {
			return fmt.Errorf("catalog %q is not mosey's", m.Catalog)
		}
		if m.Slot != "" && !validID(m.Slot) {
			return fmt.Errorf("bad slot")
		}
		if m.Data != nil {
			if m.Data.Kind != Obj {
				return fmt.Errorf("the data model is not an object")
			}
			if err := m.Data.check(0, false); err != nil {
				return err
			}
		}
		return comps()
	case MUpdateComponents:
		if len(m.Components) == 0 {
			return fmt.Errorf("no components")
		}
		return comps()
	case MUpdateDataModel:
		if _, err := ParsePointer(m.Path); err != nil {
			return err
		}
		if err := m.Value.check(0, true); err != nil {
			return err
		}
		if m.Path == "" || m.Path == "/" {
			if m.Value.Kind != Obj && m.Value.Kind != Null {
				return fmt.Errorf("the data model is not an object")
			}
		}
	case MDeleteSurface:
	case MRemoveComponents:
		if len(m.IDs) == 0 || len(m.IDs) > MaxComponents {
			return fmt.Errorf("%d ids", len(m.IDs))
		}
		for i, id := range m.IDs {
			if !validID(id) || (i > 0 && m.IDs[i-1] >= id) {
				return fmt.Errorf("ids not valid, sorted and unique")
			}
		}
	case MAction:
		if !validID(m.Name) || !validID(m.Source) {
			return fmt.Errorf("bad action name or source")
		}
		return Value{Kind: Obj, O: m.Context}.check(0, false)
	default:
		return fmt.Errorf("message kind %d", m.Kind)
	}
	return nil
}
