package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Scope says where an A2UI line comes from, and so which components it may
// hold (ui.md §7).
type Scope uint8

const (
	// Remote is a line from the session socket: Terminal and Surfaces are
	// refused, so that no document from a program can shape, hide or hold
	// a frame, or show the terminal [G20 (1)].
	Remote Scope = iota
	// Local is a line of the local layout, which the user owns: it may
	// hold Terminal and Surfaces (ui.md §11).
	Local
)

// The refusals of CheckJSONLine. Each comes inside a *LineError.
var (
	// ErrNotJSON is a line that is not UTF-8 or not JSON: a framing error,
	// after which proto closes the connection, because the next line
	// boundary is not sure (ui.md §5.3).
	ErrNotJSON = errors.New("a2ui: a line that is not JSON in UTF-8")
	// ErrInvalid is a line that breaks a grammar, the catalog or a bound
	// (ui.md §5.3 steps 1 to 3): proto answers with the code "invalid",
	// and the connection stays open.
	ErrInvalid = errors.New("a2ui: invalid message")
	// ErrUnsupported is a valid envelope of a message type that this
	// package does not take (ui.md §5.2): proto answers with the code
	// "unsupported". proto routes mosey_handup and mosey_origin before it
	// calls CheckJSONLine, so here they are unsupported too.
	ErrUnsupported = errors.New("a2ui: unsupported message")
)

// LineError is a refused line: one of the errors above, wrapped with what
// broke, and the surface id that the message named, for the error line
// (ui.md §5.3).
type LineError struct {
	// SurfaceID is the message's surfaceId, or "" when it named none or
	// named one outside the id grammar: the error line never echoes a
	// string that the grammar refused.
	SurfaceID string
	Err       error
}

func (e *LineError) Error() string { return e.Err.Error() }
func (e *LineError) Unwrap() error { return e.Err }

// Version is A2UI's version, which every line carries (jump.md §11.2).
const Version = "1.0"

// The message types that CheckJSONLine reads (ui.md §5.2).
const (
	typeCreateSurface    = "createSurface"
	typeUpdateComponents = "updateComponents"
	typeUpdateDataModel  = "updateDataModel"
	typeDeleteSurface    = "deleteSurface"
)

// lineDepth bounds the nesting of a whole line: a value of MaxDepth
// levels, under the deepest frame of members around a value, which is 8
// (the envelope, createSurface, metadata, extensions, mosey_keys, an
// action, its event and its context) [derived].
const lineDepth = MaxDepth + 8

// CheckJSONLine reads one line of the session socket, or of the local
// layout, as an A2UI message about a surface, and checks it in full
// against the grammar, the catalog and the bounds of one message (ui.md
// §5.3 steps 1 to 3). The line may end in one LF; the bound of the line
// itself, MaxUILine, is the line reader's (ui.md §5.2).
//
// The checks against state are the caller's: a surface's whole component
// tree (NewSurface, Surface.Apply), the limits of a connection and of the
// session, and the size of the result (ui.md §5.3 steps 4 and 5).
// CheckJSONLine changes nothing, and it never changes line.
func CheckJSONLine(line []byte, scope Scope) (*Message, error) {
	b, _ := bytes.CutSuffix(line, []byte{'\n'})
	// encoding/json would read invalid UTF-8 inside a string as U+FFFD;
	// RFC 8259 §8.1 says the text is UTF-8, so it is refused instead.
	if bytes.IndexByte(b, '\n') >= 0 || !utf8.Valid(b) || !json.Valid(b) {
		return nil, &LineError{Err: ErrNotJSON}
	}
	top, err := parseValue(b, true)
	if err != nil {
		// The envelope is step 1 and the value rules are step 2 (ui.md
		// §5.3), so a line of a type that proto does not take is
		// unsupported, whatever its body holds. A second read, with only
		// the framing rules, finds the envelope.
		framed, ferr := parseValue(b, false)
		if ferr != nil {
			err = ferr
		} else if _, _, eerr := envelope(framed); eerr != nil {
			return nil, &LineError{Err: eerr}
		}
		return nil, &LineError{Err: fmt.Errorf("%w: %w", ErrInvalid, err)}
	}
	typ, body, err := envelope(top)
	if err != nil {
		return nil, &LineError{Err: err}
	}
	m, err := readMessage(typ, body, scope)
	if err != nil {
		id := ""
		if v, ok := body.Get("surfaceId"); ok && v.Kind == String && validID(v.Str) {
			id = v.Str
		}
		return nil, &LineError{SurfaceID: id, Err: err}
	}
	return m, nil
}

