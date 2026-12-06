// Package cborwire is A2UI messages in CBOR (RFC 8949) with integer keys:
// the same model as package tlv, in a standard self-describing format.
// The library is github.com/fxamacker/cbor/v2, set to RFC 8949 §4.2.1's
// core deterministic encoding and a strict decoder (no duplicate keys,
// no indefinite lengths, no tags, no NaN or infinity, valid UTF-8).
//
// A message is a map of one entry, {kind: body}. Body keys:
//
//	1 surface  2 catalog(uint)  3 slot  4 components  5 data  6 path
//	7 value    8 ids            9 name  10 source     11 context
//
// A component is {0: id, 1: type code, 2+i: property i}. A dynamic value
// is a plain CBOR value, or {-1: path}, or {-2: function code, -3: args}.
// Children are an array of ids or {1: componentId, 2: path}. An action
// is {1: event, 2: context} or {3: call}. An enum is its index.
package cborwire

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/fxamacker/cbor/v2"
)

var (
	em cbor.EncMode
	dm cbor.DecMode
)

func init() {
	var err error
	if em, err = cbor.CoreDetEncOptions().EncMode(); err != nil {
		panic(err)
	}
	dm, err = cbor.DecOptions{
		DupMapKey:        cbor.DupMapKeyEnforcedAPF,
		IndefLength:      cbor.IndefLengthForbidden,
		TagsMd:           cbor.TagsForbidden,
		MaxNestedLevels:  2*a2ui.MaxDepth + 16,
		MaxArrayElements: a2ui.MaxBatch,
		MaxMapPairs:      a2ui.MaxItems,
		DefaultMapType:   reflect.TypeOf(map[any]any(nil)),
		UTF8:             cbor.UTF8RejectInvalid,
		NaN:              cbor.NaNDecodeForbidden,
		Inf:              cbor.InfDecodeForbidden,
	}.DecMode()
	if err != nil {
		panic(err)
	}
}

// ErrInvalid wraps every decoding error.
var ErrInvalid = errors.New("cbor: invalid batch")

const maxSafeInt = 1 << 53

// Encode is a batch as one CBOR array.
func Encode(ms []a2ui.Message) []byte {
	a := make([]any, len(ms))
	for i := range ms {
		a[i] = message(&ms[i])
	}
	b, err := em.Marshal(a)
	if err != nil {
		panic(err)
	}
	return b
}

// EncodeOne is one message.
func EncodeOne(m *a2ui.Message) []byte {
	b, err := em.Marshal(message(m))
	if err != nil {
		panic(err)
	}
	return b
}

func message(m *a2ui.Message) any {
	b := map[int]any{1: m.Surface}
	switch m.Kind {
	case a2ui.MCreateSurface:
		b[2] = 1
		if m.Slot != "" {
			b[3] = m.Slot
		}
		if len(m.Components) > 0 {
			b[4] = comps(m.Components)
		}
		if m.Data != nil {
			b[5] = value(*m.Data)
		}
	case a2ui.MUpdateComponents:
		b[4] = comps(m.Components)
	case a2ui.MUpdateDataModel:
		if m.Path != "/" && m.Path != "" {
			b[6] = m.Path
		}
		b[7] = value(m.Value)
	case a2ui.MRemoveComponents:
		b[8] = m.IDs
	case a2ui.MAction:
		b[9], b[10] = m.Name, m.Source
		b[11] = value(a2ui.Value{Kind: a2ui.Obj, O: m.Context})
	}
	return map[int]any{int(m.Kind): b}
}

func comps(cs []a2ui.Component) []any {
	out := make([]any, len(cs))
	for i, c := range cs {
		def, _ := a2ui.Lookup(c.Type)
		o := map[int]any{0: c.ID, 1: def.Code}
		for _, p := range c.Props {
			j, pd := def.Prop(p.Name)
			o[2+j] = prop(pd, &p)
		}
		out[i] = o
	}
	return out
}

