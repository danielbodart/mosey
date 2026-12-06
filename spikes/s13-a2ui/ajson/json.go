// Package ajson is A2UI v1.0's own JSON form (agent_to_renderer.json) of
// spike S13's model. The layout documents are written in it, and it is
// the baseline the binary encodings are measured against. It never goes
// on mosey's wire (G18). It is a package of its own so that the binary
// size of encoding/json is measured apart from the model's.
package ajson

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
)

// EncodeJSON is one message as an A2UI v1.0 envelope.
func EncodeJSON(m *a2ui.Message) []byte {
	b, err := json.Marshal(envelope(m))
	if err != nil {
		panic(err) // only maps, slices, strings, numbers and bools
	}
	return b
}

// EncodeJSONL is a batch as JSON Lines, A2UI's example stream format.
func EncodeJSONL(ms []a2ui.Message) []byte {
	var b []byte
	for i := range ms {
		b = append(b, EncodeJSON(&ms[i])...)
		b = append(b, '\n')
	}
	return b
}

func envelope(m *a2ui.Message) map[string]any {
	body := map[string]any{"surfaceId": m.Surface}
	key := ""
	switch m.Kind {
	case a2ui.MCreateSurface:
		key = "createSurface"
		body["catalogId"] = m.Catalog
		if m.Slot != "" {
			body["metadata"] = map[string]any{"extensions": map[string]any{"mosey_slot": m.Slot}}
		}
		if len(m.Components) > 0 {
			body["components"] = compsJSON(m.Components)
		}
		if m.Data != nil {
			body["dataModel"] = valueJSON(*m.Data)
		}
	case a2ui.MUpdateComponents:
		key = "updateComponents"
		body["components"] = compsJSON(m.Components)
	case a2ui.MUpdateDataModel:
		key = "updateDataModel"
		if m.Path != "/" && m.Path != "" {
			body["path"] = m.Path
		}
		body["value"] = valueJSON(m.Value)
	case a2ui.MDeleteSurface:
		key = "deleteSurface"
	case a2ui.MRemoveComponents:
		key = "mosey_removeComponents"
		body["ids"] = m.IDs
	case a2ui.MAction:
		key = "action"
		body["name"] = m.Name
		body["sourceComponentId"] = m.Source
		body["context"] = valueJSON(a2ui.Value{Kind: a2ui.Obj, O: m.Context})
	}
	return map[string]any{"version": "1.0", key: body}
}

func compsJSON(cs []a2ui.Component) []any {
	out := make([]any, len(cs))
	for i, c := range cs {
		o := map[string]any{"id": c.ID, "component": c.Type}
		for _, p := range c.Props {
			o[p.Name] = propJSON(c.Type, &p)
		}
		out[i] = o
	}
	return out
}

func propJSON(typ string, p *a2ui.Prop) any {
	def, _ := a2ui.Lookup(typ)
	_, pd := def.Prop(p.Name)
	switch pd.Kind {
	case a2ui.KEnum:
		return p.Enum
	case a2ui.KChild:
		return p.Child
	case a2ui.KChildren:
		if p.Children.Template {
			return map[string]any{"componentId": p.Children.Comp, "path": p.Children.Path}
		}
		if p.Children.IDs == nil {
			return []string{}
		}
		return p.Children.IDs
	case a2ui.KAction:
		if p.Action.Call != nil {
			return map[string]any{"functionCall": callJSON(p.Action.Call)}
		}
		ev := map[string]any{"name": p.Action.Event}
		if len(p.Action.Context) > 0 {
			ev["context"] = argsJSON(p.Action.Context)
		}
		return map[string]any{"event": ev}
	default:
		return dynJSON(p.Dyn)
	}
}

func dynJSON(d a2ui.Dyn) any {
	switch d.Kind {
	case a2ui.DPath:
		return map[string]any{"@path": d.Path}
	case a2ui.DCall:
		return callJSON(d.Call)
	default:
		return valueJSON(d.Lit)
	}
}

func callJSON(c *a2ui.Call) map[string]any {
	return map[string]any{"@call": c.Fn, "args": argsJSON(c.Args)}
}

func argsJSON(as []a2ui.Arg) map[string]any {
	o := map[string]any{}
	for _, a := range as {
		o[a.K] = dynJSON(a.V)
	}
	return o
}

func valueJSON(v a2ui.Value) any {
	switch v.Kind {
	case a2ui.Null:
		return nil
	case a2ui.Bool:
		return v.B
	case a2ui.Num:
		return v.N
	case a2ui.Str:
		return v.S
	case a2ui.Arr:
		a := make([]any, len(v.A))
		for i, e := range v.A {
			a[i] = valueJSON(e)
		}
		return a
	default:
		o := make(map[string]any, len(v.O))
		for _, f := range v.O {
			o[f.K] = valueJSON(f.V)
		}
		return o
	}
}

