package a2ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/danielbodart/mosey/internal/ui/datetime"
	"github.com/danielbodart/mosey/internal/ui/svgpath"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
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

// LineError is a refused line, and the surface id that the message
// named, for the error line (ui.md §5.3). Err is one of uisock's
// refusals, so proto answers it with uisock.ErrorFor, as it answers a
// hand-up line: uisock.ErrNotJSON is a framing error, after which proto
// closes the connection; uisock.ErrInvalid is a line that breaks a
// grammar, the catalog or a bound (ui.md §5.3 steps 1 to 3);
// uisock.ErrUnsupported is a valid envelope of a type that this package
// does not take (ui.md §5.2). proto routes mosey_handup and mosey_origin
// before it calls CheckJSONLine, so here they are unsupported too.
type LineError struct {
	// SurfaceID is the message's surfaceId, or "" when it named none or
	// named one outside the id grammar: the error line never echoes a
	// string that the grammar refused.
	SurfaceID string
	Err       error
}

func (e *LineError) Error() string { return e.Err.Error() }
func (e *LineError) Unwrap() error { return e.Err }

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
// action, its event and its context) [derived]. The body of the envelope
// is at depth 1.
const lineDepth = tlv.MaxDepth + 8

// CheckJSONLine reads one line of the session socket, or of the local
// layout, as an A2UI message about a surface, and checks it in full
// against the grammar, the catalog and the bounds of one message (ui.md
// §5.3 steps 1 to 3). The line ends in its LF, as uisock.LineReader gives
// it. The framing and the envelope are uisock.ParseEnvelope's, which
// hand-up shares, so one line gets one verdict whichever reader looks at
// it first (architecture.md).
//
// The checks against state are the caller's: a surface's whole component
// tree (NewSurface, Surface.Apply), the limits of a connection and of the
// session, and the size of the result (ui.md §5.3 steps 4 and 5).
// CheckJSONLine changes nothing, and it never changes line.
func CheckJSONLine(line []byte, scope Scope) (*Message, error) {
	// The envelope is step 1 and the value rules are step 2 (ui.md
	// §5.3), so a line of a type that proto does not take is
	// unsupported, whatever its body holds.
	env, err := uisock.ParseEnvelope(line)
	if err != nil {
		return nil, &LineError{Err: err}
	}
	switch env.Type {
	case typeCreateSurface, typeUpdateComponents, typeUpdateDataModel, typeDeleteSurface:
	default:
		return nil, &LineError{Err: fmt.Errorf("%w: %.64q", uisock.ErrUnsupported, env.Type)}
	}
	body, err := parseValue(env.Body, true, longMember[env.Type])
	if err != nil {
		// The error line still names the surface (ui.md §5.3): a second
		// read, with only the framing rules, finds the id.
		framed, _ := parseValue(env.Body, false, "")
		return nil, &LineError{SurfaceID: surfaceIDOf(framed), Err: fmt.Errorf("%w: %w", uisock.ErrInvalid, err)}
	}
	m, err := readMessage(env.Type, body, scope)
	if err != nil {
		return nil, &LineError{SurfaceID: surfaceIDOf(body), Err: err}
	}
	return m, nil
}

// surfaceIDOf is the surfaceId of a message's body, or "" when it names
// none or names one outside the id grammar: the error line never echoes
// a string that the grammar refused.
func surfaceIDOf(body Value) string {
	if body.Kind != Object {
		return ""
	}
	if v, ok := get(body, "surfaceId"); ok && v.Kind == String && validID(v.S) {
		return v.S
	}
	return ""
}

// longMember is the member of each message's body that holds a data
// model: the only place where a string may be longer than tlv.MaxString,
// as the value of a longText field (ui.md §7, §15). The surface holds
// such a string to the path of a longText field (Surface.checkData).
var longMember = map[string]string{typeCreateSurface: "dataModel", typeUpdateDataModel: "value"}

// parseValue reads b, the body of an envelope that uisock.ParseEnvelope
// took, as one Value: no duplicate member at any depth (ui.md §5.3 step
// 1) and at most lineDepth levels of the whole line.
// With rules, it also holds the value rules of step 2: every string and
// key to checkString, every number to readNumber, and at most MaxItems
// members in an array or object. The strings inside the body's member
// long, if it is not "", may have up to tlv.MaxLongText bytes; its keys
// may not. The url of a component, in the body's components, may have
// up to MaxDataURL bytes: an Image's data: URL (B2). Only Image has a
// url in catalog v1, and readDataURL holds it to its type and its
// bounds; on any other component the member is refused. Without rules,
// a number it cannot read is a null; that read is only for the surface
// id of the error line.
func parseValue(b []byte, rules bool, long string) (Value, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return readValue(d, 1, rules, long, tlv.MaxString, false)
}

