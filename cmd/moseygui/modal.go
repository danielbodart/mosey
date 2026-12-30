package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// A Modal (stage 3 step 10 of docs/plans/base-catalog-and-themes.md,
// B6): its trigger draws where the Modal is, and a press there opens a
// dialog with its content. Whether it is open is the renderer's own
// state, by the node's key, closed at the start, as in A2UI's renderers
// (an "isOpen" state): it goes to no one, and the catalog and the wire
// do not change. The dialog draws inside its own surface's panel, below
// the frame, over a scrim clipped to the panel, so the frame stays
// readable and no surface can cover another one's (B6, ui.md §13).
// Escape, the close button or a click on the scrim closes it, as A2UI's
// renderers do; Tab stays inside it (view.Parts). The look is the
// theme's modal.* tokens (theme.Modal), so a native look is a theme.
//
// B6 leaves open a dialog in a child surface with a frame of its own.
// Nothing here rules it out: the open state and the keys are view's and
// this file's, and only dialog says where the dialog draws.

// The parts of a Modal that take presses, each with its own Clickable
// (modalClick).
const (
	modalTrigger = iota
	modalScrim
	modalDialog
	modalClose
)

// modalClick is the Clickable of the part of the Modal k, made at its
// first frame.
func (d *uiWidgets) modalClick(k nodeKey, part int) *widget.Clickable {
	d.used[k] = true
	ck := choiceKey{k, part}
	c, ok := d.modalClicks[ck]
	if !ok {
		c = new(widget.Clickable)
		d.modalClicks[ck] = c
	}
	return c
}

// modalOpen says whether the Modal n of the surface seq is open.
func (d *uiWidgets) modalOpen(seq uint64, n *uiview.Node) bool {
	_, ok := d.modals[nodeKey{seq, n.Key}]
	return ok && len(n.Children) == 2
}

// openModal opens the Modal n of the surface seq, from a press on its
// trigger. The press is the user's act, so the surface takes the focus
// (uilayout.Focus), and the selection goes to the dialog's first stop,
// its close button, as a dialog takes the focus when it opens [A2UI's
// renderers: the browser's showModal() and Flutter's focus scope; WAI-ARIA
// APG, Dialog (Modal) pattern: "When a dialog opens, focus moves to an
// element inside the dialog"]. The selection before it comes back when
// it closes. A Modal with no content, whose trigger's checks fail, or
// in the local layout, does not open. The harness reads the line.
func (d *uiWidgets) openModal(seq uint64, n *uiview.Node) {
	k := nodeKey{seq, n.Key}
	if _, ok := d.modals[k]; ok || seq == 0 || len(n.Children) != 2 {
		return
	}
	if n.Children[0].Invalid {
		// A Modal opens only when its trigger's checks pass [A2UI's
		// Flutter renderer: the trigger's isValid].
		uilogf("surface modal id=%d source=%s not opened: its trigger's checks fail", seq, a2ui.LogID(n.ID))
		return
	}
	d.modals[k] = d.sel[seq]
	keylogf("surface modal id=%d source=%s open=true", seq, a2ui.LogID(n.ID))
	d.focus.Take(seq)
	if parts := d.parts(seq); len(parts) > 0 && parts[0].Modal == n {
		d.setSelection(seq, parts, uiview.On(n))
	}
}

// closeModal closes the Modal n of the surface seq, and puts the
// selection back on its trigger [WAI-ARIA APG, Dialog (Modal) pattern:
// "When a dialog closes, focus returns ... to the element that invoked
// the dialog"; A2UI's Flutter renderer gives the focus back the same
// way]: the stop of the trigger that the selection was on before it
// opened, else the trigger's first stop, else the surface's first
// (view.Initial). A Modal open inside its content goes with it: no frame
// draws it again, so its state is dropped (endFrame).
func (d *uiWidgets) closeModal(seq uint64, n *uiview.Node) {
	k := nodeKey{seq, n.Key}
	prev, ok := d.modals[k]
	if !ok {
		return
	}
	delete(d.modals, k)
	keylogf("surface modal id=%d source=%s open=false", seq, a2ui.LogID(n.ID))
	parts := d.parts(seq)
	d.setSelection(seq, parts, uiview.Closed(parts, n, prev))
}

