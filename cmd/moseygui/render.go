package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The renderer of catalog v1 (docs/spec/ui.md §7): it walks the tree
// that internal/gui/view makes of a surface and draws it with Gio. It
// reads nothing from the surface itself, so all that a hostile surface
// can reach is in view, with its tests and fuzz target.

// renderer draws the nodes of one frame.
type renderer struct {
	// wd is the widget state of the window that draws: each window has
	// its own event loop, and its own shaper, because a text.Shaper is
	// for one goroutine.
	wd     *uiWidgets
	shaper *text.Shaper
	mono   font.Font
	f      *uiFrame
	// terminal draws the session's terminal; nil in a surface's own
	// window, whose tree has no Terminal.
	terminal layout.Widget
	// press sends a press of a Button (window.pressed).
	press func(seq uint64, n *uiview.Node)
	// titleBar says that a surface's frame is its window's title bar
	// (ui.md §13, separate): a drag on it moves the window.
	titleBar bool
	// placed is where each Button and each surface of a surface was
	// drawn, from the top left of the area that the renderer drew in
	// (logSurfaceButtons, uilayout.Focus). Each node adds its own from its
	// own top left, and the node that placed it moves them (moved),
	// because Gio gives a widget no way to learn where it is.
	placed []placedAt
	// on is the look of the Button that is being drawn, from the
	// button's variant (theme.Button); nil outside a Button. Its text
	// takes its colours from it (theme.TextColour, ui.md §7.2).
	on *theme.ButtonStyle
	// hit says that a Button of the surface that is being drawn took a
	// press or a click in this frame, so the press does not move the
	// focus (ui.md §12). Surfaces do not nest, so one flag is enough.
	hit bool
}

// placedAt is one Button or surface that a frame drew, and where.
type placedAt struct {
	// surface says that it is a surface, key.seq; else it is a Button.
	surface bool
	key     nodeKey
	source  string
	// context is the Button's action context as JSON, when it has one,
	// so that the harness clicks the row of a given session, not only a
	// row (scripts/gui-smoke.sh).
	context string
	rect    image.Rectangle
}

// moved moves the placed rectangles from index start by off: the node
// that drew them is at off in its parent.
func (r *renderer) moved(start int, off image.Point) {
	for i := start; i < len(r.placed); i++ {
		r.placed[i].rect = r.placed[i].rect.Add(off)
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
		return r.text(gtx, n.Text, n.Variant, r.f.th.TextColour(n.Variant, r.on))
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
// knows where each child lands (renderer.placed).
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
		start := len(r.placed)
		m := op.Record(gtx.Ops)
		d := r.node(g, seq, kids[i])
		out[i] = laid{call: m.Stop(), size: d.Size, start: start, end: len(r.placed)}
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
			r.placed[j].rect = r.placed[j].rect.Add(off)
		}
		t := op.Offset(off).Push(gtx.Ops)
		l.call.Add(gtx.Ops)
		t.Pop()
		pos += main(l.size)
		size = max(size, cross(l.size))
	}
	return layout.Dimensions{Size: at(max(pos, minMain), max(size, minCross))}
}

// text draws s in colour c, in the size and weight of the theme's tokens
// for the variant (theme.Text, ui.md §7.2), wrapped to the width.
func (r *renderer) text(gtx layout.Context, s, variant string, c color.NRGBA) layout.Dimensions {
	ts := r.f.th.Text(variant)
	// Gio's weights are CSS's less 400: font.Normal is 0.
	size, weight := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp)), font.Weight(ts.Weight-400)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: c}.Add(gtx.Ops)
		material := m.Stop()
		f := r.mono
		f.Weight = weight
		gtx.Constraints.Min = image.Point{}
		return widget.Label{}.Layout(gtx, r.shaper, f, size, s, material)
	})
}

