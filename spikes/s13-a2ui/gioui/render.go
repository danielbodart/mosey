// Package gioui draws spike S13's A2UI surfaces with Gio: the layout
// surface that the user owns, with far-side panels in its Panel slots and
// moseygui's terminal in its Terminal slots (G18). It is the whole
// renderer for mosey's catalog, so its line count is the answer to "how
// much code is a data-driven UI layer".
//
// It needs no cgo: only the program that opens a window or the headless
// renderer does.
package gioui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
)

// Host draws a layout and the panels in its slots.
type Host struct {
	Th     *material.Theme
	Layout *a2ui.Surface
	Panels *a2ui.Surfaces
	// Terminal draws the terminal of a session: moseygui's own widget,
	// never the document's.
	Terminal func(gtx layout.Context, session string) layout.Dimensions
	// Action gets each event a press makes: for a far-side surface it goes
	// back to that program; for the layout it is a local command.
	Action func(m a2ui.Message)

	clicks map[string]*widget.Clickable
}

// ctx is where a component is drawn: its surface, and the data-model
// path that relative paths start from inside a template.
type ctx struct {
	s     *a2ui.Surface
	scope a2ui.Pointer
}

func (h *Host) click(key string) *widget.Clickable {
	if h.clicks == nil {
		h.clicks = map[string]*widget.Clickable{}
	}
	c, ok := h.clicks[key]
	if !ok {
		c = new(widget.Clickable)
		h.clicks[key] = c
	}
	return c
}

// Frame draws the layout surface.
func (h *Host) Frame(gtx layout.Context) layout.Dimensions {
	paint.Fill(gtx.Ops, bg)
	return h.comp(gtx, ctx{s: h.Layout}, "root")
}

var (
	bg      = color.NRGBA{0x1e, 0x1f, 0x24, 0xff}
	panelBg = color.NRGBA{0x2a, 0x2c, 0x33, 0xff}
	accent  = color.NRGBA{0x5c, 0x9c, 0xf5, 0xff}
	fg      = color.NRGBA{0xdd, 0xdd, 0xdd, 0xff}
	marks   = map[string]color.NRGBA{
		"idle": {0x88, 0x88, 0x88, 0xff}, "working": {0xe5, 0xb4, 0x3c, 0xff},
		"blocked": {0xe5, 0x5c, 0x5c, 0xff}, "done": {0x5c, 0xc0, 0x7a, 0xff},
	}
)

// resolve is a dynamic value in c.
func resolve(c ctx, d a2ui.Dyn) a2ui.Value {
	switch d.Kind {
	case a2ui.DPath:
		v, _ := c.s.Data.Lookup(c.path(d.Path))
		return v
	case a2ui.DCall:
		if d.Call.Fn == "formatString" && len(d.Call.Args) == 1 {
			return a2ui.StrV(format(c, resolve(c, d.Call.Args[0].V).String()))
		}
		return a2ui.Value{}
	}
	return d.Lit
}

// path makes p absolute: a relative path starts at the template's item.
func (c ctx) path(p string) a2ui.Pointer {
	if strings.HasPrefix(p, "/") {
		ptr, _ := a2ui.ParsePointer(p)
		return ptr
	}
	rel, _ := a2ui.ParsePointer("/" + p)
	return append(append(a2ui.Pointer{}, c.scope...), rel...)
}

// format is formatString's ${path} interpolation, and nothing more: no
// nested calls (G18, bounded expressions).
func format(c ctx, s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "${")
		j := strings.Index(s[max(i, 0):], "}")
		if i < 0 || j < 0 {
			return b.String() + s
		}
		b.WriteString(s[:i])
		v, _ := c.s.Data.Lookup(c.path(s[i+2 : i+j]))
		b.WriteString(v.String())
		s = s[i+j+1:]
	}
}

func str(c ctx, comp *a2ui.Component, name string) string {
	if p, ok := comp.Get(name); ok {
		return resolve(c, p.Dyn).String()
	}
	return ""
}

func enum(comp *a2ui.Component, name, def string) string {
	if p, ok := comp.Get(name); ok {
		return p.Enum
	}
	return def
}

func (h *Host) comp(gtx layout.Context, c ctx, id string) layout.Dimensions {
	comp, ok := c.s.Comps[id]
	if !ok {
		return layout.Dimensions{} // A2UI: skip invalid references
	}
	switch comp.Type {
	case "Column", "Row":
		axis := layout.Vertical
		if comp.Type == "Row" {
			axis = layout.Horizontal
		}
		sp := map[string]layout.Spacing{"start": layout.SpaceEnd, "center": layout.SpaceSides,
			"end": layout.SpaceStart, "spaceBetween": layout.SpaceBetween}[enum(&comp, "justify", "start")]
		return layout.Flex{Axis: axis, Spacing: sp}.Layout(gtx, h.children(c, &comp, nil)...)
	case "Text":
		l := material.Body1(h.Th, str(c, &comp, "text"))
		switch enum(&comp, "variant", "body") {
		case "caption":
			l = material.Caption(h.Th, l.Text)
		case "title":
			l = material.H6(h.Th, l.Text)
		}
		l.Color = fg
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
	case "Button":
		btn := h.click(c.s.ID + "/" + id + c.scope.String())
		if btn.Clicked(gtx) {
			h.press(c, &comp)
		}
		child, _ := comp.Get("child")
		b := material.ButtonLayout(h.Th, btn)
		b.Background = accent
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return h.comp(gtx, c, child.Child)
				})
			})
		})
	case "Terminal":
		return h.Terminal(gtx, str(c, &comp, "session"))
	case "TabStrip", "SessionList":
		return h.selector(gtx, c, &comp)
	case "StatusMark":
		col, ok := marks[str(c, &comp, "status")]
		if !ok {
			col = marks["idle"]
		}
		return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Dp(10)
			paint.FillShape(gtx.Ops, col, clip.Ellipse{Max: image.Pt(sz, sz)}.Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(sz, sz)}
		})
	case "Progress":
		p, _ := comp.Get("value")
		v := min(max(resolve(c, p.Dyn).N, 0), 1)
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			w, ht := gtx.Constraints.Max.X, gtx.Dp(6)
			paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, ht)}.Op())
			paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(int(float64(w)*v), ht)}.Op())
			return layout.Dimensions{Size: image.Pt(w, ht)}
		})
	case "Panel":
		return h.slot(gtx, enum(&comp, "slot", "side"))
	}
	return layout.Dimensions{}
}

