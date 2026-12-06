// Package tlv is a hand-written binary form of A2UI messages, in the
// style of mosey's other wire formats (userinput, screen): each message
// is a kind byte, a varint length and a body, so a receiver steps over a
// kind it does not know if bit 7 says it may (versioning.md §3). Inside a
// body, fields are positional; names are the catalog's numbers.
//
// The form is canonical: one model has one encoding, so a decoder that
// accepts b and re-encodes it gets b back. The fuzz target holds it to
// that, and to "a rejected batch changes no state".
//
//	batch    = record*
//	record   = kind:u8 len:uvarint body
//	create   (1) = surface:str catalog:uvarint slot:str hasData:u8 [data:value] comps
//	update   (2) = surface:str comps
//	data     (3) = surface:str path:str value
//	delete   (4) = surface:str
//	remove   (5) = surface:str n:uvarint id:str*n
//	action   (6) = surface:str name:str source:str context:value(object)
//	comps    = n:uvarint comp*n
//	comp     = id:str type:uvarint n:uvarint (prop:uvarint propval)*n, props increasing
//	propval  = by the catalog's kind: dyn | enum:uvarint | child:str | children | action
//	children = 0 n:uvarint id:str*n | 1 comp:str path:str
//	action   = 0 event:str args | 1 call
//	dyn      = value | 8 path:str | 9 call
//	call     = fn:uvarint args
//	args     = n:uvarint (key:str dyn)*n, keys increasing
//	value    = 0 null | 1 false | 2 true | 3 int:zigzag | 4 float:f64le
//	         | 5 str | 6 n:uvarint value*n | 7 n:uvarint (key:str value)*n
//	str      = len:uvarint utf8
//
// An integral number within ±2^53 is always an int; the float form is for
// the rest. Every varint is minimal.
package tlv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
)

const (
	kindIgnorable = 0x80
	catalogMosey  = 1
	maxSafeInt    = 1 << 53
)

// ErrInvalid wraps every decoding error.
var ErrInvalid = errors.New("tlv: invalid batch")

// Encode is the batch's encoding.
func Encode(ms []a2ui.Message) []byte {
	var out []byte
	for i := range ms {
		out = AppendMessage(out, &ms[i])
	}
	return out
}

// AppendMessage appends one record.
func AppendMessage(out []byte, m *a2ui.Message) []byte {
	var b []byte
	b = str(b, m.Surface)
	switch m.Kind {
	case a2ui.MCreateSurface:
		b = binary.AppendUvarint(b, catalogMosey)
		b = str(b, m.Slot)
		if m.Data != nil {
			b = append(b, 1)
			b = value(b, *m.Data)
		} else {
			b = append(b, 0)
		}
		b = comps(b, m.Components)
	case a2ui.MUpdateComponents:
		b = comps(b, m.Components)
	case a2ui.MUpdateDataModel:
		p := m.Path
		if p == "" {
			p = "/"
		}
		b = str(b, p)
		b = value(b, m.Value)
	case a2ui.MDeleteSurface:
	case a2ui.MRemoveComponents:
		b = binary.AppendUvarint(b, uint64(len(m.IDs)))
		for _, id := range m.IDs {
			b = str(b, id)
		}
	case a2ui.MAction:
		b = str(b, m.Name)
		b = str(b, m.Source)
		b = value(b, a2ui.Value{Kind: a2ui.Obj, O: m.Context})
	}
	out = append(out, byte(m.Kind))
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}

