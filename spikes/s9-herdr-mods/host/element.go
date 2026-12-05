package host

import (
	"fmt"
	"image/color"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/ui"
	"github.com/dop251/goja"
)

// An element in JS is a plain object whose prototype is a Proxy. The
// Proxy's target holds the methods this spike implements; any other name
// is answered by a stub that counts the call and returns the element, so a
// mod that calls something unimplemented still renders and the gap is
// counted, not fatal.

const nodeKey = "__s9node"

type method func(h *Host, n *ui.Node, this *goja.Object, args []goja.Value) goja.Value

// rem is GPUI's default rem in px: Tailwind-style scale steps are quarters
// of it (gap_2 is 0.5 rem, 8 px).
const rem = 16

func (h *Host) newElement(n *ui.Node) *goja.Object {
	o := h.vm.NewObject()
	o.DefineDataProperty(nodeKey, h.vm.ToValue(n), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	o.SetPrototype(h.elemProto)
	return o
}

func nodeOf(v goja.Value) *ui.Node {
	o, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	n, _ := o.Get(nodeKey).Export().(*ui.Node)
	return n
}

func (h *Host) makeElementProto() {
	target := h.vm.NewObject()
	for name, m := range methods {
		target.Set(name, h.wrap(name, m))
	}
	stubs := map[string]goja.Value{}
	p := h.vm.NewProxy(target, &goja.ProxyTrapConfig{
		Get: func(t *goja.Object, prop string, recv goja.Value) goja.Value {
			if v := t.Get(prop); v != nil {
				return v
			}
			switch prop {
			case "then", "toJSON", "toString", "valueOf", "constructor", "length", "__proto__", nodeKey:
				return goja.Undefined()
			}
			if m, ok := scaled(prop); ok {
				f := h.wrap(prop, m)
				t.Set(prop, f)
				return f
			}
			if s, ok := stubs[prop]; ok {
				return s
			}
			s := h.vm.ToValue(func(c goja.FunctionCall) goja.Value {
				h.Missing[prop]++
				return c.This
			})
			stubs[prop] = s
			return s
		},
	})
	h.elemProto = h.vm.ToValue(p).ToObject(h.vm)
}

func (h *Host) wrap(name string, m method) goja.Value {
	return h.vm.ToValue(func(c goja.FunctionCall) goja.Value {
		h.Used[name]++
		this := c.This.ToObject(h.vm)
		n := nodeOf(this)
		if n == nil {
			panic(h.vm.NewTypeError("%s called on a value that is not an element", name))
		}
		if r := m(h, n, this, c.Arguments); r != nil {
			return r
		}
		return this
	})
}

// style makes a method that sets style; the setter is also what a
// hover() style records.
func style(f func(s *ui.Style, args []goja.Value)) method {
	return func(h *Host, n *ui.Node, _ *goja.Object, args []goja.Value) goja.Value {
		if h.recording != nil && h.recording == n {
			a := append([]goja.Value(nil), args...)
			n.Hover = append(n.Hover, func(s *ui.Style) { f(s, a) })
		}
		f(&n.S, args)
		return nil
	}
}

func arg(args []goja.Value, i int) goja.Value {
	if i < len(args) {
		return args[i]
	}
	return goja.Undefined()
}

func num(v goja.Value) float32 {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return 0
	}
	return float32(v.ToFloat())
}

// length reads a gpui-kit Length: a number is px, a string carries a unit.
func length(v goja.Value) ui.Len {
	if v == nil || goja.IsUndefined(v) {
		return ui.Len{}
	}
	if s, ok := v.Export().(string); ok {
		switch {
		case s == "auto":
			return ui.Len{}
		case strings.HasSuffix(s, "%"):
			f, _ := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 32)
			return ui.PctLen(float32(f))
		case strings.HasSuffix(s, "rem"):
			f, _ := strconv.ParseFloat(strings.TrimSuffix(s, "rem"), 32)
			return ui.PxLen(float32(f) * rem)
		case strings.HasSuffix(s, "px"):
			f, _ := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 32)
			return ui.PxLen(float32(f))
		}
	}
	return ui.PxLen(num(v))
}