// children are a container's children as flex children, with each
// child's weight; wrap, if set, wraps each one (the selectors).
func (h *Host) children(c ctx, comp *a2ui.Component, wrap func(gtx layout.Context, c ctx, id string, w layout.Widget) layout.Dimensions) []layout.FlexChild {
	ch, _ := comp.Get("children")
	type item struct {
		c  ctx
		id string
	}
	var items []item
	if ch.Children.Template {
		list, _ := c.s.Data.Lookup(c.path(ch.Children.Path))
		base := c.path(ch.Children.Path)
		for i := range list.A {
			items = append(items, item{ctx{c.s, append(append(a2ui.Pointer{}, base...), itoa(i))}, ch.Children.Comp})
		}
	} else {
		for _, id := range ch.Children.IDs {
			items = append(items, item{c, id})
		}
	}
	out := make([]layout.FlexChild, 0, len(items))
	for _, it := range items {
		w := func(gtx layout.Context) layout.Dimensions { return h.comp(gtx, it.c, it.id) }
		if wrap != nil {
			inner := w
			w = func(gtx layout.Context) layout.Dimensions { return wrap(gtx, it.c, it.id, inner) }
		}
		if cc, ok := it.c.s.Comps[it.id]; ok {
			if p, ok := cc.Get("weight"); ok {
				out = append(out, layout.Flexed(float32(resolve(it.c, p.Dyn).N), w))
				continue
			}
		}
		out = append(out, layout.Rigid(w))
	}
	return out
}

// selector is TabStrip and SessionList: a press writes the item's key to
// the bound selected path, in the local data model only (A2UI's two-way
// binding).
func (h *Host) selector(gtx layout.Context, c ctx, comp *a2ui.Component) layout.Dimensions {
	sel, _ := comp.Get("selected")
	selected := resolve(c, sel.Dyn).String()
	keyPath := str(c, comp, "key")
	if keyPath == "" {
		keyPath = "id"
	}
	axis := layout.Horizontal
	if comp.Type == "SessionList" {
		axis = layout.Vertical
	}
	wrap := func(gtx layout.Context, ic ctx, id string, w layout.Widget) layout.Dimensions {
		k, _ := ic.s.Data.Lookup(ic.path(keyPath))
		btn := h.click(c.s.ID + "/" + comp.ID + ic.scope.String())
		if btn.Clicked(gtx) && sel.Dyn.Kind == a2ui.DPath {
			if d, err := c.s.Data.Set(c.path(sel.Dyn.Path), k); err == nil {
				c.s.Data = d
			}
		}
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			d := layout.UniformInset(unit.Dp(4)).Layout(gtx, w)
			call := m.Stop()
			col := bg
			if k.String() == selected {
				col = panelBg
			}
			paint.FillShape(gtx.Ops, col, clip.Rect{Max: d.Size}.Op())
			if k.String() == selected && axis == layout.Horizontal {
				paint.FillShape(gtx.Ops, accent, clip.Rect{Min: image.Pt(0, d.Size.Y-gtx.Dp(2)), Max: d.Size}.Op())
			}
			call.Add(gtx.Ops)
			return d
		})
	}
	return layout.Flex{Axis: axis}.Layout(gtx, h.children(c, comp, wrap)...)
}

// slot draws every far-side surface that asked for this slot.
func (h *Host) slot(gtx layout.Context, name string) layout.Dimensions {
	var shown []*a2ui.Surface
	for _, s := range h.Panels.S {
		if s.Slot == name {
			shown = append(shown, s)
		}
	}
	if len(shown) == 0 {
		return layout.Dimensions{}
	}
	children := make([]layout.FlexChild, len(shown))
	for i, s := range shown {
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > gtx.Dp(480) { // a side panel; on a phone, the full width
				gtx.Constraints.Max.X = gtx.Dp(320)
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			m := op.Record(gtx.Ops)
			d := layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return h.comp(gtx, ctx{s: s}, "root")
			})
			call := m.Stop()
			paint.FillShape(gtx.Ops, panelBg, clip.Rect{Max: d.Size}.Op())
			call.Add(gtx.Ops)
			return d
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// press sends a button's action: its event with the context resolved
// now, from the data the user sees (A2UI v1.0 "Agent actions").
func (h *Host) press(c ctx, comp *a2ui.Component) {
	a, _ := comp.Get("action")
	if a.Action.Event == "" || h.Action == nil {
		return
	}
	m := a2ui.Message{Kind: a2ui.MAction, Surface: c.s.ID, Name: a.Action.Event, Source: comp.ID}
	for _, arg := range a.Action.Context {
		m.Context = append(m.Context, a2ui.F(arg.K, resolve(c, arg.V)))
	}
	h.Action(m)
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