func str(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func comps(b []byte, cs []a2ui.Component) []byte {
	b = binary.AppendUvarint(b, uint64(len(cs)))
	for _, c := range cs {
		def, _ := a2ui.Lookup(c.Type)
		b = str(b, c.ID)
		b = binary.AppendUvarint(b, def.Code)
		b = binary.AppendUvarint(b, uint64(len(c.Props)))
		for _, p := range c.Props {
			i, pd := def.Prop(p.Name)
			b = binary.AppendUvarint(b, uint64(i))
			b = prop(b, pd, &p)
		}
	}
	return b
}

func prop(b []byte, pd *a2ui.PropDef, p *a2ui.Prop) []byte {
	switch pd.Kind {
	case a2ui.KEnum:
		for i, e := range pd.Enum {
			if e == p.Enum {
				return binary.AppendUvarint(b, uint64(i))
			}
		}
		panic("enum not in catalog")
	case a2ui.KChild:
		return str(b, p.Child)
	case a2ui.KChildren:
		if p.Children.Template {
			b = append(b, 1)
			b = str(b, p.Children.Comp)
			return str(b, p.Children.Path)
		}
		b = append(b, 0)
		b = binary.AppendUvarint(b, uint64(len(p.Children.IDs)))
		for _, id := range p.Children.IDs {
			b = str(b, id)
		}
		return b
	case a2ui.KAction:
		if p.Action.Call != nil {
			b = append(b, 1)
			return call(b, p.Action.Call)
		}
		b = append(b, 0)
		b = str(b, p.Action.Event)
		return args(b, p.Action.Context)
	default:
		return dyn(b, p.Dyn)
	}
}

func dyn(b []byte, d a2ui.Dyn) []byte {
	switch d.Kind {
	case a2ui.DPath:
		b = append(b, 8)
		return str(b, d.Path)
	case a2ui.DCall:
		b = append(b, 9)
		return call(b, d.Call)
	default:
		return value(b, d.Lit)
	}
}

func call(b []byte, c *a2ui.Call) []byte {
	b = binary.AppendUvarint(b, a2ui.FuncCode(c.Fn))
	return args(b, c.Args)
}

func args(b []byte, as []a2ui.Arg) []byte {
	b = binary.AppendUvarint(b, uint64(len(as)))
	for _, a := range as {
		b = str(b, a.K)
		b = dyn(b, a.V)
	}
	return b
}

func value(b []byte, v a2ui.Value) []byte {
	switch v.Kind {
	case a2ui.Null:
		return append(b, 0)
	case a2ui.Bool:
		if v.B {
			return append(b, 2)
		}
		return append(b, 1)
	case a2ui.Num:
		if v.N == math.Trunc(v.N) && math.Abs(v.N) <= maxSafeInt {
			b = append(b, 3)
			return binary.AppendVarint(b, int64(v.N))
		}
		b = append(b, 4)
		return binary.LittleEndian.AppendUint64(b, math.Float64bits(v.N))
	case a2ui.Str:
		b = append(b, 5)
		return str(b, v.S)
	case a2ui.Arr:
		b = append(b, 6)
		b = binary.AppendUvarint(b, uint64(len(v.A)))
		for _, e := range v.A {
			b = value(b, e)
		}
		return b
	default:
		b = append(b, 7)
		b = binary.AppendUvarint(b, uint64(len(v.O)))
		for _, f := range v.O {
			b = str(b, f.K)
			b = value(b, f.V)
		}
		return b
	}
}

// Decode reads a batch. It returns how many ignorable records it skipped.
// Every message it returns has passed a2ui's Check.
func Decode(b []byte) (ms []a2ui.Message, skipped int, err error) {
	for len(b) > 0 {
		if len(ms)+skipped >= a2ui.MaxBatch {
			return nil, 0, fmt.Errorf("%w: more than %d records", ErrInvalid, a2ui.MaxBatch)
		}
		kind := b[0]
		n, w := binary.Uvarint(b[1:])
		if w <= 0 || w != uvarintLen(n) || n > uint64(len(b)-1-w) {
			return nil, 0, fmt.Errorf("%w: bad record length", ErrInvalid)
		}
		body := b[1+w : 1+w+int(n)]
		b = b[1+w+int(n):]
		if kind&kindIgnorable != 0 {
			skipped++
			continue
		}
		d := &dec{b: body}
		m := d.message(a2ui.MsgKind(kind))
		if d.err == nil && len(d.b) != 0 {
			d.fail("%d bytes after the message", len(d.b))
		}
		if d.err != nil {
			return nil, 0, d.err
		}
		if err := m.Check(); err != nil {
			return nil, 0, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		ms = append(ms, m)
	}
	return ms, skipped, nil
}

func uvarintLen(n uint64) int {
	return len(binary.AppendUvarint(nil, n))
}

type dec struct {
	b   []byte
	err error
}

func (d *dec) fail(f string, a ...any) {
	if d.err == nil {
		d.err = fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...))
		d.b = nil
	}
}