func prop(pd *a2ui.PropDef, p *a2ui.Prop) any {
	switch pd.Kind {
	case a2ui.KEnum:
		return slices.Index(pd.Enum, p.Enum)
	case a2ui.KChild:
		return p.Child
	case a2ui.KChildren:
		if p.Children.Template {
			return map[int]any{1: p.Children.Comp, 2: p.Children.Path}
		}
		if p.Children.IDs == nil {
			return []string{}
		}
		return p.Children.IDs
	case a2ui.KAction:
		if p.Action.Call != nil {
			return map[int]any{3: call(p.Action.Call)}
		}
		return map[int]any{1: p.Action.Event, 2: args(p.Action.Context)}
	default:
		return dyn(p.Dyn)
	}
}

func dyn(d a2ui.Dyn) any {
	switch d.Kind {
	case a2ui.DPath:
		return map[int]any{-1: d.Path}
	case a2ui.DCall:
		return call(d.Call)
	default:
		return value(d.Lit)
	}
}

func call(c *a2ui.Call) map[int]any {
	return map[int]any{-2: a2ui.FuncCode(c.Fn), -3: args(c.Args)}
}

func args(as []a2ui.Arg) map[string]any {
	o := map[string]any{}
	for _, a := range as {
		o[a.K] = dyn(a.V)
	}
	return o
}

func value(v a2ui.Value) any {
	switch v.Kind {
	case a2ui.Null:
		return nil
	case a2ui.Bool:
		return v.B
	case a2ui.Num:
		if v.N == math.Trunc(v.N) && math.Abs(v.N) <= maxSafeInt {
			return int64(v.N)
		}
		return v.N
	case a2ui.Str:
		return v.S
	case a2ui.Arr:
		a := make([]any, len(v.A))
		for i, e := range v.A {
			a[i] = value(e)
		}
		return a
	default:
		o := make(map[string]any, len(v.O))
		for _, f := range v.O {
			o[f.K] = value(f.V)
		}
		return o
	}
}

// Decode reads a batch. Every message it returns has passed a2ui's Check.
func Decode(b []byte) ([]a2ui.Message, error) {
	var top any
	if err := dm.Unmarshal(b, &top); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	arr, ok := top.([]any)
	if !ok || len(arr) > a2ui.MaxBatch {
		return nil, fmt.Errorf("%w: not a batch", ErrInvalid)
	}
	ms := make([]a2ui.Message, 0, len(arr))
	for _, x := range arr {
		d := &dec{}
		m := d.message(x)
		if d.err != nil {
			return nil, d.err
		}
		if err := m.Check(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		ms = append(ms, m)
	}
	return ms, nil
}

type dec struct{ err error }

func (d *dec) fail(f string, a ...any) {
	if d.err == nil {
		d.err = fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...))
	}
}

// intKey is an integer map key, or false.
func intKey(k any) (int64, bool) {
	switch k := k.(type) {
	case uint64:
		if k <= math.MaxInt32 {
			return int64(k), true
		}
	case int64:
		if k >= math.MinInt32 {
			return k, true
		}
	}
	return 0, false
}

// imap reads a map with integer keys in [lo, hi].
func (d *dec) imap(x any, lo, hi int64) map[int64]any {
	m, ok := x.(map[any]any)
	if !ok {
		d.fail("not a map")
		return nil
	}
	out := make(map[int64]any, len(m))
	for k, v := range m {
		i, ok := intKey(k)
		if !ok || i < lo || i > hi {
			d.fail("bad key %v", k)
			return nil
		}
		out[i] = v
	}
	return out
}

func (d *dec) str(x any) string {
	s, ok := x.(string)
	if !ok {
		d.fail("not a string")
	}
	return s
}

func (d *dec) uint(x any, max uint64) uint64 {
	u, ok := x.(uint64)
	if !ok || u > max {
		d.fail("not an unsigned integer up to %d", max)
		return 0
	}
	return u
}

