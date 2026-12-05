// Package host runs herdr-app's JS mods in goja, a JavaScript engine in
// pure Go. It loads a mod's main.js from herdr-app's defaults folder at run
// time (S9 never copies herdr code), turns its ES module syntax into
// CommonJS with esbuild (goja has no ES modules), and gives it the three
// built-in modules it imports, written fresh in Go:
//
//   - "gpui-kit": View, div, svg, image and the element methods (element.go);
//   - "gpui-base": h_flex, v_flex, ScrollHandle;
//   - "herdr": the live data and the actions, from a World (herdr.go).
//
// A name a mod imports or calls that the spike lacks is a stub that counts
// the call, so the audit sees it and the mod still runs.
package host

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/ui"
	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// World is herdr's live model as the mods see it.
type World interface {
	// Snapshot is one of spaces, panes, agents, terminals, focused, theme,
	// window, layout, settings, machines: JSON-able, as herdr.d.ts types it.
	Snapshot(kind string) any
	// Run is an app command (tab.select, pane.focus, ...).
	Run(name string, args map[string]any)
}

// Host is one goja runtime and the mods loaded in it. Its methods lock it:
// goja is single-threaded.
type Host struct {
	mu        sync.Mutex
	vm        *goja.Runtime
	world     World
	defaults  string
	elemProto *goja.Object
	view      goja.Value
	modules   map[string]*goja.Object
	files     map[string]goja.Value
	storage   map[string]*goja.Object
	shared    map[string]any
	recording *ui.Node
	cur       *Instance
	stopped   bool
	later_    []func()
	insts     []*Instance

	// Used and Missing count element method calls the spike has and lacks;
	// HerdrUsed and HerdrMissing the same for module exports.
	Used, Missing, HerdrUsed, HerdrMissing map[string]int
	// Log is every command, overlay and notification a mod asked for.
	Log []string
	// Changed is signalled when a view asked to be drawn again.
	Changed chan struct{}
}

// Instance is one copy of a mod: its View object and props.
type Instance struct {
	Mod   string
	props goja.Value
	obj   *goja.Object
	dirty bool
}

// New makes a runtime that loads mods from defaults (herdr-app's
// defaults folder).
func New(world World, defaults string) *Host {
	h := &Host{
		vm: goja.New(), world: world, defaults: defaults,
		modules: map[string]*goja.Object{}, files: map[string]goja.Value{},
		storage: map[string]*goja.Object{}, shared: map[string]any{},
		Used: map[string]int{}, Missing: map[string]int{},
		HerdrUsed: map[string]int{}, HerdrMissing: map[string]int{},
		Changed: make(chan struct{}, 1),
	}
	h.makeElementProto()
	v, err := h.vm.RunString(`(class View { constructor(props) {} })`)
	if err != nil {
		panic(err)
	}
	h.view = v
	h.vm.Set("console", map[string]any{
		"log":   func(c goja.FunctionCall) goja.Value { h.logf("console.log %v", c.Arguments); return nil },
		"error": func(c goja.FunctionCall) goja.Value { h.logf("console.error %v", c.Arguments); return nil },
		"warn":  func(c goja.FunctionCall) goja.Value { h.logf("console.warn %v", c.Arguments); return nil },
	})
	h.modules["gpui-kit"] = h.module("gpui-kit", map[string]any{
		"View": h.view,
		"div":  func() goja.Value { return h.newElement(&ui.Node{S: ui.DefaultStyle()}) },
		"svg":  func(p string) goja.Value { return h.newElement(&ui.Node{Kind: ui.SVG, Path: p, S: ui.DefaultStyle()}) },
		"image": func(p string) goja.Value {
			return h.newElement(&ui.Node{Kind: ui.Image, Path: p, S: ui.DefaultStyle()})
		},
	})
	h.modules["gpui-base"] = h.module("gpui-base", map[string]any{
		"h_flex": func() goja.Value {
			s := ui.DefaultStyle()
			s.Flex, s.Items = true, ui.Center
			return h.newElement(&ui.Node{S: s})
		},
		"v_flex": func() goja.Value {
			s := ui.DefaultStyle()
			s.Flex, s.Column = true, true
			return h.newElement(&ui.Node{S: s})
		},
		"ScrollHandle": map[string]any{"new": func() goja.Value { return h.newScrollHandle() }},
	})
	h.modules["herdr"] = h.module("herdr", h.herdrExports())
	return h
}