// readValue reads one value at depth, with strings of at most maxStr
// bytes. long is the member of the body, at depth 1, whose strings may
// have up to tlv.MaxLongText bytes. inComponents says that the value is
// the body's components or one of its items, whose url may have up to
// MaxDataURL bytes.
func readValue(d *json.Decoder, depth int, rules bool, long string, maxStr int, inComponents bool) (Value, error) {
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
		return StringValue(t), checkText(t, maxStr)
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
				if rules && len(a) == tlv.MaxItems {
					return Value{}, fmt.Errorf("an array of more than %d items", tlv.MaxItems)
				}
				v, err := readValue(d, depth+1, rules, long, maxStr, inComponents && depth == 2)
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
			if rules && len(o) == tlv.MaxItems {
				return Value{}, fmt.Errorf("an object of more than %d members", tlv.MaxItems)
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
			inner := maxStr
			if depth == 1 && long != "" && key == long {
				inner = tlv.MaxLongText
			}
			if inComponents && depth == 3 && key == "url" {
				inner = MaxDataURL
			}
			v, err := readValue(d, depth+1, rules, long, inner, depth == 1 && key == "components")
			if err != nil {
				return Value{}, err
			}
			o = append(o, Member{K: key, V: v})
		}
		if _, err := d.Token(); err != nil {
			return Value{}, err
		}
		sortMembers(o)
		for i := 1; i < len(o); i++ {
			if o[i-1].K == o[i].K {
				return Value{}, fmt.Errorf("a duplicate member %q", o[i].K)
			}
		}
		return Value{Kind: Object, O: o}, nil
	}
	return Value{}, fmt.Errorf("a token %v", t)
}

// readNumber reads a JSON number as a float64, as A2UI's JavaScript
// renderers do (ui.md §4.2): an integer within ±2^53 is exact, also when
// it is written with a fraction or an exponent, and the TLV writes it as
// an int. A number beyond the range of a float64 is refused. -0 reads as
// 0, the number that it encodes as.
func readNumber(s string) (Value, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) {
		return Value{}, fmt.Errorf("a number beyond a float64")
	}
	if f == 0 {
		f = 0
	}
	return NumberValue(f), nil
}

// reader turns a checked Value into the model. The first error sticks, so
// each step reads as one line and the caller checks once.
type reader struct {
	scope Scope
	err   error
	// needs is what the items read so far need of the surface's default
	// catalog (§3.7 of docs/plans/base-catalog-and-themes.md).
	needs CatalogNeeds
}

func (r *reader) fail(format string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("%w: "+format, append([]any{uisock.ErrInvalid}, a...)...)
	}
}

// catalog reads the catalog id that v's member key names, or NoCatalog
// when v has none (§3.7 of docs/plans/base-catalog-and-themes.md). Any
// id other than mosey's and the basic catalog's is refused; a call's
// with uisock.ErrInvalidCall, which A2UI names INVALID_FUNCTION_CALL
// (rule 5).
func (r *reader) catalog(where string, v Value, key string, call bool) CatalogRef {
	x, ok := get(v, key)
	if !ok {
		return NoCatalog
	}
	id := r.str(where+"."+key, x)
	ref, ok := lookupCatalog(id)
	if !ok && r.err == nil {
		if call {
			r.err = fmt.Errorf("%w: %s names the catalog %.64q", uisock.ErrInvalidCall, where, id)
		} else {
			r.fail("%s names the catalog %.64q, which mosey does not have", where, id)
		}
	}
	return ref
}

