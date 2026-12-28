package atspi

import (
	"github.com/danielbodart/mosey/internal/gui/driver"
)

// The method calls that the model answers: each one's signature in
// AT-SPI's D-Bus interfaces (at-spi2-core's xml/*.xml). A member that is
// not here gets UnknownMethod.
var signatures = map[string]map[string]string{
	IfaceAccessible: {
		"GetChildAtIndex": "i", "GetChildren": "", "GetIndexInParent": "",
		"GetRelationSet": "", "GetRole": "", "GetRoleName": "", "GetLocalizedRoleName": "",
		"GetState": "", "GetAttributes": "", "GetApplication": "", "GetInterfaces": "",
	},
	IfaceApplication: {"GetLocale": "u"},
	IfaceComponent: {
		"Contains": "iiu", "GetAccessibleAtPoint": "iiu", "GetExtents": "u", "GetPosition": "u",
		"GetSize": "", "GetLayer": "", "GetMDIZOrder": "", "GrabFocus": "", "GetAlpha": "",
	},
	IfaceAction: {
		"GetDescription": "i", "GetName": "i", "GetLocalizedName": "i", "GetKeyBinding": "i",
		"GetActions": "", "DoAction": "i",
	},
	IfaceText: {
		"GetText": "ii", "GetCharacterAtOffset": "i", "GetStringAtOffset": "iu",
		"GetTextAtOffset": "iu", "GetTextBeforeOffset": "iu", "GetTextAfterOffset": "iu",
		"GetNSelections": "", "GetSelection": "i", "GetAttributes": "i", "GetAttributeValue": "is",
		"GetDefaultAttributes": "", "GetDefaultAttributeSet": "", "GetCharacterExtents": "iu",
		"GetRangeExtents": "iiu", "GetOffsetAtPoint": "iiu",
	},
	IfaceProperties: {"Get": "ss", "GetAll": "s", "Set": "ssv"},
	IfaceCache:      {"GetItems": ""},
}

// Signature is the signature of the arguments that a member of iface
// takes, and false for a member that the model does not answer.
func Signature(iface, member string) (string, bool) {
	s, ok := signatures[iface][member]
	return s, ok
}

// The wire's shapes of a reply's values, besides Go's own: the bus layer
// turns each into its D-Bus type.
type (
	// Extents is (iiii): x, y, width and height.
	Extents struct{ X, Y, W, H int32 }
	// Relation is (ua(so)): a relation's type and its targets.
	Relation struct {
		Type    uint32
		Targets []Ref
	}
	// ActionInfo is (sss): an action's name, description and key.
	ActionInfo struct{ Name, Description, Key string }
	// Variant is v: a property's value.
	Variant struct{ Value any }
	// CacheItem is ((so)(so)(so)iiassusau): one object as the cache
	// gives it.
	CacheItem struct {
		Self, App, Parent Ref
		Index, Children   int32
		Interfaces        []string
		Name              string
		Role              uint32
		Description       string
		States            []uint32
	}
)

// Reply is what a call gives: the reply's body, and the act that the
// call asks for, if any. The caller does the act and then sends the body.
// For DoAction and GrabFocus the body's one value says whether the act
// was done, so the caller sets it from the act's result.
type Reply struct {
	Body []any
	Act  *driver.Request
}

