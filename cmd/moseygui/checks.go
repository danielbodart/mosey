package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/checks"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
)

// checked draws the input n by draw, then the messages of its failed
// checks under it, each a Text caption: an error in color.error, a
// warning or an info in the caption's colour (ui.md §7, "A check"). A
// failed check of severity error gives the input the error edge: edge
// says that draw has none of its own, so it goes round the whole input
// here, as A2UI's renderers mark an invalid input [A2UI web_core: the
// input's error state]. An input with no failed check draws as it is.
func (r *renderer) checked(gtx layout.Context, n *uiview.Node, edge bool, draw func(layout.Context) layout.Dimensions) layout.Dimensions {
	if len(n.Messages) == 0 {
		return draw(gtx)
	}
	th := r.f.th
	d := draw(gtx)
	if edge && n.Invalid {
		rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
		edgeLine(gtx, image.Rectangle{Max: d.Size}, rr, gtx.Dp(unit.Dp(float32(th.FieldErrorEdge))), th.Error)
	}
	size := d.Size
	size.Y += gtx.Dp(unit.Dp(float32(th.Gap)))
	for _, m := range n.Messages {
		colour := th.Error
		if m.Severity != checks.SeverityError {
			colour = th.TextColour("caption", r.on)
		}
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(gtx.Constraints.Max.X, max(gtx.Constraints.Max.Y-size.Y, 0))}
		off := op.Offset(image.Pt(0, size.Y)).Push(gtx.Ops)
		md := r.text(g, []markdown.Run{{Text: m.Text}}, "caption", colour)
		off.Pop()
		size.Y += md.Size.Y
		size.X = max(size.X, md.Size.X)
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(size)}
}