// DecodeJSONL reads a batch of JSON Lines.
func DecodeJSONL(b []byte) ([]a2ui.Message, error) {
	var ms []a2ui.Message
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if len(ms) == a2ui.MaxBatch {
			return nil, fmt.Errorf("more than %d messages", a2ui.MaxBatch)
		}
		m, err := DecodeJSON(line)
		if err != nil {
			return nil, fmt.Errorf("message %d: %w", len(ms)+1, err)
		}
		ms = append(ms, m)
	}
	return ms, sc.Err()
}

// DecodeJSON reads one envelope and checks it.
func DecodeJSON(b []byte) (a2ui.Message, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var top any
	if err := d.Decode(&top); err != nil {
		return a2ui.Message{}, err
	}
	if d.More() {
		return a2ui.Message{}, fmt.Errorf("data after the envelope")
	}
	env, ok := top.(map[string]any)
	if !ok || env["version"] != "1.0" || len(env) != 2 {
		return a2ui.Message{}, fmt.Errorf("not an A2UI 1.0 envelope")
	}
	var m a2ui.Message
	var body map[string]any
	for k, v := range env {
		if k == "version" {
			continue
		}
		if body, ok = v.(map[string]any); !ok {
			return a2ui.Message{}, fmt.Errorf("%s is not an object", k)
		}
		m.Kind = map[string]a2ui.MsgKind{"createSurface": a2ui.MCreateSurface, "updateComponents": a2ui.MUpdateComponents,
			"updateDataModel": a2ui.MUpdateDataModel, "deleteSurface": a2ui.MDeleteSurface,
			"mosey_removeComponents": a2ui.MRemoveComponents, "action": a2ui.MAction}[k]
		if m.Kind == 0 {
			return a2ui.Message{}, fmt.Errorf("unknown message %q", k)
		}
	}
	j := jdec{o: body}
	m.Surface = j.str("surfaceId")
	switch m.Kind {
	case a2ui.MCreateSurface:
		m.Catalog = j.str("catalogId")
		if md, ok := body["metadata"].(map[string]any); ok {
			if ex, ok := md["extensions"].(map[string]any); ok {
				m.Slot, _ = ex["mosey_slot"].(string)
			}
		}
		if _, ok := body["components"]; ok {
			m.Components = j.comps()
		}
		if dm, ok := body["dataModel"]; ok {
			v := j.value(dm, 0)
			m.Data = &v
		}
	case a2ui.MUpdateComponents:
		m.Components = j.comps()
	case a2ui.MUpdateDataModel:
		m.Path = "/"
		if _, ok := body["path"]; ok {
			m.Path = j.str("path")
		}
		if m.Path == "" {
			m.Path = "/" // RFC 6901's "" and A2UI's "/" both name the root
		}
		v, ok := body["value"]
		if !ok {
			j.fail("value is required")
		}
		m.Value = j.value(v, 0)
	case a2ui.MRemoveComponents:
		for _, x := range j.list(body["ids"]) {
			m.IDs = append(m.IDs, j.s(x))
		}
	case a2ui.MAction:
		m.Name = j.str("name")
		m.Source = j.str("sourceComponentId")
		ctx := j.value(body["context"], 0)
		m.Context = ctx.O
	}
	if j.err != nil {
		return a2ui.Message{}, j.err
	}
	return m, m.Check()
}

// jdec converts decoded JSON to the model; the first error sticks.
type jdec struct {
	o   map[string]any
	err error
}

func (j *jdec) fail(f string, a ...any) {
	if j.err == nil {
		j.err = fmt.Errorf(f, a...)
	}
}

func (j *jdec) s(x any) string {
	s, ok := x.(string)
	if !ok {
		j.fail("not a string")
	}
	return s
}

func (j *jdec) str(k string) string { return j.s(j.o[k]) }

func (j *jdec) list(x any) []any {
	a, ok := x.([]any)
	if !ok || len(a) > a2ui.MaxItems {
		j.fail("not a list, or too long")
	}
	return a
}