func (d *dec) message(x any) a2ui.Message {
	top := d.imap(x, 1, int64(a2ui.MAction))
	if len(top) != 1 {
		d.fail("a message is a map of one entry")
		return a2ui.Message{}
	}
	var m a2ui.Message
	var body map[int64]any
	for k, v := range top {
		m.Kind = a2ui.MsgKind(k)
		body = d.imap(v, 1, 11)
	}
	allowed := map[a2ui.MsgKind][]int64{
		a2ui.MCreateSurface: {1, 2, 3, 4, 5}, a2ui.MUpdateComponents: {1, 4}, a2ui.MUpdateDataModel: {1, 6, 7},
		a2ui.MDeleteSurface: {1}, a2ui.MRemoveComponents: {1, 8}, a2ui.MAction: {1, 9, 10, 11},
	}[m.Kind]
	for k := range body {
		if !slices.Contains(allowed, k) {
			d.fail("key %d not allowed in message %d", k, m.Kind)
		}
	}
	m.Surface = d.str(body[1])
	switch m.Kind {
	case a2ui.MCreateSurface:
		if d.uint(body[2], 1) != 1 {
			d.fail("unknown catalog")
		}
		m.Catalog = a2ui.CatalogID
		if s, ok := body[3]; ok {
			m.Slot = d.str(s)
		}
		if c, ok := body[4]; ok {
			m.Components = d.comps(c)
		}
		if v, ok := body[5]; ok {
			dv := d.value(v, 0)
			m.Data = &dv
		}
	case a2ui.MUpdateComponents:
		m.Components = d.comps(body[4])
	case a2ui.MUpdateDataModel:
		m.Path = "/"
		if p, ok := body[6]; ok {
			m.Path = d.str(p)
			if m.Path == "/" || m.Path == "" {
				d.fail("the root path is left out")
			}
		}
		v, ok := body[7]
		if !ok {
			d.fail("value is required")
		}
		m.Value = d.value(v, 0)
	case a2ui.MRemoveComponents:
		ids, _ := body[8].([]any)
		for _, id := range ids {
			m.IDs = append(m.IDs, d.str(id))
		}
	case a2ui.MAction:
		m.Name, m.Source = d.str(body[9]), d.str(body[10])
		v := d.value(body[11], 0)
		if v.Kind != a2ui.Obj {
			d.fail("context is not a map")
		}
		m.Context = v.O
	}
	return m
}

func (d *dec) comps(x any) []a2ui.Component {
	a, ok := x.([]any)
	if !ok || len(a) > a2ui.MaxComponents {
		d.fail("components are not a list")
		return nil
	}
	var cs []a2ui.Component
	for _, e := range a {
		o := d.imap(e, 0, 2+a2ui.MaxProps)
		if d.err != nil {
			return nil
		}
		def, ok := a2ui.LookupCode(d.uint(o[1], 1<<16))
		if !ok {
			d.fail("unknown component")
			return nil
		}
		c := a2ui.Component{ID: d.str(o[0]), Type: def.Name}
		for k := range o {
			if k >= 2 && int(k-2) >= len(def.Props) {
				d.fail("%s has no property %d", def.Name, k-2)
				return nil
			}
		}
		for i := range def.Props {
			if v, ok := o[int64(2+i)]; ok {
				c.Props = append(c.Props, d.prop(&def.Props[i], v))
			}
		}
		cs = append(cs, c)
	}
	return cs
}