// parseValue reads b, which json.Valid took, as one Value: no duplicate
// member at any depth (ui.md §5.3 step 1) and at most lineDepth levels.
// With rules, it also holds the value rules of step 2: every string and
// key to checkString, every number to readNumber, and at most MaxItems
// members in an array or object. Without them, a number it cannot read
// is a null; that read is only for the envelope.
func parseValue(b []byte, rules bool) (Value, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return readValue(d, 0, rules)
}

func readValue(d *json.Decoder, depth int, rules bool) (Value, error) {
	t, err := d.Token()
	if err != nil {
		return Value{}, err
	}
	switch t := t.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(t), nil
	case string:
		if !rules {
			return StringValue(t), nil
		}
		return StringValue(t), checkString(t)
	case json.Number:
		v, err := readNumber(string(t))
		if err != nil && !rules {
			return NullValue(), nil
		}
		return v, err
	case json.Delim:
		if depth >= lineDepth {
			return Value{}, fmt.Errorf("a line nested deeper than %d", lineDepth)
		}
		if t == '[' {
			var a []Value
			for d.More() {
				if rules && len(a) == MaxItems {
					return Value{}, fmt.Errorf("an array of more than %d items", MaxItems)
				}
				v, err := readValue(d, depth+1, rules)
				if err != nil {
					return Value{}, err
				}
				a = append(a, v)
			}
			_, err := d.Token()
			return ArrayOf(a...), err
		}
		var o []Member
		for d.More() {
			if rules && len(o) == MaxItems {
				return Value{}, fmt.Errorf("an object of more than %d members", MaxItems)
			}
			k, err := d.Token()
			if err != nil {
				return Value{}, err
			}
			key := k.(string) // json.Valid took b, so a member name is a string
			if rules {
				if err := checkString(key); err != nil {
					return Value{}, err
				}
			}
			v, err := readValue(d, depth+1, rules)
			if err != nil {
				return Value{}, err
			}
			o = append(o, Member{key, v})
		}
		if _, err := d.Token(); err != nil {
			return Value{}, err
		}
		sortMembers(o)
		for i := 1; i < len(o); i++ {
			if o[i-1].Key == o[i].Key {
				return Value{}, fmt.Errorf("a duplicate member %q", o[i].Key)
			}
		}
		return Value{Kind: Object, Obj: o}, nil
	}
	return Value{}, fmt.Errorf("a token %v", t)
}

// readNumber reads a JSON number in the canonical form (ui.md §4.2): an
// integer within ±2^53 is an Int, also when it is written with a fraction
// or an exponent; a number beyond the range of a float64 is refused.
func readNumber(s string) (Value, error) {
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil && i >= -maxSafeInt && i <= maxSafeInt {
			return IntValue(i), nil
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) {
		return Value{}, fmt.Errorf("a number beyond a float64")
	}
	return FloatValue(f), nil
}

// envelope reads the envelope of jump.md §11.2: version "1.0" and exactly
// one other member, whose name is the type.
func envelope(top Value) (typ string, body Value, err error) {
	if top.Kind != Object {
		return "", Value{}, fmt.Errorf("%w: not an object", ErrInvalid)
	}
	v, ok := top.Get("version")
	if !ok || v.Kind != String || v.Str != Version || len(top.Obj) != 2 {
		return "", Value{}, fmt.Errorf("%w: not an A2UI %s envelope", ErrInvalid, Version)
	}
	for _, m := range top.Obj {
		if m.Key != "version" {
			typ, body = m.Key, m.Value
		}
	}
	switch typ {
	case typeCreateSurface, typeUpdateComponents, typeUpdateDataModel, typeDeleteSurface:
		return typ, body, nil
	}
	return "", Value{}, fmt.Errorf("%w: %.64q", ErrUnsupported, typ)
}

