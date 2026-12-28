package main

import (
	"image"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/images"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// picture draws an Image (B2, ui.md §7, §7.2): a box from its variant's
// tokens, and in it the picture, fitted as its fit says, as CSS's
// object-fit does [A2UI basic catalog, Image.fit]. A picture that does
// not decode draws nothing, and its box stays. An Image takes no input.
func (r *renderer) picture(gtx layout.Context, n *uiview.Node) layout.Dimensions {
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		src, size, ok := r.decoded(n.Image)
		// The picture keeps its box when its place is larger, as when a
		// Row stretches its children across (B32): it draws from the top
		// left, as an Icon does.
		want := r.pictureBox(gtx, n.Variant, size)
		box := image.Pt(min(want.X, gtx.Constraints.Max.X), min(want.Y, gtx.Constraints.Max.Y))
		if ok && box.X > 0 && box.Y > 0 {
			drawPicture(gtx, src, size, box, n.Fit, n.Variant == "avatar")
		}
		return layout.Dimensions{Size: gtx.Constraints.Constrain(box)}
	})
}

// decoded is m's picture as Gio draws it, and its size in pixels: from
// the window's cache, or decoded now and held there. ok is false for no
// picture, or one that does not decode (images.Decode).
func (r *renderer) decoded(m *a2ui.Image) (paint.ImageOp, image.Point, bool) {
	if m == nil {
		return paint.ImageOp{}, image.Point{}, false
	}
	size := image.Pt(m.Width, m.Height)
	k := images.KeyOf(m.Type, m.Data)
	c := &r.wd.pictures
	if src, ok, found := c.Get(k); found {
		return src, size, ok
	}
	pic, err := images.Decode(m.Type, m.Data, a2ui.MaxImagePixels)
	if err != nil {
		c.Put(k, paint.ImageOp{}, false, 0)
		return paint.ImageOp{}, size, false
	}
	src := paint.NewImageOp(pic)
	c.Put(k, src, true, m.Width*m.Height)
	return src, size, true
}

// pictureBox is the box of an Image of variant, as A2UI's guide
// suggests [A2UI basic_catalog_implementation_guide.md, Image]: a
// square for icon, avatar, smallFeature and mediumFeature; for
// largeFeature the width of its place at the picture's aspect, at most
// image.large.height tall; for header the width of its place and
// image.header.height. A place with no bound on its width, as in a
// horizontal List, gives largeFeature and header the width of the
// picture at their height.
func (r *renderer) pictureBox(gtx layout.Context, variant string, pic image.Point) image.Point {
	th := r.f.th
	dp := func(v float64) int { return gtx.Dp(unit.Dp(float32(v))) }
	square := func(v float64) image.Point { s := dp(v); return image.Pt(s, s) }
	maxW := gtx.Constraints.Max.X
	bounded := maxW < inf
	atHeight := func(h int) image.Point {
		if pic.X <= 0 || pic.Y <= 0 {
			return image.Pt(min(maxW, h), h)
		}
		return image.Pt(h*pic.X/pic.Y, h)
	}
	switch variant {
	case "icon":
		return square(th.ImageIcon)
	case "avatar":
		return square(th.ImageAvatar)
	case "smallFeature":
		return square(th.ImageSmall)
	case "largeFeature":
		h := dp(th.ImageLarge)
		if bounded && pic.X > 0 && pic.Y > 0 {
			h = min(h, maxW*pic.Y/pic.X)
		}
		return atHeight(h)
	case "header":
		h := dp(th.ImageHeader)
		if bounded {
			return image.Pt(maxW, h)
		}
		return atHeight(h)
	}
	return square(th.ImageMedium)
}

// inf is the size that Gio gives a List's child on the List's axis: no
// bound [gioui.org/layout, List].
const inf = 1e6

// drawPicture draws src, a picture of size pixels, in a box of box, as
// fit says: fill stretches it to the box; contain scales it to fit
// inside, and cover to cover the box; none draws it at one pixel for
// each dp; scaleDown is none or contain, whichever is smaller. All but
// fill keep the picture's aspect and centre it. Nothing draws outside
// the box, and an avatar's box is a circle [A2UI
// basic_catalog_implementation_guide.md, Image: avatar, "fully rounded
// corners"].
func drawPicture(gtx layout.Context, src paint.ImageOp, size, box image.Point, fit string, round bool) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	if round {
		defer clip.Ellipse{Max: box}.Push(gtx.Ops).Pop()
	} else {
		defer clip.Rect{Max: box}.Push(gtx.Ops).Pop()
	}
	bx, by := float32(box.X), float32(box.Y)
	px, py := float32(size.X), float32(size.Y)
	contain := min(bx/px, by/py)
	none := gtx.Metric.PxPerDp
	var sx, sy float32
	switch fit {
	case "contain":
		sx = contain
	case "cover":
		sx = max(bx/px, by/py)
	case "none":
		sx = none
	case "scaleDown":
		sx = min(none, contain)
	default:
		sx, sy = bx/px, by/py
	}
	if sy == 0 {
		sy = sx
	}
	at := f32.Pt((bx-px*sx)/2, (by-py*sy)/2)
	defer op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sx, sy)).Offset(at)).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	src.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}