func (d *dec) prop(pd *a2ui.PropDef, x any) a2ui.Prop {
	p := a2ui.Prop{Name: pd.Name}
	switch pd.Kind {
	case a2ui.KEnum:
		p.Enum = pd.Enum[d.uint(x, uint64(len(pd.Enum)-1))]
	case a2ui.KChild:
		p.Child = d.str(x)
	case a2ui.KChildren:
		if a, ok := x.([]any); ok {
			for _, id := range a {
				p.Children.IDs = append(p.Children.IDs, d.str(id))
			}
		} else {
			o := d.imap(x, 1, 2)
			p.Children = a2ui.Children{Template: true, Comp: d.str(o[1]), Path: d.str(o[2])}
		}
	case a2ui.KAction:
		o := d.imap(x, 1, 3)
		if c, ok := o[3]; ok {
			if len(o) != 1 {
				d.fail("a call action has one key")
			}
			p.Action.Call = d.call(d.imap(c, -3, -2), 0)
		} else {
			p.Action.Event = d.str(o[1])
			p.Action.Context = d.args(o[2], 0)
		}
	default:
		p.Dyn = d.dyn(x, 0)
	}
	return p
}

func (d *dec) dyn(x any, depth int) a2ui.Dyn {
	if depth > a2ui.MaxDepth {
		d.fail("too deep")
		return a2ui.Dyn{}
	}
	if m, ok := x.(map[any]any); ok && len(m) > 0 {
		for k := range m {
			if _, isInt := intKey(k); isInt {
				o := d.imap(x, -3, -1)
				if p, ok := o[-1]; ok {
					if len(o) != 1 {
						d.fail("a path has one key")
					}
					return a2ui.Dyn{Kind: a2ui.DPath, Path: d.str(p)}
				}
				return a2ui.Dyn{Kind: a2ui.DCall, Call: d.call(o, depth+1)}
			}
			break
		}
	}
	return a2ui.Dyn{Kind: a2ui.DLit, Lit: d.value(x, 0)}
}

func (d *dec) call(o map[int64]any, depth int) *a2ui.Call {
	if _, ok := o[-1]; ok {
		d.fail("a call has no path")
	}
	fn := d.uint(o[-2], uint64(len(a2ui.Functions)-1))
	if fn == 0 {
		d.fail("unknown function")
		return nil
	}
	return &a2ui.Call{Fn: a2ui.Functions[fn], Args: d.args(o[-3], depth)}
}

func (d *dec) args(x any, depth int) []a2ui.Arg {
	m, ok := x.(map[any]any)
	if !ok || len(m) > a2ui.MaxProps {
		d.fail("arguments are not a map")
		return nil
	}
	var as []a2ui.Arg
	for k, v := range m {
		as = append(as, a2ui.Arg{K: d.str(k), V: d.dyn(v, depth)})
	}
	slices.SortFunc(as, func(a, b a2ui.Arg) int { return strings.Compare(a.K, b.K) })
	return as
}

func (d *dec) value(x any, depth int) a2ui.Value {
	if depth > a2ui.MaxDepth {
		d.fail("too deep")
		return a2ui.Value{}
	}
	switch x := x.(type) {
	case nil:
		return a2ui.NullV()
	case bool:
		return a2ui.BoolV(x)
	case uint64:
		if x > maxSafeInt {
			d.fail("integer out of range")
		}
		return a2ui.NumV(float64(x))
	case int64:
		if x < -maxSafeInt {
			d.fail("integer out of range")
		}
		return a2ui.NumV(float64(x))
	case float64:
		if x == math.Trunc(x) && math.Abs(x) <= maxSafeInt {
			d.fail("an integral float is an integer")
		}
		return a2ui.NumV(x)
	case string:
		return a2ui.StrV(x)
	case []any:
		a := make([]a2ui.Value, len(x))
		for i, e := range x {
			a[i] = d.value(e, depth+1)
		}
		return a2ui.Value{Kind: a2ui.Arr, A: a}
	case map[any]any:
		fs := make([]a2ui.Field, 0, len(x))
		for k, v := range x {
			fs = append(fs, a2ui.Field{K: d.str(k), V: d.value(v, depth+1)})
		}
		return a2ui.ObjV(fs...)
	}
	d.fail("unexpected %T", x)
	return a2ui.Value{}
}