// ParseColor reads #rgb, #rrggbb and #rrggbbaa.
func ParseColor(s string) (color.NRGBA, bool) {
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) == 6 {
		s += "ff"
	}
	if len(s) != 8 {
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, true
}

func colorArg(v goja.Value) *color.NRGBA {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	c, ok := ParseColor(v.String())
	if !ok {
		return nil
	}
	return &c
}

func sides(dst *[4]float32, v float32, which ...int) {
	for _, i := range which {
		dst[i] = v
	}
}

const (
	top, right, bottom, left = 0, 1, 2, 3
)

// boxFamily is the spacing and sizing methods that take one length. Their
// Tailwind-style variants (p_4, w_full, gap_x_1p5, mx_neg_2, w_1_2) are
// derived from the same table by scaled.
var boxFamily = map[string]func(s *ui.Style, l ui.Len){
	"p":          func(s *ui.Style, l ui.Len) { sides(&s.Pad, l.V, top, right, bottom, left) },
	"px":         func(s *ui.Style, l ui.Len) { sides(&s.Pad, l.V, left, right) },
	"py":         func(s *ui.Style, l ui.Len) { sides(&s.Pad, l.V, top, bottom) },
	"pt":         func(s *ui.Style, l ui.Len) { s.Pad[top] = l.V },
	"pr":         func(s *ui.Style, l ui.Len) { s.Pad[right] = l.V },
	"pb":         func(s *ui.Style, l ui.Len) { s.Pad[bottom] = l.V },
	"pl":         func(s *ui.Style, l ui.Len) { s.Pad[left] = l.V },
	"m":          func(s *ui.Style, l ui.Len) { sides(&s.Margin, l.V, top, right, bottom, left) },
	"mx":         func(s *ui.Style, l ui.Len) { sides(&s.Margin, l.V, left, right) },
	"my":         func(s *ui.Style, l ui.Len) { sides(&s.Margin, l.V, top, bottom) },
	"mt":         func(s *ui.Style, l ui.Len) { s.Margin[top] = l.V },
	"mr":         func(s *ui.Style, l ui.Len) { s.Margin[right] = l.V },
	"mb":         func(s *ui.Style, l ui.Len) { s.Margin[bottom] = l.V },
	"ml":         func(s *ui.Style, l ui.Len) { s.Margin[left] = l.V },
	"gap":        func(s *ui.Style, l ui.Len) { s.Gap = [2]float32{l.V, l.V} },
	"gap_x":      func(s *ui.Style, l ui.Len) { s.Gap[0] = l.V },
	"gap_y":      func(s *ui.Style, l ui.Len) { s.Gap[1] = l.V },
	"w":          func(s *ui.Style, l ui.Len) { s.W = l },
	"h":          func(s *ui.Style, l ui.Len) { s.H = l },
	"size":       func(s *ui.Style, l ui.Len) { s.W, s.H = l, l },
	"min_w":      func(s *ui.Style, l ui.Len) { s.MinW = l },
	"min_h":      func(s *ui.Style, l ui.Len) { s.MinH = l },
	"max_w":      func(s *ui.Style, l ui.Len) { s.MaxW = l },
	"max_h":      func(s *ui.Style, l ui.Len) { s.MaxH = l },
	"flex_basis": func(s *ui.Style, l ui.Len) { s.Basis = l },
	"top":        func(s *ui.Style, l ui.Len) { s.Inset[top] = l },
	"right":      func(s *ui.Style, l ui.Len) { s.Inset[right] = l },
	"bottom":     func(s *ui.Style, l ui.Len) { s.Inset[bottom] = l },
	"left":       func(s *ui.Style, l ui.Len) { s.Inset[left] = l },
	"inset":      func(s *ui.Style, l ui.Len) { s.Inset = [4]ui.Len{l, l, l, l} },
}