// inset draws w with the theme's pad (spacing.pad) on each side, and
// moves its buttons with it.
func (r *renderer) inset(gtx layout.Context, w layout.Widget) layout.Dimensions {
	start := len(r.placed)
	pad := unit.Dp(float32(r.f.th.Pad))
	d := layout.UniformInset(pad).Layout(gtx, w)
	p := gtx.Dp(pad)
	r.moved(start, image.Pt(p, p))
	return d
}

// button draws a Button and sends its action when it is clicked. Its
// Clickable takes no keyboard focus: the terminal asks for the focus in
// every frame (input.go), so after a press the keys still go where they
// went before it (ui.md §12). A click whose press came in the surface's
// UIClickDelay does nothing (ui.md §11): surface judged the press before
// it drew this button.
func (r *renderer) button(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	c, ok := d.clicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.clicks[k] = c
	}
	for c.Clicked(gtx) {
		r.hit = true
		if seq != 0 && !d.focus.Clicked(seq) {
			uilogf("surface click id=%d source=%s ignored: its press came in the click delay", seq, n.ID)
			continue
		}
		r.press(seq, n)
	}
	if c.Pressed() {
		r.hit = true
	}
	// The variant's tokens (theme.Button, ui.md §7.2): a fill, or none,
	// and the colour of the text in it.
	st := r.f.th.Button(n.Variant)
	bg := st.Fill
	if c.Hovered() && bg.A != 0 {
		bg = whiteOver(bg, barHover)
	}
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		start := len(r.placed)
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			on := r.on
			r.on = &st
			dims := r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
				return r.flex(gtx, seq, layout.Vertical, "start", n.Children)
			})
			r.on = on
			call := m.Stop()
			if bg.A != 0 {
				rr := gtx.Dp(unit.Dp(float32(st.Radius)))
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: dims.Size}, rr).Op(gtx.Ops))
			}
			call.Add(gtx.Ops)
			return dims
		})
		// A button inside a button's label is not one the harness
		// clicks: the outer one takes the press.
		r.placed = r.placed[:start]
		if seq != 0 {
			p := placedAt{key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}}
			// Only the harness reads it, so it is made only with the
			// key log on.
			if ctx := n.Action.Context; keylog && ctx.Kind == a2ui.Object && len(ctx.O) > 0 {
				p.context = string(a2ui.AppendValueJSON(nil, ctx))
			}
			r.placed = append(r.placed, p)
		}
		return dims
	})
}

// logSurfaceButtons writes to the key log where each surface's Button is
// when it moves: in a session's window from the top left of the layout's
// area below the bar, in a surface's own window from its top left. The
// harness clicks it there (scripts/gui-smoke.sh).
func (d *uiWidgets) logSurfaceButtons(bs []placedAt) {
	seen := map[nodeKey]bool{}
	for _, b := range bs {
		if b.surface {
			continue
		}
		seen[b.key] = true
		at := fmt.Sprintf("rect=%d,%d-%d,%d", b.rect.Min.X, b.rect.Min.Y, b.rect.Max.X, b.rect.Max.Y)
		if d.buttons[b.key] != b.context+at {
			d.buttons[b.key] = b.context + at
			keylogf("surface button id=%d source=%s %s", b.key.seq, b.source, at)
			if b.context != "" {
				keylogf("surface row id=%d source=%s context=%s %s", b.key.seq, b.source, b.context, at)
			}
		}
	}
	for k := range d.buttons {
		if !seen[k] {
			delete(d.buttons, k)
		}
	}
}

