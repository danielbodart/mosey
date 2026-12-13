package main

import (
	"fmt"
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/gui/frame"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The renderer of catalog v1 (docs/spec/ui.md §7): it walks the tree
// that internal/gui/view makes of a surface and draws it with Gio. It
// reads nothing from the surface itself, so all that a hostile surface
// can reach is in view, with its tests and fuzz target.

// renderer draws the nodes of one frame.
type renderer struct {
	w        *window
	f        *uiFrame
	terminal layout.Widget
	// buttons is where each Button of a surface was drawn, from the top
	// left of the layout's area (logSurfaceButtons). Each node adds its own
	// from its own top left, and the node that placed it moves them
	// (moved), because Gio gives a widget no way to learn where it is.
	buttons []buttonAt
}

// buttonAt is one Button that a frame drew, and where.
type buttonAt struct {
	key    nodeKey
	source string
	rect   image.Rectangle
}

// moved moves the buttons from index start by off: the node that drew
// them is at off in its parent.
func (r *renderer) moved(start int, off image.Point) {
	for i := start; i < len(r.buttons); i++ {
		r.buttons[i].rect = r.buttons[i].rect.Add(off)
	}
}

// node draws n, a node of the surface seq (0 for the local layout). A
// node with no room is not drawn, so the work of a frame follows what
// shows, not how many nodes a surface has. Its size never passes its
// constraints, also where an inset adds its padding, so no node can push
// the next one out of its place (ui.md §11, §13).
func (r *renderer) node(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	// The Terminal draws in every frame: it asks for the keyboard focus
	// there (input.go).
	if (gtx.Constraints.Max.X <= 0 || gtx.Constraints.Max.Y <= 0) && n.Type != "Terminal" {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	d := r.kind(gtx, seq, n)
	d.Size = gtx.Constraints.Constrain(d.Size)
	return d
}

// kind draws n by its type.
func (r *renderer) kind(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	switch n.Type {
	case "Column":
		return r.flex(gtx, seq, layout.Vertical, n.Justify, n.Children)
	case "Row":
		return r.flex(gtx, seq, layout.Horizontal, n.Justify, n.Children)
	case "Text":
		return r.text(gtx, n.Text, n.Variant, uiText)
	case "Button":
		return r.button(gtx, seq, n)
	case "List":
		return r.list(gtx, seq, n)
	case "Terminal":
		return r.terminal(gtx)
	case "Surfaces":
		return r.place(gtx, n)
	}
	return layout.Dimensions{}
}

// flex lays out a Row or a Column as Gio's layout.Flex does with its
// start alignment: the children with no weight first, each at its own
// size, then those with a weight share what is left by weight. justify
// shares the space up to the minimum size, as Flex's Spacing does
// [S13]. It is written here, not taken from Flex, so that the renderer
// knows where each child lands (renderer.buttons).
func (r *renderer) flex(gtx layout.Context, seq uint64, axis layout.Axis, justify string, kids []*uiview.Node) layout.Dimensions {
	main := func(p image.Point) int { return axis.Convert(p).X }
	cross := func(p image.Point) int { return axis.Convert(p).Y }
	at := func(m, c int) image.Point { return axis.Convert(image.Pt(m, c)) }
	maxMain, maxCross := main(gtx.Constraints.Max), cross(gtx.Constraints.Max)
	minMain, minCross := main(gtx.Constraints.Min), cross(gtx.Constraints.Min)

	type laid struct {
		call       op.CallOp
		size       image.Point
		start, end int
	}
	out := make([]laid, len(kids))
	draw := func(i int, cs layout.Constraints) {
		g := gtx
		g.Constraints = cs
		start := len(r.buttons)
		m := op.Record(gtx.Ops)
		d := r.node(g, seq, kids[i])
		out[i] = laid{call: m.Stop(), size: d.Size, start: start, end: len(r.buttons)}
	}
	used := 0
	var weights float32
	for i, k := range kids {
		if k.Weight > 0 {
			weights += k.Weight
			continue
		}
		draw(i, layout.Constraints{Min: at(0, minCross), Max: at(max(maxMain-used, 0), maxCross)})
		used += main(out[i].size)
	}
	if weights > 0 {
		left := max(maxMain-used, 0)
		given := 0
		var seen float32
		for i, k := range kids {
			if k.Weight <= 0 {
				continue
			}
			seen += k.Weight
			// Each share ends where the weights so far end, so the shares
			// add up to what was left, with no pixel lost.
			end := int(float32(left) * seen / weights)
			size := max(end-given, 0)
			given = end
			draw(i, layout.Constraints{Min: at(size, minCross), Max: at(size, maxCross)})
			used += main(out[i].size)
		}
	}
	space := max(minMain-used, 0)
	before, between := 0, 0
	switch justify {
	case "end":
		before = space
	case "center":
		before = space / 2
	case "spaceBetween":
		if len(kids) > 1 {
			between = space / (len(kids) - 1)
		}
	}
	pos, size := before, 0
	for i, l := range out {
		if i > 0 {
			pos += between
		}
		off := at(pos, 0)
		// The children were drawn in order, so their ranges of buttons
		// do not overlap.
		for j := l.start; j < l.end; j++ {
			r.buttons[j].rect = r.buttons[j].rect.Add(off)
		}
		t := op.Offset(off).Push(gtx.Ops)
		l.call.Add(gtx.Ops)
		t.Pop()
		pos += main(l.size)
		size = max(size, cross(l.size))
	}
	return layout.Dimensions{Size: at(max(pos, minMain), max(size, minCross))}
}

// text draws s in the variant's size and colour c, wrapped to the width.
func (r *renderer) text(gtx layout.Context, s, variant string, c color.NRGBA) layout.Dimensions {
	size, weight := uiBody, font.Normal
	switch variant {
	case "caption":
		size = uiCaption
	case "title":
		size, weight = uiTitle, font.Bold
	}
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: c}.Add(gtx.Ops)
		material := m.Stop()
		f := r.w.mono
		f.Weight = weight
		gtx.Constraints.Min = image.Point{}
		return widget.Label{}.Layout(gtx, r.w.shaper, f, size, s, material)
	})
}