// members holds an object to the member names that it may have, and to
// the ones that it must have.
func (r *reader) members(where string, v Value, required []string, allowed ...string) bool {
	if v.Kind != Object {
		r.fail("%s is not an object", where)
		return false
	}
	for _, m := range v.O {
		if !slices.Contains(allowed, m.K) && !slices.Contains(required, m.K) {
			r.fail("%s has an unknown member %.64q", where, m.K)
			return false
		}
	}
	for _, q := range required {
		if _, ok := get(v, q); !ok {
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
	return v.S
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
		if !r.members(typ, body, []string{"surfaceId"}, "catalogId", "sendDataModel", "components", "dataModel", "metadata") {
			break
		}
		m.SurfaceID = r.id("surfaceId", member(body, "surfaceId"))
		// The surface's default catalog: mosey's, the basic one, or none,
		// as A2UI lets a surface leave it out (§3.7 rule 1 of
		// docs/plans/base-catalog-and-themes.md).
		m.Catalog = r.catalog("createSurface", body, "catalogId", false)
		if v, ok := get(body, "sendDataModel"); ok {
			if v.Kind != Bool {
				r.fail("sendDataModel is not a boolean")
			}
			m.SendDataModel = v.B
		}
		if v, ok := get(body, "components"); ok {
			m.Components = r.components(v)
		}
		m.Data = emptyObject()
		if v, ok := get(body, "dataModel"); ok {
			if v.Kind != Object {
				r.fail("dataModel is not an object")
			} else if err := v.CheckLong(); err != nil {
				r.fail("dataModel: %v", err)
			}
			m.Data = v
		}
		if v, ok := get(body, "metadata"); ok && r.members("metadata", v, nil, "extensions") {
			if ex, ok := get(v, "extensions"); ok {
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
		if v, ok := get(body, "path"); ok {
			p, err := ParsePointer(r.str("path", v))
			if err != nil && r.err == nil {
				r.fail("path: %v", err)
			}
			m.Path = p
		}
		m.Value = member(body, "value")
		if err := m.Value.CheckLong(); err != nil {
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
	m.Needs = r.needs
	// A createSurface names its own default, so its items resolve here.
	// An updateComponents's items resolve against its surface's default,
	// in Surface.Apply (§3.7 rule 3).
	if m.Kind == CreateSurface {
		if err := m.resolve(m.Catalog); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// member is the member k of v, or a null, which every reader of a
// required member refuses.
func member(v Value, k string) Value {
	x, _ := get(v, k)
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
	for _, x := range ex.O {
		if !validExtensionKey(x.K) {
			r.fail("an extension key %.64q that is not an identifier", x.K)
			return
		}
		switch x.K {
		case "mosey_group":
			if m.Group = r.str(x.K, x.V); r.err == nil && !validGroup(m.Group) {
				r.fail("mosey_group is not a group")
			}
		case "mosey_label":
			// "" is not a label: in the TLV, 0 bytes means none (ui.md §4.2).
			if m.Label = r.str(x.K, x.V); r.err == nil && m.Label == "" {
				r.fail("mosey_label is empty")
			}
		case "mosey_frame":
			if r.str(x.K, x.V) != "off" {
				r.fail(`mosey_frame is not "off"`)
			}
			m.FrameOff = true
		case "mosey_keys":
			m.Keys = r.keys(x.V)
		case "mosey_mode":
			// Only the local layout says how moseygui places its
			// surfaces (ui.md §11); from the socket it is one more
			// mosey_ member that a program may not send (§5.2).
			if r.scope != Local {
				r.fail("mosey_mode is only for the local layout")
				return
			}
			if m.Mode = r.str(x.K, x.V); r.err == nil && m.Mode != ModeSeparate && m.Mode != ModeCombined {
				r.fail("mosey_mode is not %q or %q", ModeSeparate, ModeCombined)
			}
		default:
			if strings.HasPrefix(x.K, "mosey_") {
				r.fail("an unknown mosey extension %q", x.K)
			} else if err := x.V.Check(); err != nil {
				r.fail("extension %q: %v", x.K, err)
			}
		}
	}
}

// keys reads mosey_keys (ui.md §12): at most MaxKeys members, each a key in
// the key grammar and an action in the form of a Button's.
func (r *reader) keys(v Value) []KeyBinding {
	if v.Kind != Object || len(v.O) > MaxKeys {
		r.fail("mosey_keys is not an object of at most %d keys", MaxKeys)
		return nil
	}
	ks := make([]KeyBinding, 0, len(v.O))
	for _, m := range v.O {
		if !ValidKey(m.K) {
			r.fail("mosey_keys has a key %.64q outside the grammar", m.K)
			return nil
		}
		ks = append(ks, KeyBinding{Key: m.K, Action: r.action(m.V)})
	}
	return ks
}

// components reads a components list [A2UI ComponentsList]: at least one,
// at most MaxComponents, and no id twice in one list.
func (r *reader) components(v Value) []Component {
	if v.Kind != Array || len(v.A) == 0 || len(v.A) > MaxComponents {
		r.fail("components is not a list of 1 to %d components", MaxComponents)
		return nil
	}
	cs := make([]Component, 0, len(v.A))
	seen := make(map[string]bool, len(v.A))
	for _, x := range v.A {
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
// Each member besides id, component, @catalogId and @metadata is a
// property; A2UI's @accessibility is one of every component (KAccess).
// @metadata is checked (metadata) and dropped: it is for vendor
// extensions, and nothing that mosey draws reads it [D: Dan, 2026-12-30,
// B36 of docs/plans/base-catalog-and-themes.md]. @catalogId names mosey's catalog or the basic one; a
// component of mosey's own under the basic id is refused, and Video and
// AudioPlayer are refused under either id (§3.7 of
// docs/plans/base-catalog-and-themes.md, B26).
func (r *reader) component(v Value) Component {
	if v.Kind != Object {
		r.fail("a component is not an object")
		return Component{}
	}
	c := Component{ID: r.id("a component id", member(v, "id"))}
	// lid is the id as errors show it (LogID, B36).
	lid := LogID(c.ID)
	name := r.str("component", member(v, "component"))
	ref := r.catalog(lid, v, "@catalogId", false)
	def, ok := LookupComponent(name)
	if r.err != nil {
		return Component{}
	}
	if !ok {
		if why, held := heldBack[name]; held {
			r.fail("%s: %s", lid, why)
		} else {
			r.fail("%s: an unknown component", lid)
		}
		return Component{}
	}
	if def.Mosey && ref == BasicCatalog {
		r.fail("%s: %s is mosey's own, not a component of the basic catalog", lid, def.Name)
		return Component{}
	}
	if ref == NoCatalog {
		r.needs |= NeedsDefault
		if def.Mosey {
			r.needs |= NeedsMosey
		}
	}
	if def.LocalOnly && r.scope != Local {
		r.fail("%s: %s is only for the local layout", lid, def.Name)
		return Component{}
	}
	c.Type = def.Code
	for _, m := range v.O {
		if m.K == "id" || m.K == "component" || m.K == "@catalogId" {
			continue
		}
		if m.K == "@metadata" {
			r.metadata(lid+".@metadata", m.V)
			if r.err != nil {
				return Component{}
			}
			continue
		}
		if _, ok := def.Prop(m.K); !ok {
			r.fail("%s: %s has no property %.64q", lid, def.Name, m.K)
			return Component{}
		}
	}
	for _, pd := range def.Props {
		x, ok := get(v, pd.Name)
		if !ok {
			if pd.Critical {
				r.fail("%s: %s needs %s", lid, def.Name, pd.Name)
			}
			continue
		}
		c.Props = append(c.Props, r.prop(&pd, lid+"."+pd.Name, x))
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
	case KString, KNumber, KBool, KStringList:
		p.Dyn = r.typedDyn(pd.Kind, where, v)
		if pd.DateTime && !p.Dyn.Bound && p.Dyn.Call == nil && p.Dyn.Lit.Kind == String && !datetime.Valid(p.Dyn.Lit.S) {
			r.fail("%s is not an ISO 8601 date, time or date-time", where)
		}
		if pd.Colour && !p.Dyn.Bound && p.Dyn.Call == nil && p.Dyn.Lit.Kind == String && !IsColour(p.Dyn.Lit.S) {
			r.fail("%s is not a colour #rrggbb", where)
		}
	case KLitNumber, KLitBool:
		if v.Kind != literalKind[pd.Kind] {
			r.fail("%s is not a literal of its type", where)
		} else if pd.Whole && !wholeCount(v.N) {
			r.fail("%s is not a whole number of at least 1", where)
		}
		p.Dyn = Dyn{Lit: v}
	case KOptions:
		p.Pairs = r.pairs(where, v, 0, MaxOptions, "label", "value", r.str)
	case KTabs:
		p.Pairs = r.pairs(where, v, 1, MaxTabs, "title", "child", r.id)
	case KChecks:
		p.Pairs = r.checks(where, v)
	case KIcon:
		p.Dyn, p.Text = r.icon(pd, where, v)
	case KImage:
		// A binding or a call cannot give a picture: a string of the data
		// model is at most tlv.MaxString (§3.5 of
		// docs/plans/base-catalog-and-themes.md).
		if v.Kind != String {
			r.fail("%s is not a literal data: URL", where)
			break
		}
		img, err := readDataURL(v.S)
		if err != nil {
			r.fail("%s: %v", where, err)
		}
		p.Image = img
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
	case KAccess:
		p.Access = r.access(where, v)
	}
	if r.err == nil {
		if why := pathRule(pd, &p); why != "" {
			r.fail("%s is %s", where, why)
		}
	}
	return p
}

// access reads A2UI's @accessibility [A2UI common_types.json,
// AccessibilityAttributes]: an object of at most label and description,
// DynamicStrings, live, one of AccessLive, and hidden, a DynamicBoolean.
func (r *reader) access(where string, v Value) *Access {
	if !r.members(where, v, nil, "label", "description", "live", "hidden") {
		return nil
	}
	a := &Access{}
	opt := func(k string, kind PropKind) *Dyn {
		x, ok := get(v, k)
		if !ok {
			return nil
		}
		d := r.typedDyn(kind, where+"."+k, x)
		return &d
	}
	a.Label = opt("label", KString)
	a.Description = opt("description", KString)
	a.Hidden = opt("hidden", KBool)
	if x, ok := get(v, "live"); ok {
		a.Live = r.str(where+".live", x)
		if r.err == nil && !slices.Contains(AccessLive, a.Live) {
			r.fail("%s.live is not one of %v", where, AccessLive)
		}
	}
	return a
}

// metadata checks a component's @metadata [A2UI common_types.json,
// ComponentCommon]: an object with at most extensions, an object whose
// keys are identifiers, as createSurface's are. The values pass the value
// rules, which the line's read held them to already. Nothing keeps it.
func (r *reader) metadata(where string, v Value) {
	if !r.members(where, v, nil, "extensions") {
		return
	}
	ex, ok := get(v, "extensions")
	if !ok {
		return
	}
	if ex.Kind != Object {
		r.fail("%s.extensions is not an object", where)
		return
	}
	for _, x := range ex.O {
		if !validExtensionKey(x.K) {
			r.fail("%s: an extension key %.64q that is not an identifier", where, x.K)
			return
		}
	}
}

// wholeCount says whether n is a whole number of at least 1: a
// PropDef.Whole's value, such as a Slider's steps [A2UI Slider.steps].
func wholeCount(n float64) bool { return n >= 1 && n == math.Trunc(n) && !math.IsInf(n, 0) }

// literalKind is the type of a literal of each kind that holds one
// (ui.md §4.2, "The value of a prop").
var literalKind = map[PropKind]Kind{KString: String, KNumber: Number, KBool: Bool,
	KStringList: Array, KLitNumber: Number, KLitBool: Bool}

// typedDyn reads a dynamic property of the kind k, whose literal must be
// of its type. A KStringList's literal is a list of strings; ui/tlv
// already bounds it to MaxItems.
func (r *reader) typedDyn(k PropKind, where string, v Value) Dyn {
	d := r.propDyn(where, v)
	if r.err != nil {
		return d
	}
	if d.Call != nil {
		if err := checkCall(d.Call, literalKind[k], 1); err != nil {
			r.fail("%s: %v", where, err)
		}
		return d
	}
	if d.Bound {
		return d
	}
	if v.Kind != literalKind[k] || k == KStringList && !stringList(v) {
		r.fail("%s is a literal of the wrong type", where)
	}
	return d
}

// stringList says whether v is a list of strings.
func stringList(v Value) bool {
	for _, e := range v.A {
		if e.Kind != String {
			return false
		}
	}
	return v.Kind == Array
}

// pairs reads a list of lo to hi objects, each with exactly the members a,
// a DynamicString, and b, which text reads: the options of a KOptions or
// the tabs of a KTabs.
func (r *reader) pairs(where string, v Value, lo, hi int, a, b string, text func(string, Value) string) []Pair {
	if v.Kind != Array || len(v.A) < lo || len(v.A) > hi {
		r.fail("%s is not a list of %d to %d", where, lo, hi)
		return nil
	}
	ps := make([]Pair, 0, len(v.A))
	for _, x := range v.A {
		if !r.members(where, x, []string{a, b}) {
			return nil
		}
		ps = append(ps, Pair{Label: r.typedDyn(KString, where+"."+a, member(x, a)), Text: text(where+"."+b, member(x, b))})
	}
	return ps
}

// checks reads A2UI's @checks [A2UI common_types.json, CheckRule]: at
// most MaxChecks checks, each a condition, a binding or a call that
// gives a boolean, and an optional message.
func (r *reader) checks(where string, v Value) []Pair {
	if v.Kind != Array || len(v.A) > MaxChecks {
		r.fail("%s is not a list of at most %d checks", where, MaxChecks)
		return nil
	}
	ps := make([]Pair, 0, len(v.A))
	for _, x := range v.A {
		if !r.members(where, x, []string{"condition"}, "message") {
			return nil
		}
		cond := member(x, "condition")
		if cond.Kind != Object {
			r.fail("%s: a condition is not a binding or a call", where)
			return nil
		}
		d := r.propDyn(where, cond)
		if d.Call != nil && r.err == nil {
			if err := checkCall(d.Call, Bool, 1); err != nil {
				r.fail("%s: %v", where, err)
			}
		}
		p := Pair{Label: d}
		if m, ok := get(x, "message"); ok {
			p.Text = r.str(where+".message", m)
		}
		ps = append(ps, p)
	}
	return ps
}

// icon reads an Icon's name [A2UI Icon.name]: a name of pd's list, an
// object {svgPath} whose value is a DynamicString, or a binding to a
// name. A literal svgPath must parse within svgpath's bounds, so that
// the owner learns at once why a path does not draw. A bound name or path
// is checked where it is drawn: a value there that is not a name, or not
// a path, draws nothing (internal/gui/view).
func (r *reader) icon(pd *PropDef, where string, v Value) (Dyn, string) {
	switch {
	case v.Kind == String:
		if !slices.Contains(pd.Enum, v.S) {
			r.fail("%s is not an icon name", where)
		}
		return Dyn{Lit: v}, ""
	case v.Kind == Object:
		if _, ok := get(v, IconSVGPath); !ok {
			return r.dyn(where, v), "" // a binding, and nothing else
		}
		if !r.members(where, v, []string{IconSVGPath}) {
			return Dyn{}, ""
		}
		d := r.typedDyn(KString, where+"."+IconSVGPath, member(v, IconSVGPath))
		if r.err == nil && !d.Bound && d.Call == nil {
			if err := checkSVGPath(d.Lit.S); err != nil {
				r.fail("%s.%s: %v", where, IconSVGPath, err)
			}
		}
		return d, IconSVGPath
	}
	r.fail("%s is not an icon name, an svgPath or a binding", where)
	return Dyn{}, ""
}

// checkSVGPath holds a literal svgPath to SVG's path grammar and to
// svgpath's bounds (MaxSVGPath, ui.md §15).
func checkSVGPath(s string) error {
	_, err := svgpath.Parse(s)
	return err
}

// propDyn reads a dynamic property: a call, a binding, or a literal that
// is not an object. The caller holds a call to checkCall.
func (r *reader) propDyn(where string, v Value) Dyn {
	if _, ok := get(v, "@call"); ok && v.Kind == Object {
		return Dyn{Call: r.call(where, v)}
	}
	return r.dyn(where, v)
}

// call reads A2UI's FunctionCall, {"@call": name, "args": {...}} [A2UI
// common_types.json], into the model: a function of the table, and its
// arguments by their parameters' names. checkCall then holds it to the
// rules, as it holds a call from the wire. A2UI's catalogId names
// mosey's catalog or the basic one, which have the same functions (§3.7
// of docs/plans/base-catalog-and-themes.md). The system function @index
// belongs to no catalog, so it needs no default, and its args are
// optional [A2UI common_types.json, IndexSystemFunction] (B27).
func (r *reader) call(where string, v Value) *Call {
	if v.Kind != Object {
		r.fail("%s is not an object", where)
		return nil
	}
	name := r.str(where, member(v, "@call"))
	def, ok := LookupFunction(name)
	required := []string{"@call", "args"}
	if ok && def.System {
		required = required[:1]
	}
	if !r.members(where, v, required, "catalogId", "args") {
		return nil
	}
	ref := r.catalog(where, v, "catalogId", true)
	if r.err != nil {
		return nil
	}
	if !ok {
		r.fail("%s calls %.64q, which is not a function of the catalog", where, name)
		return nil
	}
	if ref == NoCatalog && !def.System {
		r.needs |= NeedsDefault
	}
	args, has := get(v, "args")
	if !has {
		args = emptyObject()
	}
	if args.Kind != Object {
		r.fail("%s: the args of %s are not an object", where, name)
		return nil
	}
	c := &Call{Fn: def.Code, Args: make([]Arg, 0, min(len(args.O), MaxCallArgs))}
	for _, m := range args.O {
		pd, ok := def.Param(m.K)
		if !ok {
			r.fail("%s: %s has no parameter %.64q", where, name, m.K)
			return nil
		}
		a := Arg{Index: pd.Index}
		if pd.Type == ArgBools {
			if m.V.Kind != Array {
				r.fail("%s: %s.%s is not a list", where, name, m.K)
				return nil
			}
			a.List = make([]Dyn, 0, min(len(m.V.A), MaxCallArgs))
			for _, x := range m.V.A {
				a.List = append(a.List, r.argDyn(where, x))
			}
		} else {
			a.Value = r.argDyn(where, m.V)
		}
		c.Args = append(c.Args, a)
	}
	slices.SortFunc(c.Args, func(a, b Arg) int { return int(a.Index) - int(b.Index) })
	return c
}

// argDyn reads one argument of a call: a call, a binding, or a literal.
func (r *reader) argDyn(where string, v Value) Dyn {
	if v.Kind == Object {
		return r.propDyn(where, v)
	}
	return Dyn{Lit: v}
}

// dyn reads a binding {"@path": p}, or a literal that is not an object,
// which is all that an action's context takes (ui.md §7): any other
// object is refused, a call too.
func (r *reader) dyn(where string, v Value) Dyn {
	if v.Kind != Object {
		return Dyn{Lit: v}
	}
	p, ok := get(v, "@path")
	if !ok || len(v.O) != 1 || p.Kind != String {
		r.fail("%s is an object that is not a binding", where)
		return Dyn{}
	}
	if err := checkBindingPath(p.S); err != nil {
		r.fail("%s: %v", where, err)
	}
	return Dyn{Bound: true, Path: p.S}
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
	ids := make([]string, 0, len(v.A))
	for _, x := range v.A {
		ids = append(ids, r.id(where, x))
	}
	return Children{IDs: ids}
}

// action reads A2UI's Action (ui.md §7) in one of its two forms [A2UI
// common_types.json, Action]. The event form has a name in the id
// grammar, and a context whose values are literals, bindings or calls
// [A2UI DynamicValue]. A literal is not null, and a literal object has no
// member whose name starts with one "@", as A2UI's schema says, so that a
// binding is never read as a literal. A call is held to checkCall as a
// DynamicValue, any value (B24). The functionCall form is one call, held
// to checkCall in the place of an action, which takes every return type
// (inAction): the client runs it at the press [A2UI a2ui_protocol.md,
// "Local actions"].
func (r *reader) action(v Value) Action {
	if v.Kind == Object && hasMember(v, "functionCall") {
		if !r.members("an action", v, []string{"functionCall"}) {
			return Action{}
		}
		c := r.call("an action's functionCall", member(v, "functionCall"))
		if r.err != nil {
			return Action{}
		}
		if err := checkCall(c, inAction, 1); err != nil {
			r.fail("an action's functionCall: %v", err)
			return Action{}
		}
		return Action{Call: c}
	}
	if !r.members("an action", v, []string{"event"}) {
		return Action{}
	}
	ev := member(v, "event")
	if !r.members("an action's event", ev, []string{"name"}, "context", "userMessage") {
		return Action{}
	}
	a := Action{Name: r.id("an action's name", member(ev, "name"))}
	if m, ok := get(ev, "userMessage"); ok {
		// A DynamicString, which the renderer resolves at the press, as a
		// context value [A2UI Action.event.userMessage] (B36).
		d := r.typedDyn(KString, "an action's userMessage", m)
		a.UserMessage = &d
	}
	ctx, ok := get(ev, "context")
	if !ok {
		return a
	}
	if ctx.Kind != Object {
		r.fail("an action's context is not an object")
		return Action{}
	}
	a.Context = make([]ContextEntry, 0, len(ctx.O))
	for _, m := range ctx.O {
		e := ContextEntry{Key: m.K}
		switch {
		case m.V.Kind == Null:
			r.fail("a context value is null")
		case m.V.Kind == Object && hasMember(m.V, "@call"):
			e.Value = Dyn{Call: r.call("a context value", m.V)}
			if r.err == nil {
				if err := checkCall(e.Value.Call, Null, 1); err != nil {
					r.fail("a context value: %v", err)
				}
			}
		case m.V.Kind == Object && hasBindingKey(m.V):
			e.Value = r.dyn("a context value", m.V)
		default:
			// The literal is a member of the context object that the event
			// carries, and a2ui.Events holds that object to MaxDepth (ui.md
			// §6). So the literal is checked as a member of an object, by
			// ui/tlv's one depth rule: a literal of MaxDepth levels, which
			// would make every press an event that is refused, is refused
			// here. The depth of a resolved binding is the renderer's, at
			// the press (ui.md §6).
			if err := ObjectOf(M(m.K, m.V)).Check(); err != nil {
				r.fail("a context value: %v", err)
			}
			e.Value = Dyn{Lit: m.V}
		}
		a.Context = append(a.Context, e)
	}
	return a
}

// hasMember says whether the object v has a member of the name k.
func hasMember(v Value, k string) bool {
	_, ok := get(v, k)
	return ok
}

// hasBindingKey says whether an object has a member whose name is "@" or
// starts with "@" then not "@": the names that A2UI keeps for bindings and
// calls [A2UI common_types.json, DynamicValue].
func hasBindingKey(v Value) bool {
	for _, m := range v.O {
		if m.K == "@" || strings.HasPrefix(m.K, "@") && !strings.HasPrefix(m.K, "@@") {
			return true
		}
	}
	return false
}

// AppendJSON appends m as one A2UI line, its LF included, in compact JSON:
// no white space between tokens and no escape that JSON does not need, as
// the catalog's documentation asks of owners (ui.md §10). The members come
// in one fixed order, and a value's members sorted, so a message has one
// form. CheckJSONLine reads the line back to an equal message.
func (m *Message) AppendJSON(b []byte) []byte {
	b = append(b, `{"version":"`+uisock.Version+`","`...)
	switch m.Kind {
	case CreateSurface:
		b = append(b, typeCreateSurface+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
		if m.Catalog != NoCatalog {
			b = append(b, `,"catalogId":`...)
			b = appendString(b, m.Catalog.id())
		}
		if m.SendDataModel {
			b = append(b, `,"sendDataModel":true`...)
		}
		if len(m.Components) > 0 {
			b = append(b, `,"components":`...)
			b = appendComponents(b, m.Components, m.Needs)
		}
		b = append(b, `,"dataModel":`...)
		b = appendValue(b, m.Data)
		if m.Group != "" || m.Label != "" || len(m.Keys) > 0 || m.FrameOff || m.Mode != "" {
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
					// A call of a key names mosey's catalog where the
					// needs allow it, as a component's does
					// (appendComponents), so that the line reads back
					// with the same needs.
					b = appendAction(b, k.Action, m.Needs&NeedsDefault == 0)
				}
				b = append(b, '}')
			}
			if m.Label != "" {
				sep("mosey_label")
				b = appendString(b, m.Label)
			}
			if m.Mode != "" {
				sep("mosey_mode")
				b = appendString(b, m.Mode)
			}
			b = append(b, "}}"...)
		}
	case UpdateComponents:
		b = append(b, typeUpdateComponents+`":{"surfaceId":`...)
		b = appendString(b, m.SurfaceID)
		b = append(b, `,"components":`...)
		b = appendComponents(b, m.Components, m.Needs)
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
	return append(b, "}}\n"...)
}

// appendComponents appends cs. The model keeps only what the items need
// of the surface's default catalog (Message.Needs), not each item's own
// id, so the JSON gives each item mosey's id where needs allows it: it
// then reads back with the same needs, and so as the same message.
func appendComponents(b []byte, cs []Component, needs CatalogNeeds) []byte {
	tagCalls := needs&NeedsDefault == 0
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
		if tagCalls || def.Mosey && needs&NeedsMosey == 0 {
			b = append(b, `,"@catalogId":`...)
			b = appendString(b, CatalogID)
		}
		for _, p := range c.Props {
			pd, _ := def.PropByIndex(p.Index)
			b = append(b, ',')
			b = appendString(b, pd.Name)
			b = append(b, ':')
			b = appendProp(b, pd, p, tagCalls)
		}
		b = append(b, '}')
	}
	return append(b, ']')
}

// appendProp appends p; with tag, each call names mosey's catalog.
func appendProp(b []byte, pd *PropDef, p Prop, tag bool) []byte {
	switch pd.Kind {
	case KEnum, KChild, KGroup:
		return appendString(b, p.Text)
	case KOptions:
		return appendPairs(b, p.Pairs, "label", "value", tag)
	case KTabs:
		return appendPairs(b, p.Pairs, "title", "child", tag)
	case KImage:
		return appendString(b, p.Image.DataURL())
	case KIcon:
		if p.Text != IconSVGPath {
			return appendDyn(b, p.Dyn, tag)
		}
		b = append(b, `{"`+IconSVGPath+`":`...)
		b = appendDyn(b, p.Dyn, tag)
		return append(b, '}')
	case KChecks:
		b = append(b, '[')
		for i, c := range p.Pairs {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, `{"condition":`...)
			b = appendDyn(b, c.Label, tag)
			if c.Text != "" {
				b = append(b, `,"message":`...)
				b = appendString(b, c.Text)
			}
			b = append(b, '}')
		}
		return append(b, ']')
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
		return appendAction(b, p.Action, tag)
	case KAccess:
		return appendAccess(b, p.Access, tag)
	}
	return appendDyn(b, p.Dyn, tag)
}

// appendAccess appends @accessibility, its members in name order.
func appendAccess(b []byte, a *Access, tag bool) []byte {
	b = append(b, '{')
	sep := false
	dyn := func(k string, d *Dyn) {
		if d == nil {
			return
		}
		if sep {
			b = append(b, ',')
		}
		b = appendString(b, k)
		b = append(b, ':')
		b = appendDyn(b, *d, tag)
		sep = true
	}
	dyn("description", a.Description)
	dyn("hidden", a.Hidden)
	dyn("label", a.Label)
	if a.Live != "" {
		if sep {
			b = append(b, ',')
		}
		b = append(b, `"live":`...)
		b = appendString(b, a.Live)
	}
	return append(b, '}')
}

// appendPairs appends a list of pairs as objects of the members a, the
// label, and b, the text.
func appendPairs(b []byte, ps []Pair, a, t string, tag bool) []byte {
	b = append(b, '[')
	for i, p := range ps {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, `{"`+a+`":`...)
		b = appendDyn(b, p.Label, tag)
		b = append(b, `,"`+t+`":`...)
		b = appendString(b, p.Text)
		b = append(b, '}')
	}
	return append(b, ']')
}

func appendDyn(b []byte, d Dyn, tag bool) []byte {
	if d.Call != nil {
		return appendCall(b, d.Call, tag)
	}
	if d.Bound {
		b = append(b, `{"@path":`...)
		b = appendString(b, d.Path)
		return append(b, '}')
	}
	return appendValue(b, d.Lit)
}

// appendCall appends a call as A2UI's FunctionCall, its arguments in
// the order of their parameters. c passed checkCall, so its function and
// parameters are in the table. With tag, it and each call in its
// arguments name mosey's catalog.
func appendCall(b []byte, c *Call, tag bool) []byte {
	def, _ := LookupFunctionCode(c.Fn)
	b = append(b, `{"@call":`...)
	b = appendString(b, def.Name)
	if tag && !def.System {
		b = append(b, `,"catalogId":`...)
		b = appendString(b, CatalogID)
	}
	b = append(b, `,"args":{`...)
	for i, a := range c.Args {
		if i > 0 {
			b = append(b, ',')
		}
		pd, _ := def.ParamByIndex(a.Index)
		b = appendString(b, pd.Name)
		b = append(b, ':')
		if pd.Type != ArgBools {
			b = appendDyn(b, a.Value, tag)
			continue
		}
		b = append(b, '[')
		for j, d := range a.List {
			if j > 0 {
				b = append(b, ',')
			}
			b = appendDyn(b, d, tag)
		}
		b = append(b, ']')
	}
	return append(b, "}}"...)
}

func appendAction(b []byte, a Action, tag bool) []byte {
	if a.Call != nil {
		b = append(b, `{"functionCall":`...)
		b = appendCall(b, a.Call, tag)
		return append(b, '}')
	}
	b = append(b, `{"event":{"name":`...)
	b = appendString(b, a.Name)
	if a.UserMessage != nil {
		b = append(b, `,"userMessage":`...)
		b = appendDyn(b, *a.UserMessage, tag)
	}
	if len(a.Context) > 0 {
		b = append(b, `,"context":{`...)
		for i, e := range a.Context {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, e.Key)
			b = append(b, ':')
			b = appendDyn(b, e.Value, tag)
		}
		b = append(b, '}')
	}
	return append(b, "}}"...)
}

// AppendValueJSON appends v as compact JSON, its object members in their
// sorted order.
func AppendValueJSON(b []byte, v Value) []byte { return appendValue(b, v) }

func appendValue(b []byte, v Value) []byte {
	switch v.Kind {
	case Bool:
		return strconv.AppendBool(b, v.B)
	case Number:
		// A whole number within ±2^53 is written as an integer, as the
		// TLV writes it as an int (ui.md §4.2); -0 is 0. Any other number
		// is 'g' with the shortest digits, which reads back to the same
		// float64.
		if v.N == math.Trunc(v.N) && math.Abs(v.N) <= 1<<53 {
			return strconv.AppendInt(b, int64(v.N), 10)
		}
		return strconv.AppendFloat(b, v.N, 'g', -1, 64)
	case String:
		return appendString(b, v.S)
	case Array:
		b = append(b, '[')
		for i, e := range v.A {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendValue(b, e)
		}
		return append(b, ']')
	case Object:
		b = append(b, '{')
		for i, m := range v.O {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, m.K)
			b = append(b, ':')
			b = appendValue(b, m.V)
		}
		return append(b, '}')
	}
	return append(b, "null"...)
}

// appendString appends s as a JSON string with only the escapes that RFC
// 8259 §7 needs: the quote, the backslash and the C0 controls. It does not
// escape HTML or non-ASCII, which JSON does not need (ui.md §10).
func appendString[T string | []byte](b []byte, s T) []byte {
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
	return m.Kind == o.Kind && m.SurfaceID == o.SurfaceID && m.Catalog == o.Catalog && m.Needs == o.Needs &&
		m.SendDataModel == o.SendDataModel &&
		m.Group == o.Group && m.Label == o.Label && m.FrameOff == o.FrameOff && m.Mode == o.Mode &&
		slices.EqualFunc(m.Keys, o.Keys, func(a, b KeyBinding) bool { return a.Key == b.Key && a.Action.equal(b.Action) }) &&
		m.Data.Equal(o.Data) &&
		slices.EqualFunc(m.Components, o.Components, func(a, b Component) bool { return a.Equal(&b) }) &&
		slices.Equal(m.Path, o.Path) && m.Value.Equal(o.Value)
}