func (d *dec) byte() byte {
	if len(d.b) == 0 {
		d.fail("truncated")
		return 0
	}
	c := d.b[0]
	d.b = d.b[1:]
	return c
}

// uv reads a minimal uvarint no larger than max.
func (d *dec) uv(max uint64) uint64 {
	n, w := binary.Uvarint(d.b)
	if w <= 0 || w != uvarintLen(n) {
		d.fail("bad varint")
		return 0
	}
	if n > max {
		d.fail("%d is over %d", n, max)
		return 0
	}
	d.b = d.b[w:]
	return n
}

func (d *dec) str() string {
	n := d.uv(a2ui.MaxString)
	if n > uint64(len(d.b)) {
		d.fail("string runs past the end")
		return ""
	}
	s := d.b[:n]
	if !utf8.Valid(s) {
		d.fail("string is not UTF-8")
		return ""
	}
	d.b = d.b[n:]
	return string(s)
}

func (d *dec) message(k a2ui.MsgKind) a2ui.Message {
	m := a2ui.Message{Kind: k, Surface: d.str()}
	switch k {
	case a2ui.MCreateSurface:
		if d.uv(catalogMosey) != catalogMosey {
			d.fail("unknown catalog")
		}
		m.Catalog = a2ui.CatalogID
		m.Slot = d.str()
		switch d.byte() {
		case 0:
		case 1:
			v := d.value(0)
			m.Data = &v
		default:
			d.fail("bad data flag")
		}
		m.Components = d.comps()
	case a2ui.MUpdateComponents:
		m.Components = d.comps()
	case a2ui.MUpdateDataModel:
		m.Path = d.str()
		if m.Path == "" {
			d.fail("the root path is \"/\"")
		}
		m.Value = d.value(0)
	case a2ui.MDeleteSurface:
	case a2ui.MRemoveComponents:
		n := d.uv(a2ui.MaxComponents)
		for range n {
			m.IDs = append(m.IDs, d.str())
		}
	case a2ui.MAction:
		m.Name = d.str()
		m.Source = d.str()
		v := d.value(0)
		if v.Kind != a2ui.Obj {
			d.fail("action context is not an object")
		}
		m.Context = v.O
	default:
		d.fail("unknown critical kind %d", k)
	}
	return m
}

func (d *dec) comps() []a2ui.Component {
	n := d.uv(a2ui.MaxComponents)
	var cs []a2ui.Component
	for range n {
		if d.err != nil {
			return nil
		}
		c := a2ui.Component{ID: d.str()}
		def, ok := a2ui.LookupCode(d.uv(1 << 16))
		if !ok {
			d.fail("unknown component")
			return nil
		}
		c.Type = def.Name
		np := d.uv(uint64(len(def.Props)))
		last := -1
		for range np {
			i := int(d.uv(uint64(len(def.Props) - 1)))
			if d.err != nil {
				return nil
			}
			if i <= last {
				d.fail("properties not increasing")
				return nil
			}
			last = i
			c.Props = append(c.Props, d.prop(&def.Props[i]))
		}
		cs = append(cs, c)
	}
	return cs
}