// pressed sends a press of n's action to the client (ui.md §6), or logs
// why not. A press on a Button of the local layout, seq 0, does its
// local action instead (ui.md §12); only the session's window draws the
// layout, so only its event loop gets here with seq 0. The surfaces' own
// windows call it too: for them it uses only the channel and the log.
func (w *window) pressed(seq uint64, n *uiview.Node) {
	if seq == 0 {
		keylogf("layout press id=%s", n.ID)
		w.localAction(n.Action.Name, true)
		return
	}
	// The renderer sends no action that breaks a bound of ui.md §6, and
	// says so here, where the press is logged. The hosts list's press is
	// held to it too: a host that it gives is one that the UI takes.
	if err := n.Action.Check(); err != nil {
		uilogf("surface press id=%d source=%s action=%s not sent: %v", seq, n.ID, n.Action.Name, err)
		return
	}
	if seq == hosts.Seq {
		// A press on a host of the hosts list stays here: it is a local
		// surface, with no owner on a socket (ui.md §7.1). It opens that
		// host's sessions list.
		h, ok := hosts.Host(n.Action)
		keylogf("hosts press host=%s", h)
		if ok {
			w.openSessions(h)
		}
		return
	}
	if w.pressConsent(seq, n.Action) {
		// A press on the copy question answers it, here: moseygui made
		// it, and no owner gets it (ui.md §7.4).
		keylogf("consent press id=%d source=%s action=%s", seq, n.ID, n.Action.Name)
		return
	}
	if w.pressList(seq, n.Action, n.ID) {
		// A press on a sessions list goes to that list's connection, not
		// the session's (ui.md §7.1).
		return
	}
	select {
	case w.uiDraw.presses <- n.Action:
		keylogf("surface press id=%d source=%s action=%s", seq, n.ID, n.Action.Name)
	default:
		uilogf("surface press id=%d source=%s action=%s dropped: %d presses wait", seq, n.ID, n.Action.Name, maxPresses)
	}
}

// list draws a List: its children from the top, scrolled. Its rows'
// Buttons are placed where this frame drew them, from the list's scroll
// position, so the focus and the key log know them as any other Button
// (logSurfaceButtons logs one again when the scroll moves it). A row
// that the list did not show this frame places nothing.
func (r *renderer) list(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	l, ok := d.lists[k]
	if !ok {
		l = &widget.List{List: layout.List{Axis: layout.Vertical}}
		d.lists[k] = l
	}
	start := len(r.placed)
	// Gio lays out the rows in no fixed order (a scroll back lays out
	// the rows before First last), so each row's placed rectangles are
	// kept by its index, from its own top left, and moved once the list
	// says where each shown row is.
	type row struct {
		placed []placedAt
		size   int
	}
	rows := map[int]row{}
	dims := l.List.Layout(gtx, len(n.Children), func(gtx layout.Context, i int) layout.Dimensions {
		from := len(r.placed)
		d := r.node(gtx, seq, n.Children[i])
		rows[i] = row{placed: slices.Clone(r.placed[from:]), size: d.Size.Y}
		r.placed = r.placed[:from]
		return d
	})
	r.placed = r.placed[:start]
	pos := l.List.Position
	area := image.Rectangle{Max: dims.Size}
	y := -pos.Offset
	for i := pos.First; i < pos.First+pos.Count; i++ {
		rw, ok := rows[i]
		if !ok {
			break
		}
		for _, p := range rw.placed {
			p.rect = p.rect.Add(image.Pt(0, y)).Intersect(area)
			if !p.rect.Empty() {
				r.placed = append(r.placed, p)
			}
		}
		y += rw.size
	}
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
	// The panels are a little translucent (ui.md §7.2), so the place is
	// the theme's surface under them.
	paint.FillShape(gtx.Ops, r.f.th.Surface, clip.Rect{Max: gtx.Constraints.Max}.Op())
	width, height := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	ss := r.f.placement.Places[n.ID]
	y := 0
	for i, s := range ss {
		// Each share ends where the shares so far end, so they add up to
		// the height, with no pixel lost.
		share := height*(i+1)/len(ss) - height*i/len(ss)
		g := gtx
		g.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, share)}
		start := len(r.placed)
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
	d := r.wd
	// The presses on the surface are judged before its buttons draw, so
	// that a click whose press came in the click delay is known to them,
	// also when the press and the release come in one frame (ui.md §11).
	tag := d.tag(s.Seq)
	counted := false
	for {
		// The filter takes the release too, so that the surface's handler
		// follows each press to its end as Gio's own widgets do.
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); !ok || e.Kind != pointer.Press {
			continue
		}
		if d.focus.Press(s.Seq, gtx.Now) {
			counted = true
		} else {
			uilogf("surface press id=%d ignored: in the click delay of %v after it appeared or moved", s.Seq, uilayout.ClickDelay)
		}
	}
	// The surface takes the presses in all of its space. Its buttons'
	// areas are inside this one, so Gio gives a press on a button to both
	// (Gio routes a press to the area under it and to the areas that hold
	// that one).
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, tag)
	r.hit = false
	defer func() {
		// A press that counted and was on no Button gives the surface the
		// focus; after a press on a Button the focus stays where it was
		// (ui.md §12).
		if counted && !r.hit && d.focus.Take(s.Seq) {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()

	facts := factsOf(r.f.pathOf(s), s, r.f.local(s), d.focus.At() == s.Seq)
	root := d.tree(s, r.f.lay)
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
		start := len(r.placed)
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := part(g)
		t.Pop()
		r.moved(start, image.Pt(0, y))
		y += d.Size.Y
	}
	call := m.Stop()
	size := image.Pt(gtx.Constraints.Max.X, min(y, gtx.Constraints.Max.Y))
	paint.FillShape(gtx.Ops, r.f.th.SurfaceContainer, clip.Rect{Max: size}.Op())
	call.Add(gtx.Ops)
	// Where it was drawn starts its click delay again when it changes
	// (uiDraw.endFrame).
	r.placed = append(r.placed, placedAt{surface: true, key: nodeKey{seq: s.Seq}, rect: image.Rectangle{Max: size}})
	return layout.Dimensions{Size: size}
}

