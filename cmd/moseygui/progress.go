package main

import (
	"image"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
)

// The ProgressBar of mosey's catalog (§4.1 of
// docs/plans/base-catalog-and-themes.md): a track and a fill. Every size,
// colour and time is the theme's (theme.Progress), so a native look is a
// theme. The arithmetic of the fill is uiview's (progress.go).

// progressBar draws a ProgressBar: a track the width of its place, with
// the fill on it, from its start to its value, or, when it is
// indeterminate, a fill that slides. It takes no press and no key. It
// places itself, so that the driver and AT-SPI find it, and so that the
// end of the frame knows which sliding bars show (askSlides): a bar asks for
// frames only from there, never from here, because the renderer also
// draws nodes that it then drops, such as a List's rows that it measures
// (widestRow).
func (r *renderer) progressBar(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	st := r.f.th.Progress()
	sliding := n.Variant == "indeterminate"
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		width := gtx.Constraints.Max.X
		high := max(gtx.Dp(unit.Dp(float32(st.Track))), 1)
		track := image.Rect(0, 0, width, high)
		phase := uiview.StillPhase
		if sliding && !drv.On() {
			phase = uiview.ProgressPhase(gtx.Now, st.Cycle)
		}
		from, to := uiview.ProgressFill(n, phase, st.Share)
		corner := min(gtx.Dp(unit.Dp(float32(st.Radius))), high/2)
		shape := clip.UniformRRect(track, corner)
		paint.FillShape(gtx.Ops, r.flat(st.Rest), shape.Op(gtx.Ops))
		// The fill is cut to the track's shape: its outer ends are the
		// track's, and its inner end is square, as Material 3's linear
		// indicator draws it.
		fill := image.Rect(int(from*float64(width)), 0, int(to*float64(width)), high)
		if !fill.Empty() {
			c := shape.Push(gtx.Ops)
			paint.FillShape(gtx.Ops, r.flat(st.Fill), clip.Rect(fill).Op())
			c.Pop()
		}
		r.placed = append(r.placed, placedAt{kind: placedProgress, key: nodeKey{seq, n.Key}, source: n.ID, rect: track, slides: sliding})
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, high))}
	})
}

// askSlides asks Gio for the next frame of the indeterminate ProgressBars
// that this frame of the window showed: the earliest time at which one
// of their fills has moved a pixel (uiview.ProgressNext). placed is what
// the frame drew, where the containers left it: a List drops the rows
// that it did not show, and a hidden tab and a closed Modal's content
// are not drawn. A bar shows when it is inside the window's area and
// inside its surface's panel as the frame placed it. So a bar asks for
// frames only while it shows (§4.1 of
// docs/plans/base-catalog-and-themes.md). It asks for none while the
// window is minimised, as the status mark's spinner does, and Gio draws
// a frame only at the compositor's frame callback, which a hidden window
// does not get. Under the driver the bars do not slide (progressBar), so
// it asks for none either: a screenshot then shows the same frame each
// time. The key log says how many sliding bars show, when that changes
// ("surface progress window=main sliding=1").
func (d *uiWidgets) askSlides(gtx layout.Context, placed []placedAt, st theme.ProgressStyle, window string, minimised bool) {
	panels := map[uint64]image.Rectangle{}
	for _, p := range placed {
		if p.kind == placedSurface {
			panels[p.key.seq] = p.rect
		}
	}
	area := image.Rectangle{Max: gtx.Constraints.Max}
	count := 0
	var next time.Time
	for _, p := range placed {
		if p.kind != placedProgress || !p.slides {
			continue
		}
		shown := p.rect.Intersect(area)
		if p.key.seq != 0 {
			// The layout's own nodes, seq 0, are in no panel.
			shown = shown.Intersect(panels[p.key.seq])
		}
		if shown.Empty() {
			continue
		}
		count++
		if at := uiview.ProgressNext(gtx.Now, st.Cycle, p.rect.Dx(), st.Share); next.IsZero() || at.Before(next) {
			next = at
		}
	}
	if count != d.sliding {
		keylogf("surface progress window=%s sliding=%d", window, count)
		d.sliding = count
	}
	if count > 0 && !minimised && !drv.On() {
		gtx.Execute(op.InvalidateCmd{At: next})
	}
}