func (d *dec) prop(pd *a2ui.PropDef) a2ui.Prop {
	p := a2ui.Prop{Name: pd.Name}
	switch pd.Kind {
	case a2ui.KEnum:
		p.Enum = pd.Enum[d.uv(uint64(len(pd.Enum)-1))]
	case a2ui.KChild:
		p.Child = d.str()
	case a2ui.KChildren:
		switch d.byte() {
		case 0:
			n := d.uv(a2ui.MaxItems)
			for range n {
				if d.err != nil {
					break
				}
				p.Children.IDs = append(p.Children.IDs, d.str())
			}
		case 1:
			p.Children = a2ui.Children{Template: true, Comp: d.str(), Path: d.str()}
		default:
			d.fail("bad child list")
		}
	case a2ui.KAction:
		switch d.byte() {
		case 0:
			p.Action.Event = d.str()
			p.Action.Context = d.args(0)
		case 1:
			p.Action.Call = d.call(0)
		default:
			d.fail("bad action")
		}
	default:
		p.Dyn = d.dyn(0)
	}
	return p
}

func (d *dec) dyn(depth int) a2ui.Dyn {
	if depth > a2ui.MaxDepth {
		d.fail("too deep")
		return a2ui.Dyn{}
	}
	if len(d.b) > 0 {
		switch d.b[0] {
		case 8:
			d.byte()
			return a2ui.Dyn{Kind: a2ui.DPath, Path: d.str()}
		case 9:
			d.byte()
			return a2ui.Dyn{Kind: a2ui.DCall, Call: d.call(depth + 1)}
		}
	}
	return a2ui.Dyn{Kind: a2ui.DLit, Lit: d.value(0)}
}

func (d *dec) call(depth int) *a2ui.Call {
	fn := d.uv(uint64(len(a2ui.Functions) - 1))
	if fn == 0 {
		d.fail("unknown function")
		return nil
	}
	return &a2ui.Call{Fn: a2ui.Functions[fn], Args: d.args(depth)}
}

func (d *dec) args(depth int) []a2ui.Arg {
	n := d.uv(a2ui.MaxProps)
	var as []a2ui.Arg
	for range n {
		if d.err != nil {
			return nil
		}
		as = append(as, a2ui.Arg{K: d.str(), V: d.dyn(depth)})
	}
	return as
}

func (d *dec) value(depth int) a2ui.Value {
	if depth > a2ui.MaxDepth {
		d.fail("too deep")
		return a2ui.Value{}
	}
	switch t := d.byte(); t {
	case 0:
		return a2ui.NullV()
	case 1, 2:
		return a2ui.BoolV(t == 2)
	case 3:
		x, w := binary.Varint(d.b)
		if w <= 0 || w != len(binary.AppendVarint(nil, x)) || x > maxSafeInt || x < -maxSafeInt {
			d.fail("bad int")
			return a2ui.Value{}
		}
		d.b = d.b[w:]
		return a2ui.NumV(float64(x))
	case 4:
		if len(d.b) < 8 {
			d.fail("truncated float")
			return a2ui.Value{}
		}
		f := math.Float64frombits(binary.LittleEndian.Uint64(d.b))
		d.b = d.b[8:]
		if math.IsNaN(f) || math.IsInf(f, 0) || (f == math.Trunc(f) && math.Abs(f) <= maxSafeInt) {
			d.fail("float not canonical or not finite")
		}
		return a2ui.NumV(f)
	case 5:
		return a2ui.StrV(d.str())
	case 6:
		n := d.uv(a2ui.MaxItems)
		var a []a2ui.Value
		for range n {
			if d.err != nil {
				return a2ui.Value{}
			}
			a = append(a, d.value(depth+1))
		}
		return a2ui.Value{Kind: a2ui.Arr, A: a}
	case 7:
		n := d.uv(a2ui.MaxItems)
		var o []a2ui.Field
		for range n {
			if d.err != nil {
				return a2ui.Value{}
			}
			o = append(o, a2ui.Field{K: d.str(), V: d.value(depth + 1)})
		}
		return a2ui.Value{Kind: a2ui.Obj, O: o}
	default:
		d.fail("value tag %d", t)
		return a2ui.Value{}
	}
}