// inset draws w with uiPad on each side, and moves its buttons with it.
func (r *renderer) inset(gtx layout.Context, w layout.Widget) layout.Dimensions {
	start := len(r.buttons)
	d := layout.UniformInset(uiPad).Layout(gtx, w)
	p := gtx.Dp(uiPad)
	r.moved(start, image.Pt(p, p))
	return d
}

// button draws a Button and sends its action when it is clicked. Its
// Clickable takes no keyboard focus: the terminal asks for the focus in
// every frame (input.go), so after a press the keys still go where they
// went before it (ui.md §12). The UIClickDelay of ui.md §11, no click on
// a moving target, comes in step 23 (d): until then a press is taken at
// once.
func (r *renderer) button(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := &r.w.uiDraw
	d.used[k] = true
	c, ok := d.clicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.clicks[k] = c
	}
	for c.Clicked(gtx) {
		r.w.pressed(seq, n)
	}
	bg := uiButton
	switch n.Variant {
	case "primary":
		bg = uiPrimary
	case "borderless":
		bg = color.NRGBA{}
	}
	if c.Hovered() && bg.A != 0 {
		bg = whiteOver(bg, barHover)
	}
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		start := len(r.buttons)
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			dims := r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
				return r.flex(gtx, seq, layout.Vertical, "start", n.Children)
			})
			call := m.Stop()
			if bg.A != 0 {
				rr := gtx.Dp(uiPad)
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: dims.Size}, rr).Op(gtx.Ops))
			}
			call.Add(gtx.Ops)
			return dims
		})
		// A button inside a button's label is not one the harness
		// clicks: the outer one takes the press.
		r.buttons = r.buttons[:start]
		if seq != 0 {
			r.buttons = append(r.buttons, buttonAt{key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
		}
		return dims
	})
}

// logSurfaceButtons writes to the key log where each surface's Button is, from
// the top left of the layout's area below the bar, when it moves: the
// harness clicks it there (scripts/gui-smoke.sh).
func (w *window) logSurfaceButtons(bs []buttonAt) {
	d := &w.uiDraw
	seen := map[nodeKey]bool{}
	for _, b := range bs {
		seen[b.key] = true
		at := fmt.Sprintf("rect=%d,%d-%d,%d", b.rect.Min.X, b.rect.Min.Y, b.rect.Max.X, b.rect.Max.Y)
		if d.buttons[b.key] != at {
			d.buttons[b.key] = at
			keylogf("surface button id=%d source=%s %s", b.key.seq, b.source, at)
		}
	}
	for k := range d.buttons {
		if !seen[k] {
			delete(d.buttons, k)
		}
	}
}

// pressed sends a press of n's action to the client (ui.md §6), or logs
// why not. The layout's own buttons get the local actions of step 23
// (e); until then a press on one does nothing.
func (w *window) pressed(seq uint64, n *uiview.Node) {
	if seq == 0 {
		uilogf("layout press id=%s action=%s: local actions come in step 23 (e)", n.ID, n.Action.Name)
		return
	}
	// The renderer sends no action that breaks a bound of ui.md §6, and
	// says so here, where the press is logged.
	if err := n.Action.Check(); err != nil {
		uilogf("surface press id=%d source=%s action=%s not sent: %v", seq, n.ID, n.Action.Name, err)
		return
	}
	select {
	case w.uiDraw.presses <- n.Action:
		keylogf("surface press id=%d source=%s action=%s", seq, n.ID, n.Action.Name)
	default:
		uilogf("surface press id=%d source=%s action=%s dropped: %d presses wait", seq, n.ID, n.Action.Name, maxPresses)
	}
}