// borderFamily and roundedFamily take px.
var borderFamily = map[string][]int{
	"border": {top, right, bottom, left}, "border_t": {top}, "border_r": {right},
	"border_b": {bottom}, "border_l": {left}, "border_x": {left, right}, "border_y": {top, bottom},
}

var roundedFamily = map[string][]int{
	"rounded": {0, 1, 2, 3}, "rounded_t": {0, 1}, "rounded_b": {2, 3}, "rounded_l": {0, 3}, "rounded_r": {1, 2},
	"rounded_tl": {0}, "rounded_tr": {1}, "rounded_br": {2}, "rounded_bl": {3},
}

// Named radii and text sizes, in px, as Tailwind defines them.
var roundedNames = map[string]float32{"none": 0, "xs": 2, "sm": 4, "md": 6, "lg": 8, "xl": 12, "2xl": 16, "3xl": 24, "full": 9999}
var textNames = map[string]float32{"xs": 12, "sm": 14, "base": 16, "lg": 18, "xl": 20, "2xl": 24, "3xl": 30}

var scaleRE = regexp.MustCompile(`^(neg_)?(px|full|auto|\d+_\d+|\d+(?:p5)?)$`)

// scaled derives a method from a family name and a Tailwind suffix:
// gap_2 is 0.5 rem, w_1_2 is 50%, w_full 100%, mx_neg_1 -0.25 rem, p_px 1 px,
// border_2 2 px, rounded_md 6 px, text_sm 14 px. This is how gpui-kit's
// ~3,300 method names collapse to ~60 families.
func scaled(name string) (method, bool) {
	for base, f := range boxFamily {
		if !strings.HasPrefix(name, base+"_") {
			continue
		}
		// gap_x_2 also starts with gap_, but "x_2" is no scale step, so
		// only the gap_x family takes it.
		m := scaleRE.FindStringSubmatch(strings.TrimPrefix(name, base+"_"))
		if m == nil {
			continue
		}
		var l ui.Len
		switch v := m[2]; {
		case v == "px":
			l = ui.PxLen(1)
		case v == "full":
			l = ui.PctLen(100)
		case v == "auto":
			l = ui.Len{}
		case strings.Contains(v, "_"):
			a, b, _ := strings.Cut(v, "_")
			x, _ := strconv.ParseFloat(a, 32)
			y, _ := strconv.ParseFloat(b, 32)
			l = ui.PctLen(float32(100 * x / y))
		default:
			x, _ := strconv.ParseFloat(strings.Replace(v, "p", ".", 1), 32)
			l = ui.PxLen(float32(x) * rem / 4)
		}
		if m[1] != "" {
			l.V = -l.V
		}
		return style(func(s *ui.Style, _ []goja.Value) { f(s, l) }), true
	}
	for base, which := range borderFamily {
		if suffix, ok := strings.CutPrefix(name, base+"_"); ok {
			if v, err := strconv.Atoi(suffix); err == nil {
				return style(func(s *ui.Style, _ []goja.Value) { sides(&s.Border, float32(v), which...) }), true
			}
		}
	}
	for base, which := range roundedFamily {
		if suffix, ok := strings.CutPrefix(name, base+"_"); ok {
			if v, ok := roundedNames[suffix]; ok {
				return style(func(s *ui.Style, _ []goja.Value) { sides(&s.Radius, v, which...) }), true
			}
		}
	}
	if suffix, ok := strings.CutPrefix(name, "text_"); ok {
		if v, ok := textNames[suffix]; ok {
			return style(func(s *ui.Style, _ []goja.Value) { s.TextSize = v }), true
		}
	}
	return nil, false
}

func flag(f func(s *ui.Style)) method {
	return style(func(s *ui.Style, _ []goja.Value) { f(s) })
}