// Interrupt stops the JS that runs now, from any goroutine: a mod in a
// loop (the audit's stubs can make one) fails instead of hanging.
func (h *Host) Interrupt(reason string) { h.vm.Interrupt(reason) }

func (h *Host) logf(format string, args ...any) {
	h.Log = append(h.Log, fmt.Sprintf(format, args...))
}

// module is a module object whose missing exports are counted stubs.
func (h *Host) module(name string, exports map[string]any) *goja.Object {
	target := h.vm.NewObject()
	for k, v := range exports {
		target.Set(k, v)
	}
	stubs := map[string]goja.Value{}
	p := h.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(t *goja.Object, prop string, _ goja.Value) goja.Value {
			if v := t.Get(prop); v != nil {
				if name == "herdr" {
					h.HerdrUsed[prop]++
				}
				return v
			}
			if prop == "__esModule" || prop == "default" || prop == "then" {
				return goja.Undefined()
			}
			if s, ok := stubs[prop]; ok {
				return s
			}
			s := h.stub(name + "." + prop)
			stubs[prop] = s
			return s
		},
		Has: func(t *goja.Object, prop string) bool { return true },
	})
	return h.vm.ToValue(p).ToObject(h.vm)
}

// stub stands for an export the spike lacks: calling it, constructing it
// or reading any member of it gives another stub, and each call is
// counted, so a mod gets as far as it can and the audit sees what it
// reached for.
func (h *Host) stub(key string) goja.Value {
	target := h.vm.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() }).ToObject(h.vm)
	members := map[string]goja.Value{}
	p := h.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(t *goja.Object, prop string, _ goja.Value) goja.Value {
			switch prop {
			case "then", "toJSON", "length", "name", "prototype", "constructor":
				return goja.Undefined()
			case "toString", "valueOf":
				return t.Get(prop)
			}
			if v, ok := members[prop]; ok {
				return v
			}
			v := h.stub(key + "." + prop)
			members[prop] = v
			return v
		},
		Apply: func(_ *goja.Object, _ goja.Value, _ []goja.Value) goja.Value {
			h.HerdrMissing[key]++
			return h.stub(key + "()")
		},
		Construct: func(_ *goja.Object, _ []goja.Value, _ *goja.Object) *goja.Object {
			h.HerdrMissing["new "+key]++
			return h.stub(key + "()").ToObject(h.vm)
		},
	})
	return h.vm.ToValue(p)
}

type scrollHandle struct{ state *ui.ScrollState }