// Call answers the method member of iface on the object at path, with
// args. args are the call's body as the bus layer decoded it, with a
// variant's value in place of the variant; signature is the call's
// signature. A refused call gets an *Error, and changes nothing.
func (m *Model) Call(path, iface, member, signature string, args []any) (Reply, error) {
	want, ok := signatures[iface][member]
	if !ok {
		if _, known := signatures[iface]; !known {
			return Reply{}, refuse(ErrUnknownInterface, "no such interface")
		}
		return Reply{}, refuse(ErrUnknownMethod, "no such method")
	}
	if signature != want || !argsMatch(want, args) {
		return Reply{}, refuse(ErrInvalidArgs, "the arguments must be ("+want+")")
	}
	if path == CachePath || iface == IfaceCache {
		if path != CachePath || iface != IfaceCache {
			return Reply{}, refuse(ErrUnknownInterface, "only the cache has the cache's interface")
		}
		// No items: a reader then asks each object, and the events
		// keep what it asked up to date. A cache would also need its
		// own add and remove signals.
		return body([]CacheItem{}), nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[path]
	if !ok {
		return Reply{}, refuse(ErrUnknownObject, "no such object")
	}
	if !n.has(iface) {
		return Reply{}, refuse(ErrUnknownInterface, "the object has no such interface")
	}
	switch iface {
	case IfaceAccessible:
		return m.accessible(n, member, args)
	case IfaceApplication:
		return body(m.locale()), nil
	case IfaceComponent:
		return m.component(n, member, args)
	case IfaceAction:
		return m.action(n, member, args)
	case IfaceText:
		return m.textCall(n, member, args)
	}
	return m.properties(n, member, args)
}

// argsMatch says whether each arg has the Go type of its code in sig: the
// bus layer gives int32 for i, uint32 for u, string for s, and any value
// for v.
func argsMatch(sig string, args []any) bool {
	if len(args) != len(sig) {
		return false
	}
	for i, a := range args {
		var ok bool
		switch sig[i] {
		case 'i':
			_, ok = a.(int32)
		case 'u':
			_, ok = a.(uint32)
		case 's':
			_, ok = a.(string)
		case 'v':
			ok = true
		}
		if !ok {
			return false
		}
	}
	return true
}

func body(v ...any) Reply { return Reply{Body: v} }

// locale is the application's locale: moseygui's text is English.
func (m *Model) locale() string { return "en_US.UTF-8" }

func (m *Model) accessible(n *node, member string, args []any) (Reply, error) {
	switch member {
	case "GetChildAtIndex":
		i := args[0].(int32)
		if i < 0 || int(i) >= len(n.children) {
			return Reply{}, refuse(ErrInvalidArgs, "no child at that index")
		}
		return body(m.ref(n.children[i])), nil
	case "GetChildren":
		refs := make([]Ref, len(n.children))
		for i, c := range n.children {
			refs[i] = m.ref(c)
		}
		return body(refs), nil
	case "GetIndexInParent":
		if n.path == RootPath {
			return body(int32(-1)), nil
		}
		return body(n.index), nil
	case "GetRelationSet":
		return body([]Relation{}), nil
	case "GetRole":
		return body(uint32(n.role)), nil
	case "GetRoleName", "GetLocalizedRoleName":
		return body(n.role.String()), nil
	case "GetState":
		return body(n.states.Wire()), nil
	case "GetAttributes":
		return body(attrs(n)), nil
	case "GetApplication":
		return body(m.ref(RootPath)), nil
	}
	return body(n.interfaces()), nil
}

func attrs(n *node) map[string]string {
	out := map[string]string{"toolkit": "mosey"}
	for k, v := range n.attrs {
		out[k] = v
	}
	return out
}

// parentRef is the Ref of n's parent: the registry's root for the
// application.
func (m *Model) parentRef(n *node) Ref {
	if n.path == RootPath {
		return m.parent
	}
	return m.ref(n.parent)
}

// extentsIn is n's extents in the coordinates coord. moseygui knows only
// its windows' pixels: Wayland does not tell a window where it is on the
// screen, so the screen's coordinates are the window's.
func (m *Model) extentsIn(n *node, coord uint32) (Extents, error) {
	return m.rectIn(n, n.rect, coord)
}

// rectIn is r, in the window's pixels, in the coordinates coord of n's.
func (m *Model) rectIn(n *node, r driver.Rect, coord uint32) (Extents, error) {
	switch coord {
	case CoordScreen, CoordWindow:
	case CoordParent:
		if p, ok := m.nodes[n.parent]; ok {
			r.X, r.Y = r.X-p.rect.X, r.Y-p.rect.Y
		}
	default:
		return Extents{}, refuse(ErrInvalidArgs, "no such coordinate type")
	}
	return Extents{X: int32(r.X), Y: int32(r.Y), W: int32(r.W), H: int32(r.H)}, nil
}

// window is the frame that n is in, or nil for the application.
func (m *Model) window(n *node) *node {
	for n != nil && n.role != RoleFrame {
		n = m.nodes[n.parent]
	}
	return n
}

// at is the point (x, y) in the coordinates coord of n's, as the window's
// pixels.
func (m *Model) at(n *node, x, y int32, coord uint32) (int, int, error) {
	switch coord {
	case CoordScreen, CoordWindow:
		return int(x), int(y), nil
	case CoordParent:
		if p, ok := m.nodes[n.parent]; ok {
			return int(x) + p.rect.X, int(y) + p.rect.Y, nil
		}
		return int(x), int(y), nil
	}
	return 0, 0, refuse(ErrInvalidArgs, "no such coordinate type")
}

func contains(r driver.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

func (m *Model) component(n *node, member string, args []any) (Reply, error) {
	switch member {
	case "Contains":
		x, y, err := m.at(n, args[0].(int32), args[1].(int32), args[2].(uint32))
		if err != nil {
			return Reply{}, err
		}
		return body(contains(n.rect, x, y)), nil
	case "GetAccessibleAtPoint":
		x, y, err := m.at(n, args[0].(int32), args[1].(int32), args[2].(uint32))
		if err != nil {
			return Reply{}, err
		}
		return body(m.ref(m.deepest(n, x, y))), nil
	case "GetExtents":
		e, err := m.extentsIn(n, args[0].(uint32))
		if err != nil {
			return Reply{}, err
		}
		return body(e), nil
	case "GetPosition":
		e, err := m.extentsIn(n, args[0].(uint32))
		if err != nil {
			return Reply{}, err
		}
		return body(e.X, e.Y), nil
	case "GetSize":
		return body(int32(n.rect.W), int32(n.rect.H)), nil
	case "GetLayer":
		return body(n.layer), nil
	case "GetMDIZOrder":
		return body(int16(0)), nil
	case "GrabFocus":
		if n.focus == nil {
			return body(false), nil
		}
		req := *n.focus
		return Reply{Body: []any{true}, Act: &req}, nil
	}
	return body(float64(1)), nil
}

// deepest is the deepest object at or below n that holds the point, or
// NullPath when not even n does.
func (m *Model) deepest(n *node, x, y int) string {
	if !contains(n.rect, x, y) {
		return NullPath
	}
	for i := len(n.children) - 1; i >= 0; i-- {
		c := m.nodes[n.children[i]]
		if c.states.Has(StateShowing) && contains(c.rect, x, y) {
			return m.deepest(c, x, y)
		}
	}
	return n.path
}

func (m *Model) action(n *node, member string, args []any) (Reply, error) {
	if member == "GetActions" {
		return body([]ActionInfo{{Name: n.act.name, Description: n.act.desc}}), nil
	}
	if i := args[0].(int32); i != 0 {
		return Reply{}, refuse(ErrInvalidArgs, "no action at that index")
	}
	switch member {
	case "GetDescription":
		return body(n.act.desc), nil
	case "GetName", "GetLocalizedName":
		return body(n.act.name), nil
	case "GetKeyBinding":
		return body(""), nil
	}
	req := n.act.req
	return Reply{Body: []any{true}, Act: &req}, nil
}

// The properties of each interface.
func (m *Model) properties(n *node, member string, args []any) (Reply, error) {
	iface := args[0].(string)
	if !n.has(iface) || iface == IfaceProperties {
		return Reply{}, refuse(ErrUnknownInterface, "the object has no such interface")
	}
	all := m.props(n, iface)
	switch member {
	case "GetAll":
		out := map[string]Variant{}
		for k, v := range all {
			out[k] = Variant{v}
		}
		return body(out), nil
	case "Get":
		v, ok := all[args[1].(string)]
		if !ok {
			return Reply{}, refuse(ErrUnknownProperty, "no such property")
		}
		return body(Variant{v}), nil
	}
	// Set: the registry sets the application's id; nothing else is
	// written.
	name := args[1].(string)
	if _, ok := all[name]; !ok {
		return Reply{}, refuse(ErrUnknownProperty, "no such property")
	}
	if iface != IfaceApplication || name != "Id" {
		return Reply{}, refuse(ErrPropertyReadOnly, "the property is read-only")
	}
	id, ok := args[2].(int32)
	if !ok {
		return Reply{}, refuse(ErrInvalidArgs, "Id is an int32")
	}
	m.appID = id
	return body(), nil
}

// props is the properties of n's interface iface, which n has.
func (m *Model) props(n *node, iface string) map[string]any {
	switch iface {
	case IfaceAccessible:
		return map[string]any{
			"Name": n.name, "Description": n.desc, "Parent": m.parentRef(n),
			"ChildCount": int32(len(n.children)), "Locale": m.locale(),
			"AccessibleId": "", "HelpText": "",
		}
	case IfaceApplication:
		return map[string]any{
			"ToolkitName": "mosey", "Version": m.version, "AtspiVersion": "2.1", "Id": m.appID,
		}
	case IfaceAction:
		return map[string]any{"NActions": int32(1)}
	case IfaceText:
		count := int32(len([]rune(n.text)))
		return map[string]any{"CharacterCount": count, "CaretOffset": caret(n, count)}
	}
	return map[string]any{}
}

// caret is the caret's offset in n's text: the end of a field's text,
// where typing adds, and -1 for text that takes no typing. The tree does
// not hold the caret of a field, and a field's text takes each key at
// its end (secret.Entry's Insert and Backspace).
func caret(n *node, count int32) int32 {
	if n.term != nil {
		return int32(n.term.caret)
	}
	if n.states.Has(StateEditable) {
		return count
	}
	return -1
}