func (j *jdec) comps() []a2ui.Component {
	raw := j.list(j.o["components"])
	if len(raw) > a2ui.MaxComponents {
		j.fail("too many components")
		return nil
	}
	cs := make([]a2ui.Component, 0, len(raw))
	for _, r := range raw {
		o, ok := r.(map[string]any)
		if !ok {
			j.fail("a component is not an object")
			return nil
		}
		c := a2ui.Component{ID: j.s(o["id"]), Type: j.s(o["component"])}
		def, ok := a2ui.Lookup(c.Type)
		if !ok {
			j.fail("unknown component %q", c.Type)
			return nil
		}
		for k := range o {
			if k != "id" && k != "component" {
				if _, pd := def.Prop(k); pd == nil {
					j.fail("%s has no property %q", c.Type, k)
				}
			}
		}
		for _, pd := range def.Props {
			x, ok := o[pd.Name]
			if !ok {
				continue
			}
			c.Props = append(c.Props, j.prop(&pd, x))
		}
		cs = append(cs, c)
	}
	return cs
}

func (j *jdec) prop(pd *a2ui.PropDef, x any) a2ui.Prop {
	p := a2ui.Prop{Name: pd.Name}
	switch pd.Kind {
	case a2ui.KEnum:
		p.Enum = j.s(x)
	case a2ui.KChild:
		p.Child = j.s(x)
	case a2ui.KChildren:
		if o, ok := x.(map[string]any); ok {
			p.Children = a2ui.Children{Template: true, Comp: j.s(o["componentId"]), Path: j.s(o["path"])}
		} else {
			for _, id := range j.list(x) {
				p.Children.IDs = append(p.Children.IDs, j.s(id))
			}
		}
	case a2ui.KAction:
		o, _ := x.(map[string]any)
		if ev, ok := o["event"].(map[string]any); ok {
			p.Action.Event = j.s(ev["name"])
			if c, ok := ev["context"].(map[string]any); ok {
				p.Action.Context = j.args(c, 0)
			}
		} else if fc, ok := o["functionCall"].(map[string]any); ok {
			p.Action.Call = j.call(fc, 0)
		} else {
			j.fail("an action is an event or a functionCall")
		}
	default:
		p.Dyn = j.dyn(x, 0)
	}
	return p
}

func (j *jdec) dyn(x any, depth int) a2ui.Dyn {
	if depth > a2ui.MaxDepth {
		j.fail("too deep")
		return a2ui.Dyn{}
	}
	if o, ok := x.(map[string]any); ok {
		if p, ok := o["@path"]; ok && len(o) == 1 {
			return a2ui.Dyn{Kind: a2ui.DPath, Path: j.s(p)}
		}
		if _, ok := o["@call"]; ok {
			return a2ui.Dyn{Kind: a2ui.DCall, Call: j.call(o, depth+1)}
		}
	}
	return a2ui.Dyn{Kind: a2ui.DLit, Lit: j.value(x, 0)}
}

func (j *jdec) call(o map[string]any, depth int) *a2ui.Call {
	c := &a2ui.Call{Fn: j.s(o["@call"])}
	if a, ok := o["args"].(map[string]any); ok {
		c.Args = j.args(a, depth)
	}
	return c
}

func (j *jdec) args(o map[string]any, depth int) []a2ui.Arg {
	if len(o) > a2ui.MaxProps {
		j.fail("too many arguments")
		return nil
	}
	as := make([]a2ui.Arg, 0, len(o))
	for k, v := range o {
		as = append(as, a2ui.Arg{K: k, V: j.dyn(v, depth)})
	}
	slices.SortFunc(as, func(a, b a2ui.Arg) int { return cmpStr(a.K, b.K) })
	return as
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (j *jdec) value(x any, d int) a2ui.Value {
	if d > a2ui.MaxDepth {
		j.fail("too deep")
		return a2ui.Value{}
	}
	switch x := x.(type) {
	case nil:
		return a2ui.NullV()
	case bool:
		return a2ui.BoolV(x)
	case string:
		return a2ui.StrV(x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(f, 0) {
			j.fail("bad number %s", x)
		}
		return a2ui.NumV(f)
	case []any:
		if len(x) > a2ui.MaxItems {
			j.fail("too many items")
			return a2ui.Value{}
		}
		a := make([]a2ui.Value, len(x))
		for i, e := range x {
			a[i] = j.value(e, d+1)
		}
		return a2ui.Value{Kind: a2ui.Arr, A: a}
	case map[string]any:
		if len(x) > a2ui.MaxItems {
			j.fail("too many fields")
			return a2ui.Value{}
		}
		fs := make([]a2ui.Field, 0, len(x))
		for k, e := range x {
			fs = append(fs, a2ui.Field{K: k, V: j.value(e, d+1)})
		}
		return a2ui.ObjV(fs...)
	}
	j.fail("unexpected %T", x)
	return a2ui.Value{}
}