// list draws a List: its children from the top, scrolled. A row's place
// moves with the scroll, so its buttons are not logged.
func (r *renderer) list(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := &r.w.uiDraw
	d.used[k] = true
	l, ok := d.lists[k]
	if !ok {
		l = &widget.List{List: layout.List{Axis: layout.Vertical}}
		d.lists[k] = l
	}
	start := len(r.buttons)
	dims := l.List.Layout(gtx, len(n.Children), func(gtx layout.Context, i int) layout.Dimensions {
		return r.node(gtx, seq, n.Children[i])
	})
	r.buttons = r.buttons[:start]
	return dims
}

// place draws the surfaces that the layout puts in the Surfaces n, each
// in its frame, stacked in the order that they were created (ui.md
// §11). It takes all of its space. Each of the n surfaces gets at most
// one n-th of the height, its frame at the top of it, and is cut to it.
// So no surface can push another one, or its frame, out of sight [D:
// Claude, 2026-12-13, Dan's standing call, ui.md §11].
func (r *renderer) place(gtx layout.Context, n *uiview.Node) layout.Dimensions {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	width, height := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	ss := r.f.placement.Places[n.ID]
	y := 0
	for i, s := range ss {
		// Each share ends where the shares so far end, so they add up to
		// the height, with no pixel lost.
		share := height*(i+1)/len(ss) - height*i/len(ss)
		g := gtx
		g.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, share)}
		start := len(r.buttons)
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		c := clip.Rect{Max: image.Pt(width, share)}.Push(gtx.Ops)
		d := r.surface(g, s, n.Frame)
		c.Pop()
		t.Pop()
		r.moved(start, image.Pt(0, y))
		y += min(d.Size.Y, share)
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// surface draws s with its frame, in the shape that its place gives,
// above its content. An unreadable surface has no content: its frame
// says why (ui.md §4.2).
func (r *renderer) surface(gtx layout.Context, s *a2ui.Surface, shape string) layout.Dimensions {
	facts := factsOf(r.f.path, s)
	root := r.w.tree(s)
	var parts []layout.Widget
	if !facts.Off {
		parts = append(parts, func(gtx layout.Context) layout.Dimensions { return r.frame(gtx, facts, shape) })
	}
	if root != nil {
		parts = append(parts, func(gtx layout.Context) layout.Dimensions { return r.node(gtx, s.Seq, root) })
	}
	m := op.Record(gtx.Ops)
	y := 0
	for _, part := range parts {
		g := gtx
		g.Constraints.Min.Y = 0
		g.Constraints.Max.Y = max(gtx.Constraints.Max.Y-y, 0)
		start := len(r.buttons)
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := part(g)
		t.Pop()
		r.moved(start, image.Pt(0, y))
		y += d.Size.Y
	}
	call := m.Stop()
	size := image.Pt(gtx.Constraints.Max.X, min(y, gtx.Constraints.Max.Y))
	paint.FillShape(gtx.Ops, uiPanel, clip.Rect{Max: size}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// frame draws a surface's frame (ui.md §13): the hops joined by
// frame.Separator, a claim dimmed, the mark "unknown hop", then the
// label, on the trust colour; `bar` puts the label, or NeedsNewer, on a
// second line. No surface has the focus before step 23 (d), so every
// frame draws dimmed: the trust colour at half strength over the panel.
func (r *renderer) frame(gtx layout.Context, f frame.Facts, shape string) layout.Dimensions {
	bg := f.Colour()
	if !f.Focus {
		bg = mix(bg, uiPanel, 0.5)
	}
	var top []layout.FlexChild
	piece := func(s string, c color.NRGBA) {
		top = append(top, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return r.frameText(gtx, s, c)
		}))
	}
	for i, h := range f.Hops {
		if i > 0 {
			piece(frame.Separator, uiDim)
		}
		c := uiText
		if h.Claim {
			c = uiDim
		}
		piece(h.Name, c)
	}
	if f.Unknown {
		if len(f.Hops) > 0 {
			piece(frame.Separator, uiDim)
		}
		piece(frame.UnknownMark, uiText)
	}
	second := f.Label
	if f.Unreadable {
		second = frame.NeedsNewer
		if f.Label != "" {
			second = f.Label + frame.LabelSeparator + frame.NeedsNewer
		}
	}
	if shape == "line" && second != "" {
		piece(frame.LabelSeparator+second, uiDim)
	}
	m := op.Record(gtx.Ops)
	dims := layout.UniformInset(uiPad).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		lines := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, top...)
		})}
		if shape != "line" {
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return r.frameText(gtx, second, uiDim)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
	})
	call := m.Stop()
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: dims.Size}.Op())
	call.Add(gtx.Ops)
	return dims
}

// frameText draws one piece of a frame on one line, cut with an ellipsis
// if it does not fit. An empty piece still takes its line's height, so a
// `bar` frame is always two lines.
func (r *renderer) frameText(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	if s == "" {
		return layout.Dimensions{Size: image.Pt(0, r.w.barCellH)}
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	gtx.Constraints.Min = image.Point{}
	return widget.Label{MaxLines: 1}.Layout(gtx, r.w.shaper, r.w.mono, fontSize, s, material)
}

// mix is a at strength t over b, in sRGB, opaque.
func mix(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*t + float64(y)*(1-t) + 0.5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}