// methods is every gpui-kit element method this spike implements by name.
var methods = map[string]method{}

func init() {
	for name, f := range boxFamily {
		methods[name] = style(func(s *ui.Style, a []goja.Value) { f(s, length(arg(a, 0))) })
	}
	for name, which := range borderFamily {
		methods[name] = style(func(s *ui.Style, a []goja.Value) {
			w := float32(1)
			if len(a) > 0 {
				w = num(a[0])
			}
			sides(&s.Border, w, which...)
		})
	}
	for name, which := range roundedFamily {
		methods[name] = style(func(s *ui.Style, a []goja.Value) { sides(&s.Radius, num(arg(a, 0)), which...) })
	}
	for k, v := range map[string]method{
		"flex":                 flag(func(s *ui.Style) { s.Flex = true }),
		"flex_row":             flag(func(s *ui.Style) { s.Flex, s.Column = true, false }),
		"flex_col":             flag(func(s *ui.Style) { s.Flex, s.Column = true, true }),
		"flex_1":               flag(func(s *ui.Style) { s.Grow, s.Shrink, s.Basis = 1, 1, ui.PctLen(0) }),
		"flex_auto":            flag(func(s *ui.Style) { s.Grow, s.Shrink, s.Basis = 1, 1, ui.Len{} }),
		"flex_none":            flag(func(s *ui.Style) { s.Grow, s.Shrink = 0, 0 }),
		"flex_grow":            flag(func(s *ui.Style) { s.Grow = 1 }),
		"flex_shrink_0":        flag(func(s *ui.Style) { s.Shrink = 0 }),
		"size_full":            flag(func(s *ui.Style) { s.W, s.H = ui.PctLen(100), ui.PctLen(100) }),
		"w_full":               flag(func(s *ui.Style) { s.W = ui.PctLen(100) }),
		"h_full":               flag(func(s *ui.Style) { s.H = ui.PctLen(100) }),
		"items_start":          flag(func(s *ui.Style) { s.Items = ui.Start }),
		"items_center":         flag(func(s *ui.Style) { s.Items = ui.Center }),
		"items_end":            flag(func(s *ui.Style) { s.Items = ui.End }),
		"items_stretch":        flag(func(s *ui.Style) { s.Items = ui.Stretch }),
		"self_start":           flag(func(s *ui.Style) { s.Self = ui.Start }),
		"self_center":          flag(func(s *ui.Style) { s.Self = ui.Center }),
		"self_end":             flag(func(s *ui.Style) { s.Self = ui.End }),
		"justify_start":        flag(func(s *ui.Style) { s.Justify = ui.Start }),
		"justify_center":       flag(func(s *ui.Style) { s.Justify = ui.Center }),
		"justify_end":          flag(func(s *ui.Style) { s.Justify = ui.End }),
		"justify_between":      flag(func(s *ui.Style) { s.Justify = ui.Between }),
		"justify_around":       flag(func(s *ui.Style) { s.Justify = ui.Around }),
		"absolute":             flag(func(s *ui.Style) { s.Absolute = true }),
		"relative":             flag(func(s *ui.Style) { s.Absolute = false }),
		"overflow_hidden":      flag(func(s *ui.Style) { s.OverflowX, s.OverflowY = ui.Hidden, ui.Hidden }),
		"overflow_x_hidden":    flag(func(s *ui.Style) { s.OverflowX = ui.Hidden }),
		"overflow_y_hidden":    flag(func(s *ui.Style) { s.OverflowY = ui.Hidden }),
		"overflow_x_scroll":    flag(func(s *ui.Style) { s.OverflowX = ui.Scroll }),
		"overflow_y_scroll":    flag(func(s *ui.Style) { s.OverflowY = ui.Scroll }),
		"overflow_x_scrollbar": flag(func(s *ui.Style) { s.OverflowX = ui.Scroll }),
		"overflow_y_scrollbar": flag(func(s *ui.Style) { s.OverflowY = ui.Scroll }),
		"truncate":             flag(func(s *ui.Style) { s.Ellipsis, s.NoWrap = true, true; s.OverflowX = ui.Hidden }),
		"whitespace_nowrap":    flag(func(s *ui.Style) { s.NoWrap = true }),
		"text_left":            flag(func(s *ui.Style) { s.TextAlign = ui.Start }),
		"text_center":          flag(func(s *ui.Style) { s.TextAlign = ui.Center }),
		"text_right":           flag(func(s *ui.Style) { s.TextAlign = ui.End }),
		"font_thin":            flag(func(s *ui.Style) { s.Weight = 100 }),
		"font_light":           flag(func(s *ui.Style) { s.Weight = 300 }),
		"font_normal":          flag(func(s *ui.Style) { s.Weight = 400 }),
		"font_medium":          flag(func(s *ui.Style) { s.Weight = 500 }),
		"font_semibold":        flag(func(s *ui.Style) { s.Weight = 600 }),
		"font_bold":            flag(func(s *ui.Style) { s.Weight = 700 }),
		"font_extrabold":       flag(func(s *ui.Style) { s.Weight = 800 }),
		"font_black":           flag(func(s *ui.Style) { s.Weight = 900 }),
		"cursor_pointer":       flag(func(s *ui.Style) { s.Cursor = "pointer" }),
		"cursor_default":       flag(func(s *ui.Style) { s.Cursor = "default" }),
		"bg":                   style(func(s *ui.Style, a []goja.Value) { s.Bg = colorArg(arg(a, 0)) }),
		"text_color":           style(func(s *ui.Style, a []goja.Value) { s.TextColor = colorArg(arg(a, 0)) }),
		"border_color":         style(func(s *ui.Style, a []goja.Value) { s.BorderColor = colorArg(arg(a, 0)) }),
		"text_size":            style(func(s *ui.Style, a []goja.Value) { s.TextSize = length(arg(a, 0)).V }),
		"opacity":              style(func(s *ui.Style, a []goja.Value) { s.Opacity = num(arg(a, 0)) }),
		"font_weight":          style(func(s *ui.Style, a []goja.Value) { s.Weight = int(num(arg(a, 0))) }),
		"spin":                 style(func(s *ui.Style, a []goja.Value) { s.SpinMS = num(arg(a, 0)) }),

		"id": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			n.ID = arg(a, 0).String()
			return nil
		},
		"tooltip": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			n.Tooltip = arg(a, 0).String()
			return nil
		},
		// Accepted, with no effect here: a scrollbar's look, and the cursor.
		"mode": func(*Host, *ui.Node, *goja.Object, []goja.Value) goja.Value { return nil },
		"child": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			h.addChild(n, arg(a, 0))
			return nil
		},
		"children": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			h.iterate(arg(a, 0), func(v goja.Value) { h.addChild(n, v) })
			return nil
		},
		"when": func(h *Host, n *ui.Node, this *goja.Object, a []goja.Value) goja.Value {
			if !arg(a, 0).ToBoolean() {
				return nil
			}
			return h.call(arg(a, 1), this)
		},
		"map": func(h *Host, n *ui.Node, this *goja.Object, a []goja.Value) goja.Value {
			return h.call(arg(a, 0), this)
		},
		"hover": func(h *Host, n *ui.Node, this *goja.Object, a []goja.Value) goja.Value {
			// The callback styles a scratch element; its setters become
			// n's hover style.
			scratch := &ui.Node{S: ui.DefaultStyle()}
			prev := h.recording
			h.recording = scratch
			h.call(arg(a, 0), h.newElement(scratch))
			h.recording = prev
			n.Hover = append(n.Hover, scratch.Hover...)
			return nil
		},
		"track_scroll": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			if o, ok := arg(a, 0).(*goja.Object); ok {
				if sh, ok := o.Get("__s9scroll").Export().(*scrollHandle); ok {
					n.Scroll = sh.state
				}
			}
			return nil
		},
		"frames": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			h.iterate(arg(a, 0), func(v goja.Value) { n.Frames = append(n.Frames, v.String()) })
			n.FramesMS = num(arg(a, 1))
			return nil
		},
		"on_click":        h2("click"),
		"on_hover":        h2("hover"),
		"on_scroll_wheel": h2("wheel"),
		"on_mouse_down":   hButton("down"),
		"on_mouse_up":     hButton("up"),
		"on_size_change": func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
			fn, ok := goja.AssertFunction(arg(a, 0))
			if !ok {
				return nil
			}
			inst := h.cur
			var lastW, lastH float32 = -1, -1
			n.OnSize = func(w, hh float32) {
				if w == lastW && hh == lastH {
					return
				}
				lastW, lastH = w, hh
				h.later(func() { h.invoke(inst, fn, h.vm.ToValue(map[string]any{"width": w, "height": hh})) })
			}
			return nil
		},
	} {
		methods[k] = v
	}
}