func (h *Host) newScrollHandle() goja.Value {
	sh := &scrollHandle{state: ui.NewScroll()}
	o := h.vm.NewObject()
	o.DefineDataProperty("__s9scroll", h.vm.ToValue(sh), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	o.Set("scroll_to_item", func(i int) { sh.state.WantItem = i })
	o.Set("offset", func() map[string]any { return map[string]any{"x": sh.state.OffX, "y": sh.state.OffY} })
	o.Set("content_size", func() map[string]any {
		return map[string]any{"width": sh.state.ContentW, "height": sh.state.ContentH}
	})
	o.Set("viewport_size", func() map[string]any {
		return map[string]any{"width": sh.state.ViewW, "height": sh.state.ViewH}
	})
	return o
}

// compile turns one mod file into a CommonJS function and runs it once.
func (h *Host) load(path string) (goja.Value, error) {
	if v, ok := h.files[path]; ok {
		return v, nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	rel, _ := filepath.Rel(h.defaults, path)
	out := api.Transform(string(src), api.TransformOptions{
		Format: api.FormatCommonJS, Loader: api.LoaderJS, Target: api.ESNext, Sourcefile: rel,
	})
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("esbuild on %s: %s", rel, out.Errors[0].Text)
	}
	fnv, err := h.vm.RunScript(rel, "(function (exports, require, module, localStorage) {"+string(out.Code)+"\n})")
	if err != nil {
		return nil, fmt.Errorf("compiling %s: %w", rel, err)
	}
	fn, _ := goja.AssertFunction(fnv)
	mod := modName(rel)
	exports := h.vm.NewObject()
	module := h.vm.NewObject()
	module.Set("exports", exports)
	dir := filepath.Dir(path)
	require := func(name string) goja.Value {
		if m, ok := h.modules[name]; ok {
			return m
		}
		if strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
			v, err := h.load(filepath.Join(dir, name))
			if err != nil {
				panic(h.vm.NewGoError(err))
			}
			return v
		}
		h.HerdrMissing["import "+name]++
		return h.module(name, nil)
	}
	if _, err := fn(goja.Undefined(), exports, h.vm.ToValue(require), module, h.localStorage(mod)); err != nil {
		return nil, fmt.Errorf("running %s: %w", rel, err)
	}
	v := module.Get("exports")
	h.files[path] = v
	return v, nil
}

func modName(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) >= 2 && parts[0] == "mods" {
		return parts[1]
	}
	return rel
}

// localStorage is per mod, in memory: herdr keeps it per mod and props on
// disk; a spike need not persist it.
func (h *Host) localStorage(mod string) *goja.Object {
	if o, ok := h.storage[mod]; ok {
		return o
	}
	data := map[string]string{}
	o := h.vm.NewObject()
	o.Set("getItem", func(k string) goja.Value {
		if v, ok := data[k]; ok {
			return h.vm.ToValue(v)
		}
		return goja.Null()
	})
	o.Set("setItem", func(k, v string) { data[k] = v })
	o.Set("removeItem", func(k string) { delete(data, k) })
	o.Set("clear", func() { clear(data) })
	h.storage[mod] = o
	return o
}

// Open loads mods/<mod>/main.js and makes a copy of its View with props.
func (h *Host) Open(mod string, props map[string]any) (*Instance, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	exports, err := h.load(filepath.Join(h.defaults, "mods", mod, "main.js"))
	if err != nil {
		return nil, err
	}
	cls := exports.ToObject(h.vm).Get("default")
	if cls == nil || goja.IsUndefined(cls) {
		return nil, fmt.Errorf("mods/%s/main.js has no default export", mod)
	}
	inst := &Instance{Mod: mod, props: h.vm.ToValue(props), dirty: true}
	if props == nil {
		inst.props = goja.Null()
	}
	h.cur = inst
	obj, err := h.vm.New(cls, inst.props)
	if err != nil {
		return nil, fmt.Errorf("constructing %s: %w", mod, err)
	}
	inst.obj = obj
	if init, ok := goja.AssertFunction(obj.Get("init")); ok {
		if _, err := init(obj, inst.props, h.cx(inst)); err != nil {
			return nil, fmt.Errorf("%s.init: %w", mod, err)
		}
	}
	h.insts = append(h.insts, inst)
	return inst, nil
}

// cx is a mod's Context for one call.
func (h *Host) cx(inst *Instance) *goja.Object {
	cx := h.vm.NewObject()
	cx.Set("notify", func() { h.notify(inst) })
	cx.Set("stop_propagation", func() { h.stopped = true })
	cx.Set("propagate", func() { h.stopped = false })
	cx.Set("spawn", func(f goja.Value) goja.Value { return h.call(f, h.cx(inst)) })
	cx.Set("focus_handle", func() map[string]any {
		return map[string]any{"focus": func() {}, "blur": func() {}, "is_focused": func() bool { return false }}
	})
	timer := h.vm.NewObject()
	timer.Set("every", func(ms float64, f goja.Value) {
		fn, ok := goja.AssertFunction(f)
		if !ok {
			return
		}
		go func() {
			for range time.Tick(time.Duration(ms) * time.Millisecond) {
				h.mu.Lock()
				h.invoke(inst, fn)
				h.mu.Unlock()
			}
		}()
	})
	timer.Set("after", func(ms float64, f goja.Value) {
		fn, ok := goja.AssertFunction(f)
		if !ok {
			return
		}
		time.AfterFunc(time.Duration(ms)*time.Millisecond, func() {
			h.mu.Lock()
			h.invoke(inst, fn)
			h.mu.Unlock()
		})
	})
	cx.Set("timer", timer)
	return cx
}