// modal draws a Modal where it is: its trigger only. A click anywhere on
// the trigger opens it, also where a Button of the trigger takes the
// click and sends its own action, as A2UI's renderers do (the trigger's
// wrapper takes the click, and the Button in it too). When the trigger
// has no stop, the Modal is a stop itself, and the selection draws its
// ring round the trigger. An open Modal's dialog draws after the
// surface's tree (renderer.surface, dialog).
func (r *renderer) modal(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	if len(n.Children) == 0 {
		return layout.Dimensions{}
	}
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	c := d.modalClick(k, modalTrigger)
	for c.Clicked(gtx) {
		r.hit = true
		d.openModal(seq, n)
	}
	if c.Pressed() {
		r.hit = true
	}
	open := seq != 0 && d.modalOpen(seq, n)
	selected := seq != 0 && !open && d.selected(seq, n.Key)
	var ring op.CallOp
	dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		td := r.node(gtx, seq, n.Children[0])
		if selected {
			m := op.Record(gtx.Ops)
			r.selectionRing(gtx, image.Rectangle{Max: td.Size}, r.f.th.Button("default").Radius)
			ring = m.Stop()
		}
		return td
	})
	ring.Add(gtx.Ops)
	if seq != 0 {
		r.placed = append(r.placed, placedAt{kind: placedTrigger, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
		if open {
			r.modals = append(r.modals, n)
		}
	}
	return dims
}

// dialogs draws the dialog of each open Modal that the surface seq's
// tree drew, in area: the surface's panel below its frame, from the top
// left of the surface. A Modal open in a dialog's content draws after
// it, so over it.
func (r *renderer) dialogs(gtx layout.Context, seq uint64, area image.Rectangle) {
	for len(r.modals) > 0 {
		n := r.modals[0]
		r.modals = r.modals[1:]
		r.dialog(gtx, seq, n, area)
	}
}

// dialog draws the open Modal n's dialog in area (modal.shape dialog): a
// scrim over all of area, which a click closes, and on it, in the
// centre, a dialog of modal.min-width to modal.max-width and at least
// modal.margin inside area, with modal.padding inside its edge, the
// close button at its top right and the content below it. The content
// is cut to the dialog: a content too high for the panel does not show
// in full, as a surface too high for its place does not (ui.md §11).
func (r *renderer) dialog(gtx layout.Context, seq uint64, n *uiview.Node, area image.Rectangle) {
	k := nodeKey{seq, n.Key}
	d := r.wd
	th := r.f.th
	st := th.Modal()
	scrim, box, closer := d.modalClick(k, modalScrim), d.modalClick(k, modalDialog), d.modalClick(k, modalClose)
	for scrim.Clicked(gtx) {
		r.hit = true
		d.closeModal(seq, n)
	}
	for closer.Clicked(gtx) {
		r.hit = true
		d.closeModal(seq, n)
	}
	// A press on the dialog off its controls does nothing: the dialog
	// takes it, so that the scrim under it does not.
	for box.Clicked(gtx) {
		r.hit = true
	}
	if scrim.Pressed() || closer.Pressed() || box.Pressed() {
		r.hit = true
	}
	dp := func(v float64) int { return gtx.Dp(unit.Dp(float32(v))) }
	size := area.Size()
	at := op.Offset(area.Min).Push(gtx.Ops)
	defer at.Pop()
	g := gtx
	g.Constraints = layout.Exact(size)
	scrim.Layout(g, func(gtx layout.Context) layout.Dimensions {
		paint.FillShape(gtx.Ops, st.Scrim, clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	})
	r.placed = append(r.placed, placedAt{kind: placedScrim, key: k, source: n.ID, rect: area})

	margin, pad, side := dp(st.Margin), dp(st.Pad), dp(st.Close)
	maxW := max(min(dp(st.MaxWidth), size.X-2*margin), 0)
	minW := min(dp(st.MinWidth), maxW)
	maxH := max(size.Y-2*margin, 0)
	gc := gtx
	gc.Constraints = layout.Constraints{
		Min: image.Pt(max(minW-2*pad, 0), 0),
		Max: image.Pt(max(maxW-2*pad, 0), max(maxH-2*pad-side, 0)),
	}
	fill := over(st.Fill, r.panel())
	ground := r.ground
	r.ground = fill
	from := len(r.placed)
	m := op.Record(gtx.Ops)
	cd := r.flex(gc, seq, layout.Vertical, "start", "stretch", n.Children[1:2])
	content := m.Stop()
	r.ground = ground
	w := min(max(cd.Size.X+2*pad, minW), maxW)
	h := min(cd.Size.Y+2*pad+side, maxH)
	rect := image.Rectangle{Max: image.Pt(w, h)}
	off := image.Pt((size.X-w)/2, (size.Y-h)/2)
	inner := image.Pt(pad, pad+side)
	r.moved(from, area.Min.Add(off).Add(inner))
	rr := min(dp(st.Radius), w/2, h/2)

	selected := d.selected(seq, n.Key)
	t := op.Offset(off).Push(gtx.Ops)
	g.Constraints = layout.Exact(rect.Size())
	box.Layout(g, func(gtx layout.Context) layout.Dimensions {
		shape := clip.UniformRRect(rect, rr)
		paint.FillShape(gtx.Ops, fill, shape.Op(gtx.Ops))
		cut := shape.Push(gtx.Ops)
		ct := op.Offset(inner).Push(gtx.Ops)
		content.Add(gtx.Ops)
		ct.Pop()
		cut.Pop()
		if st.Edge.A != 0 {
			edgeLine(gtx, rect, rr, dp(st.Width), over(st.Edge, fill))
		}
		// The close button, a square of modal.close.size at the top
		// right, inside the padding, with the icon close in its centre.
		ca := image.Rectangle{Min: image.Pt(w-pad-side, pad), Max: image.Pt(w-pad, pad+side)}
		cl := op.Offset(ca.Min).Push(gtx.Ops)
		gx := gtx
		gx.Constraints = layout.Exact(ca.Size())
		closer.Layout(gx, func(gtx layout.Context) layout.Dimensions {
			if closer.Hovered() || closer.Pressed() {
				paint.FillShape(gtx.Ops, over(th.HoverTint(), fill), clip.Ellipse{Max: ca.Size()}.Op(gtx.Ops))
			}
			if path, ibox, ok := r.iconPath("close", nil); ok {
				glyph := min(dp(st.Glyph), side)
				it := op.Offset(image.Pt((side-glyph)/2, (side-glyph)/2)).Push(gtx.Ops)
				drawIcon(gtx, path, ibox, glyph, st.Icon)
				it.Pop()
			}
			return layout.Dimensions{Size: ca.Size()}
		})
		if selected {
			r.selectionRing(gtx, image.Rectangle{Max: ca.Size()}, st.Close/2)
		}
		cl.Pop()
		r.placed = append(r.placed, placedAt{kind: placedClose, key: k, source: n.ID, rect: ca.Add(area.Min).Add(off)})
		return layout.Dimensions{Size: rect.Size()}
	})
	t.Pop()
	r.placed = append(r.placed, placedAt{kind: placedDialog, key: k, source: n.ID, rect: rect.Add(area.Min).Add(off)})
}