// h2 makes on_click, on_hover and on_scroll_wheel: fn(event, cx).
func h2(kind string) method {
	return func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
		h.setHandler(n, kind, arg(a, 0))
		return nil
	}
}

// hButton makes on_mouse_down and on_mouse_up: (button, fn(event, cx)).
func hButton(kind string) method {
	return func(h *Host, n *ui.Node, _ *goja.Object, a []goja.Value) goja.Value {
		h.setHandler(n, kind+":"+arg(a, 0).String(), arg(a, 1))
		return nil
	}
}

func (h *Host) setHandler(n *ui.Node, kind string, f goja.Value) {
	fn, ok := goja.AssertFunction(f)
	if !ok {
		return
	}
	if n.On == nil {
		n.On = map[string]ui.Handler{}
	}
	inst := h.cur
	n.On[kind] = func(ev map[string]any) bool {
		return h.invoke(inst, fn, h.vm.ToValue(ev))
	}
}

func (h *Host) addChild(n *ui.Node, v goja.Value) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return
	}
	if k := nodeOf(v); k != nil {
		n.Kids = append(n.Kids, k)
		return
	}
	switch x := v.Export().(type) {
	case string:
		n.Kids = append(n.Kids, &ui.Node{Kind: ui.Text, Text: x, S: ui.DefaultStyle()})
	case bool:
		n.Kids = append(n.Kids, &ui.Node{Kind: ui.Text, Text: strconv.FormatBool(x), S: ui.DefaultStyle()})
	case int64, float64:
		n.Kids = append(n.Kids, &ui.Node{Kind: ui.Text, Text: v.String(), S: ui.DefaultStyle()})
	default:
		h.Missing["child(<non-element>)"]++
	}
}

func (h *Host) iterate(v goja.Value, fn func(goja.Value)) {
	o, ok := v.(*goja.Object)
	if !ok {
		return
	}
	l := o.Get("length")
	if l == nil {
		return
	}
	for i := int64(0); i < l.ToInteger(); i++ {
		fn(o.Get(strconv.FormatInt(i, 10)))
	}
}

func (h *Host) call(f goja.Value, args ...goja.Value) goja.Value {
	fn, ok := goja.AssertFunction(f)
	if !ok {
		return nil
	}
	v, err := fn(goja.Undefined(), args...)
	if err != nil {
		panic(err)
	}
	if goja.IsUndefined(v) {
		return nil
	}
	return v
}

// Implemented is every method name the spike implements by name, sorted;
// scaled variants are recognised besides these.
func Implemented() []string {
	var out []string
	for k := range methods {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsImplemented says whether a gpui-kit element method name works here.
func IsImplemented(name string) bool {
	if _, ok := methods[name]; ok {
		return true
	}
	_, ok := scaled(name)
	return ok
}

var _ = fmt.Sprint