func (h *Host) notify(inst *Instance) {
	inst.dirty = true
	select {
	case h.Changed <- struct{}{}:
	default:
	}
}

// invoke calls a mod callback as fn(args..., cx) and says whether it
// stopped propagation. An exception is logged, as herdr shows it in
// status, and does not stop the app.
func (h *Host) invoke(inst *Instance, fn goja.Callable, args ...goja.Value) bool {
	prev := h.cur
	h.cur = inst
	h.stopped = false
	args = append(args, h.cx(inst))
	if _, err := fn(goja.Undefined(), args...); err != nil {
		h.logf("error in %s: %v", inst.Mod, err)
	}
	h.cur = prev
	return h.stopped
}

func (h *Host) later(f func()) { h.later_ = append(h.later_, f) }

// Render runs the copy's render() and returns its element tree.
func (h *Host) Render(inst *Instance) (n *ui.Node, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s.render: %v", inst.Mod, r)
		}
	}()
	h.cur = inst
	inst.dirty = false
	render, ok := goja.AssertFunction(inst.obj.Get("render"))
	if !ok {
		return nil, fmt.Errorf("%s has no render", inst.Mod)
	}
	v, err := render(inst.obj, h.cx(inst))
	if err != nil {
		return nil, fmt.Errorf("%s.render: %w", inst.Mod, err)
	}
	if n := nodeOf(v); n != nil {
		return n, nil
	}
	return &ui.Node{Kind: ui.Text, Text: v.String(), S: ui.DefaultStyle()}, nil
}

// AfterLayout runs what layout queued (on_size_change callbacks).
func (h *Host) AfterLayout() {
	h.mu.Lock()
	defer h.mu.Unlock()
	q := h.later_
	h.later_ = nil
	for _, f := range q {
		f()
	}
}

// Dirty says whether any copy asked to be drawn again.
func (h *Host) Dirty() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, i := range h.insts {
		if i.dirty {
			return true
		}
	}
	return false
}

// Invalidate marks every copy for drawing: the World changed, and herdr
// re-renders every view on a change of its live data.
func (h *Host) Invalidate() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, i := range h.insts {
		h.notify(i)
	}
}

// Dispatch delivers an event along a hit path, deepest first, until a
// handler stops it.
func (h *Host) Dispatch(path []*ui.Node, kind string, ev map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range path {
		if f := n.On[kind]; f != nil {
			if f(ev) {
				return
			}
		}
	}
}

// Report is the counts, sorted, for the findings.
func Report(m map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var all []kv
	for k, v := range m {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v || all[i].v == all[j].v && all[i].k < all[j].k })
	var b strings.Builder
	for _, e := range all {
		fmt.Fprintf(&b, "%s=%d ", e.k, e.v)
	}
	return b.String()
}

// toJS gives a World snapshot to JS as fresh plain objects, as herdr does
// ("every host read copies the whole list into JS").
func (h *Host) toJS(v any) goja.Value {
	b, err := json.Marshal(v)
	if err != nil {
		panic(h.vm.NewGoError(err))
	}
	parse, _ := goja.AssertFunction(h.vm.Get("JSON").ToObject(h.vm).Get("parse"))
	r, err := parse(goja.Undefined(), h.vm.ToValue(string(b)))
	if err != nil {
		panic(err)
	}
	return r
}