// frame draws a surface's frame (ui.md §13): the hops joined by
// frame.Separator, a claim dimmed, the mark "unknown hop", then the
// label, on the trust colour; `bar` puts the label, or NeedsNewer, on a
// second line. The frame of the surface with the focus draws at full
// strength; the others draw dimmed, the trust colour at half strength
// over the panel. Its colours are fixed, not the theme's (framePanel). As
// a window's title bar (titleBar), a drag on it moves the window.
func (r *renderer) frame(gtx layout.Context, f frame.Facts, shape string) layout.Dimensions {
	bg := f.Colour()
	if !f.Focus {
		bg = mix(bg, framePanel, 0.5)
	}
	var top []layout.FlexChild
	piece := func(s string, c color.NRGBA) {
		top = append(top, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return r.frameText(gtx, s, c)
		}))
	}
	for i, h := range f.Hops {
		if i > 0 {
			piece(frame.Separator, frameDim)
		}
		c := frameText
		if h.Claim {
			c = frameDim
		}
		piece(h.Name, c)
	}
	if f.Unknown {
		if len(f.Hops) > 0 {
			piece(frame.Separator, frameDim)
		}
		piece(frame.UnknownMark, frameText)
	}
	second := f.Label
	if f.Unreadable {
		second = frame.NeedsNewer
		if f.Label != "" {
			second = f.Label + frame.LabelSeparator + frame.NeedsNewer
		}
	}
	if shape == "line" && second != "" {
		piece(frame.LabelSeparator+second, frameDim)
	}
	m := op.Record(gtx.Ops)
	dims := layout.UniformInset(framePad).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		lines := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, top...)
		})}
		if shape != "line" {
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return r.frameText(gtx, second, frameDim)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
	})
	call := m.Stop()
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: dims.Size}.Op())
	call.Add(gtx.Ops)
	if r.titleBar {
		area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
		system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
		area.Pop()
	}
	return dims
}

// frameText draws one piece of a frame on one line, cut with an ellipsis
// if it does not fit. An empty piece still takes its line's height, so a
// `bar` frame is always two lines: it is drawn as a space, which has the
// line's height and shows nothing.
func (r *renderer) frameText(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	if s == "" {
		s = " "
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	gtx.Constraints.Min = image.Point{}
	return widget.Label{MaxLines: 1}.Layout(gtx, r.shaper, r.mono, fontSize, s, material)
}

// mix is a at strength t over b, in sRGB, opaque.
func mix(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*t + float64(y)*(1-t) + 0.5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}