// reader turns a checked Value into the model. The first error sticks, so
// each step reads as one line and the caller checks once.
type reader struct {
	scope Scope
	err   error
}

func (r *reader) fail(format string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
}

// members holds an object to the member names that it may have, and to
// the ones that it must have.
func (r *reader) members(where string, v Value, required []string, allowed ...string) bool {
	if v.Kind != Object {
		r.fail("%s is not an object", where)
		return false
	}
	for _, m := range v.Obj {
		if !slices.Contains(allowed, m.Key) && !slices.Contains(required, m.Key) {
			r.fail("%s has an unknown member %.64q", where, m.Key)
			return false
		}
	}
	for _, q := range required {
		if _, ok := v.Get(q); !ok {
			r.fail("%s has no %s", where, q)
			return false
		}
	}
	return true
}

func (r *reader) str(where string, v Value) string {
	if v.Kind != String {
		r.fail("%s is not a string", where)
	}
	return v.Str
}

func (r *reader) id(where string, v Value) string {
	s := r.str(where, v)
	if r.err == nil && !validID(s) {
		r.fail("%s is not an id", where)
	}
	return s
}

func readMessage(typ string, body Value, scope Scope) (*Message, error) {
	r := &reader{scope: scope}
	m := &Message{}
	switch typ {
	case typeCreateSurface:
		m.Kind = CreateSurface
		if !r.members(typ, body, []string{"surfaceId", "catalogId"}, "sendDataModel", "components", "dataModel", "metadata") {
			break
		}
		m.SurfaceID = r.id("surfaceId", member(body, "surfaceId"))
		// Catalog v1 is the only catalog that this version knows (ui.md
		// §4.1); A2UI lets a surface leave catalogId out, but then the
		// catalog is the renderer's choice, and mosey says which.
		if r.str("catalogId", member(body, "catalogId")) != CatalogID {
			r.fail("catalogId is not %s", CatalogID)
		}
		if v, ok := body.Get("sendDataModel"); ok {
			if !v.isBool() {
				r.fail("sendDataModel is not a boolean")
			}
			m.SendDataModel = v.Kind == True
		}
		if v, ok := body.Get("components"); ok {
			m.Components = r.components(v)
		}
		m.Data = emptyObject()
		if v, ok := body.Get("dataModel"); ok {
			if v.Kind != Object {
				r.fail("dataModel is not an object")
			} else if err := v.Check(); err != nil {
				r.fail("dataModel: %v", err)
			}
			m.Data = v
		}
		if v, ok := body.Get("metadata"); ok && r.members("metadata", v, nil, "extensions") {
			if ex, ok := v.Get("extensions"); ok {
				r.extensions(m, ex)
			}
		}
	case typeUpdateComponents:
		m.Kind = UpdateComponents
		if r.members(typ, body, []string{"surfaceId", "components"}) {
			m.SurfaceID = r.id("surfaceId", member(body, "surfaceId"))
			m.Components = r.components(member(body, "components"))
		}
	case typeUpdateDataModel:
		m.Kind = UpdateDataModel
		if !r.members(typ, body, []string{"surfaceId", "value"}, "path") {
			break
		}
		m.SurfaceID = r.id("surfaceId", member(body, "surfaceId"))
		m.Path = Pointer{}
		if v, ok := body.Get("path"); ok {
			p, err := ParsePointer(r.str("path", v))
			if err != nil && r.err == nil {
				r.fail("path: %v", err)
			}
			m.Path = p
		}
		m.Value = member(body, "value")
		if err := m.Value.Check(); err != nil {
			r.fail("value: %v", err)
		}
		if len(m.Path) == 0 && m.Value.Kind != Object && m.Value.Kind != Null {
			r.fail("the data model is not an object")
		}
	case typeDeleteSurface:
		m.Kind = DeleteSurface
		if r.members(typ, body, []string{"surfaceId"}) {
			m.SurfaceID = r.id("surfaceId", member(body, "surfaceId"))
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return m, nil
}

// member is the member k of v, or a null, which every reader of a
// required member refuses.
func member(v Value, k string) Value {
	x, _ := v.Get(k)
	return x
}

// extensions reads createSurface.metadata.extensions (ui.md §5.2): mosey
// owns the prefix mosey_, so a member with it that this version does not
// know is refused; other members are ignored, as A2UI permits [A2UI],
// once they pass the value rules.
func (r *reader) extensions(m *Message, ex Value) {
	if ex.Kind != Object {
		r.fail("extensions is not an object")
		return
	}
	for _, x := range ex.Obj {
		// A2UI's keys are UAX #31 identifiers; mosey takes the ASCII part
		// of that rule only [S13: as for ids].
		if !validID(x.Key) {
			r.fail("an extension key %.64q that is not an identifier", x.Key)
			return
		}
		switch x.Key {
		case "mosey_group":
			if m.Group = r.str(x.Key, x.Value); r.err == nil && !validGroup(m.Group) {
				r.fail("mosey_group is not a group")
			}
		case "mosey_label":
			// "" is not a label: in the TLV, 0 bytes means none (ui.md §4.2).
			if m.Label = r.str(x.Key, x.Value); r.err == nil && m.Label == "" {
				r.fail("mosey_label is empty")
			}
		case "mosey_frame":
			if r.str(x.Key, x.Value) != "off" {
				r.fail(`mosey_frame is not "off"`)
			}
			m.FrameOff = true
		case "mosey_keys":
			m.Keys = r.keys(x.Value)
		default:
			if strings.HasPrefix(x.Key, "mosey_") {
				r.fail("an unknown mosey extension %q", x.Key)
			} else if err := x.Value.Check(); err != nil {
				r.fail("extension %q: %v", x.Key, err)
			}
		}
	}
}

// keys reads mosey_keys (ui.md §12): at most MaxKeys members, each a key in
// the key grammar and an action in the form of a Button's.
func (r *reader) keys(v Value) []KeyBinding {
	if v.Kind != Object || len(v.Obj) > MaxKeys {
		r.fail("mosey_keys is not an object of at most %d keys", MaxKeys)
		return nil
	}
	ks := make([]KeyBinding, 0, len(v.Obj))
	for _, m := range v.Obj {
		if !ValidKey(m.Key) {
			r.fail("mosey_keys has a key %.64q outside the grammar", m.Key)
			return nil
		}
		ks = append(ks, KeyBinding{Key: m.Key, Action: r.action(m.Value)})
	}
	return ks
}

// components reads a components list [A2UI ComponentsList]: at least one,
// at most MaxComponents, and no id twice in one list.
func (r *reader) components(v Value) []Component {
	if v.Kind != Array || len(v.Arr) == 0 || len(v.Arr) > MaxComponents {
		r.fail("components is not a list of 1 to %d components", MaxComponents)
		return nil
	}
	cs := make([]Component, 0, len(v.Arr))
	seen := make(map[string]bool, len(v.Arr))
	for _, x := range v.Arr {
		c := r.component(x)
		if r.err != nil {
			return nil
		}
		if seen[c.ID] {
			r.fail("the component %q twice in one list", c.ID)
			return nil
		}
		seen[c.ID] = true
		cs = append(cs, c)
	}
	return cs
}

// component reads one component against the catalog (ui.md §5.3 step 3,
// §7): a known type, each property known and of its kind, every critical
// property present, and Terminal and Surfaces only in the local layout.
// Each member besides id and component is a property, so A2UI's own
// @catalogId, @accessibility and @metadata are refused: catalog v1 has
// none of them.
func (r *reader) component(v Value) Component {
	if v.Kind != Object {
		r.fail("a component is not an object")
		return Component{}
	}
	c := Component{ID: r.id("a component id", member(v, "id"))}
	def, ok := LookupComponent(r.str("component", member(v, "component")))
	if r.err != nil {
		return Component{}
	}
	if !ok {
		r.fail("%s: an unknown component", c.ID)
		return Component{}
	}
	if def.LocalOnly && r.scope != Local {
		r.fail("%s: %s is only for the local layout", c.ID, def.Name)
		return Component{}
	}
	c.Type = def.Code
	for _, m := range v.Obj {
		if m.Key == "id" || m.Key == "component" {
			continue
		}
		if _, ok := def.Prop(m.Key); !ok {
			r.fail("%s: %s has no property %.64q", c.ID, def.Name, m.Key)
			return Component{}
		}
	}
	for _, pd := range def.Props {
		x, ok := v.Get(pd.Name)
		if !ok {
			if pd.Critical {
				r.fail("%s: %s needs %s", c.ID, def.Name, pd.Name)
			}
			continue
		}
		c.Props = append(c.Props, r.prop(&pd, c.ID+"."+pd.Name, x))
	}
	if r.err != nil {
		return Component{}
	}
	return c
}

// prop reads one property of its kind; where names it in an error.
func (r *reader) prop(pd *PropDef, where string, v Value) Prop {
	p := Prop{Index: pd.Index}
	switch pd.Kind {
	case KString, KNumber, KBool:
		p.Dyn = r.dyn(where, v)
		if !p.Dyn.Bound {
			ok := map[PropKind]bool{KString: v.Kind == String, KNumber: v.isNumber(), KBool: v.isBool()}[pd.Kind]
			if !ok {
				r.fail("%s is a literal of the wrong type", where)
			}
		}
	case KEnum:
		p.Text = r.str(where, v)
		if !slices.Contains(pd.Enum, p.Text) && r.err == nil {
			r.fail("%s is not one of %v", where, pd.Enum)
		}
	case KChild:
		p.Text = r.id(where, v)
	case KGroup:
		if p.Text = r.str(where, v); r.err == nil && p.Text != "" && !validGroup(p.Text) {
			r.fail("%s is not a group", where)
		}
	case KChildren:
		p.Children = r.children(where, v)
	case KAction:
		p.Action = r.action(v)
	}
	return p
}

// dyn reads a dynamic property: a binding {"@path": p}, or a literal that
// is not an object. Catalog v1 has no functions, so {"@call"} is refused
// (ui.md §7), and so is any other object.
func (r *reader) dyn(where string, v Value) Dyn {
	if v.Kind != Object {
		return Dyn{Lit: v}
	}
	p, ok := v.Get("@path")
	if !ok || len(v.Obj) != 1 || p.Kind != String {
		r.fail("%s is an object that is not a binding", where)
		return Dyn{}
	}
	if err := checkBindingPath(p.Str); err != nil {
		r.fail("%s: %v", where, err)
	}
	return Dyn{Bound: true, Path: p.Str}
}

func (r *reader) children(where string, v Value) Children {
	if v.Kind == Object {
		if !r.members(where, v, []string{"componentId", "path"}) {
			return Children{}
		}
		t := &Template{Component: r.id(where, member(v, "componentId")), Path: r.str(where, member(v, "path"))}
		if err := checkBindingPath(t.Path); err != nil && r.err == nil {
			r.fail("%s: %v", where, err)
		}
		return Children{Template: t}
	}
	if v.Kind != Array {
		r.fail("%s is not a list or a template", where)
		return Children{}
	}
	ids := make([]string, 0, len(v.Arr))
	for _, x := range v.Arr {
		ids = append(ids, r.id(where, x))
	}
	return Children{IDs: ids}
}

// action reads A2UI's Action in its event form (ui.md §7): a name in the
// id grammar, and a context whose values are literals or bindings [A2UI
// DynamicValue]. A literal is not null, and a literal object has no
// member whose name starts with one "@", as A2UI's schema says, so that a
// binding is never read as a literal. The functionCall form is refused:
// catalog v1 has no functions.
func (r *reader) action(v Value) Action {
	if !r.members("an action", v, []string{"event"}) {
		return Action{}
	}
	ev := member(v, "event")
	if !r.members("an action's event", ev, []string{"name"}, "context") {
		return Action{}
	}
	a := Action{Name: r.id("an action's name", member(ev, "name"))}
	ctx, ok := ev.Get("context")
	if !ok {
		return a
	}
	if ctx.Kind != Object {
		r.fail("an action's context is not an object")
		return Action{}
	}
	a.Context = make([]ContextEntry, 0, len(ctx.Obj))
	for _, m := range ctx.Obj {
		e := ContextEntry{Key: m.Key}
		switch {
		case m.Value.Kind == Null:
			r.fail("a context value is null")
		case m.Value.Kind == Object && hasBindingKey(m.Value):
			e.Value = r.dyn("a context value", m.Value)
		default:
			// The literal is a member of the context object that the event
			// carries, and a2ui.Events holds that object to MaxDepth (ui.md
			// §6). So the literal is checked one level down: a literal of
			// MaxDepth levels would make every press an event that is refused.
			if err := m.Value.check(1); err != nil {
				r.fail("a context value: %v", err)
			}
			e.Value = Dyn{Lit: m.Value}
		}
		a.Context = append(a.Context, e)
	}
	return a
}

// hasBindingKey says whether an object has a member whose name is "@" or
// starts with "@" then not "@": the names that A2UI keeps for bindings and
// calls [A2UI common_types.json, DynamicValue].
func hasBindingKey(v Value) bool {
	for _, m := range v.Obj {
		if m.Key == "@" || strings.HasPrefix(m.Key, "@") && !strings.HasPrefix(m.Key, "@@") {
			return true
		}
	}
	return false
}

// AppendJSON appends m as one A2UI line, LF not included, in compact JSON:
// no white space between tokens and no escape that JSON does not need, as
// the catalog's documentation asks of owners (ui.md §10). The members come
// in one fixed order, and a value's members sorted, so a message has one
// form. CheckJSONLine reads the line back to an equal message.
func (m *Message) AppendJSON(b []byte) []byte {
	b = append(b, `{"version":"`+Version+`","`...)
	switch m.Kind {
	case CreateSurface:
		b = append(b, typeCreateSurface+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
		b = append(b, `,"catalogId":`...)
		b = appendString(b, CatalogID)
		if m.SendDataModel {
			b = append(b, `,"sendDataModel":true`...)
		}
		if len(m.Components) > 0 {
			b = append(b, `,"components":`...)
			b = appendComponents(b, m.Components)
		}
		b = append(b, `,"dataModel":`...)
		b = appendValue(b, m.Data)
		if m.Group != "" || m.Label != "" || len(m.Keys) > 0 || m.FrameOff {
			b = append(b, `,"metadata":{"extensions":{`...)
			first := true
			sep := func(name string) {
				if !first {
					b = append(b, ',')
				}
				first = false
				b = append(b, `"`+name+`":`...)
			}
			if m.FrameOff {
				sep("mosey_frame")
				b = append(b, `"off"`...)
			}
			if m.Group != "" {
				sep("mosey_group")
				b = appendString(b, m.Group)
			}
			if len(m.Keys) > 0 {
				sep("mosey_keys")
				b = append(b, '{')
				for i, k := range m.Keys {
					if i > 0 {
						b = append(b, ',')
					}
					b = appendString(b, k.Key)
					b = append(b, ':')
					b = appendAction(b, k.Action)
				}
				b = append(b, '}')
			}
			if m.Label != "" {
				sep("mosey_label")
				b = appendString(b, m.Label)
			}
			b = append(b, "}}"...)
		}
	case UpdateComponents:
		b = append(b, typeUpdateComponents+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
		b = append(b, `,"components":`...)
		b = appendComponents(b, m.Components)
	case UpdateDataModel:
		b = append(b, typeUpdateDataModel+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
		b = append(b, `,"path":`...)
		b = appendString(b, m.Path.String())
		b = append(b, `,"value":`...)
		b = appendValue(b, m.Value)
	case DeleteSurface:
		b = append(b, typeDeleteSurface+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
	}
	return append(b, "}}"...)
}

func appendComponents(b []byte, cs []Component) []byte {
	b = append(b, '[')
	for i := range cs {
		if i > 0 {
			b = append(b, ',')
		}
		c := &cs[i]
		def := c.Def()
		b = append(b, `{"id":`...)
		b = appendString(b, c.ID)
		b = append(b, `,"component":`...)
		b = appendString(b, def.Name)
		for _, p := range c.Props {
			pd, _ := def.PropByIndex(p.Index)
			b = append(b, ',')
			b = appendString(b, pd.Name)
			b = append(b, ':')
			b = appendProp(b, pd, p)
		}
		b = append(b, '}')
	}
	return append(b, ']')
}

func appendProp(b []byte, pd *PropDef, p Prop) []byte {
	switch pd.Kind {
	case KEnum, KChild, KGroup:
		return appendString(b, p.Text)
	case KChildren:
		if t := p.Children.Template; t != nil {
			b = append(b, `{"componentId":`...)
			b = appendString(b, t.Component)
			b = append(b, `,"path":`...)
			b = appendString(b, t.Path)
			return append(b, '}')
		}
		b = append(b, '[')
		for i, id := range p.Children.IDs {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, id)
		}
		return append(b, ']')
	case KAction:
		return appendAction(b, p.Action)
	}
	return appendDyn(b, p.Dyn)
}

func appendDyn(b []byte, d Dyn) []byte {
	if d.Bound {
		b = append(b, `{"@path":`...)
		b = appendString(b, d.Path)
		return append(b, '}')
	}
	return appendValue(b, d.Lit)
}

func appendAction(b []byte, a Action) []byte {
	b = append(b, `{"event":{"name":`...)
	b = appendString(b, a.Name)
	if len(a.Context) > 0 {
		b = append(b, `,"context":{`...)
		for i, e := range a.Context {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, e.Key)
			b = append(b, ':')
			b = appendDyn(b, e.Value)
		}
		b = append(b, '}')
	}
	return append(b, "}}"...)
}

// AppendJSON appends v as compact JSON, its object members in their
// sorted order.
func (v Value) AppendJSON(b []byte) []byte { return appendValue(b, v) }

func appendValue(b []byte, v Value) []byte {
	switch v.Kind {
	case False:
		return append(b, "false"...)
	case True:
		return append(b, "true"...)
	case Int:
		return strconv.AppendInt(b, v.Int, 10)
	case Float:
		// 'g' with the shortest digits reads back to the same float64, and
		// a Float is never a whole number within ±2^53, so it reads back
		// as a Float.
		return strconv.AppendFloat(b, v.Float, 'g', -1, 64)
	case String:
		return appendString(b, v.Str)
	case Array:
		b = append(b, '[')
		for i, e := range v.Arr {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendValue(b, e)
		}
		return append(b, ']')
	case Object:
		b = append(b, '{')
		for i, m := range v.Obj {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, m.Key)
			b = append(b, ':')
			b = appendValue(b, m.Value)
		}
		return append(b, '}')
	}
	return append(b, "null"...)
}

// appendString appends s as a JSON string with only the escapes that RFC
// 8259 §7 needs: the quote, the backslash and the C0 controls. It does not
// escape HTML or non-ASCII, which JSON does not need (ui.md §10).
func appendString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c == '\n':
			b = append(b, `\n`...)
		case c == '\t':
			b = append(b, `\t`...)
		case c < 0x20:
			b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}

// Equal is deep equality of two messages.
func (m *Message) Equal(o *Message) bool {
	return m.Kind == o.Kind && m.SurfaceID == o.SurfaceID && m.SendDataModel == o.SendDataModel &&
		m.Group == o.Group && m.Label == o.Label && m.FrameOff == o.FrameOff &&
		slices.EqualFunc(m.Keys, o.Keys, func(a, b KeyBinding) bool { return a.Key == b.Key && a.Action.equal(b.Action) }) &&
		m.Data.Equal(o.Data) &&
		slices.EqualFunc(m.Components, o.Components, func(a, b Component) bool { return a.Equal(&b) }) &&
		slices.Equal(m.Path, o.Path) && m.Value.Equal(o.Value)
}
