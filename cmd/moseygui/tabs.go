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

// A Tabs (stage 3 step 9 of docs/plans/base-catalog-and-themes.md, B7):
// a strip of titles, then the content of the active tab. Which tab is
// active is the renderer's own state, by the node's key, as A2UI's guide
// says ("Maintain a local selectedIndex state (defaulting to 0)"): it
// goes to no one, and the catalog and the wire do not change. The strip
// draws from the theme's tabs.* tokens (theme.Tabs, theme.Tab), so a
// native look is a theme.

// activeTab is the active tab of the Tabs n of the surface seq: the one
// that the user chose, held to n's tabs, or the first.
func (d *uiWidgets) activeTab(seq uint64, n *uiview.Node) int {
	return min(d.tabs[nodeKey{seq, n.Key}], max(len(n.Children)-1, 0))
}

// setTab makes the tab i of the Tabs n of the surface seq active, and
// logs it when it changed. The harness reads the line.
func (d *uiWidgets) setTab(seq uint64, n *uiview.Node, i int) {
	if i < 0 || i >= len(n.Children) || d.activeTab(seq, n) == i {
		return
	}
	d.tabs[nodeKey{seq, n.Key}] = i
	keylogf("surface tab id=%d source=%s tab=%d", seq, a2ui.LogID(n.ID), i)
}

// tabClick is the Clickable of the title i of the Tabs k, made at its
// first frame.
func (d *uiWidgets) tabClick(k nodeKey, i int) *widget.Clickable {
	d.used[k] = true
	ck := choiceKey{k, i}
	c, ok := d.tabClicks[ck]
	if !ok {
		c = new(widget.Clickable)
		d.tabClicks[ck] = c
	}
	return c
}

// tabsNode draws a Tabs: its strip of titles, which wraps at the width,
// then, tabs.gap below it, the child of the active tab, as wide as the
// Tabs. A click on a title makes its tab active, and keeps the focus
// where it was, as a press on a Button does (ui.md §12). The selection
// draws the focus ring round the active title.
func (r *renderer) tabsNode(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	th := r.f.th
	st := th.Tabs()
	for i := range n.Children {
		c := d.tabClick(k, i)
		for c.Clicked(gtx) {
			r.hit = true
			d.setTab(seq, n, i)
		}
		if c.Pressed() {
			r.hit = true
		}
	}
	active := d.activeTab(seq, n)
	selected := seq != 0 && d.selected(seq, n.Key)
	width := gtx.Constraints.Max.X
	strip := r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return r.tabStrip(gtx, seq, n, active, selected)
	})
	if len(n.Children) == 0 {
		return strip
	}
	y := strip.Size.Y + gtx.Dp(unit.Dp(float32(st.Gap)))
	g := gtx
	g.Constraints.Min = image.Pt(width, 0)
	g.Constraints.Max.Y = max(gtx.Constraints.Max.Y-y, 0)
	from := len(r.placed)
	t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	cd := r.flex(g, seq, layout.Vertical, "start", "stretch", n.Children[active:active+1])
	t.Pop()
	r.moved(from, image.Pt(0, y))
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, y+cd.Size.Y))}
}

// tabStrip draws the titles of the Tabs n from the left, each tabs.padding
// from its sides, in rows of tabs.height that wrap at the width, in the
// look of tabs.shape: an underline under the active title over a line
// along the strip, a pill round the active title, or segments in one
// outlined strip with the active one filled.
func (r *renderer) tabStrip(gtx layout.Context, seq uint64, n *uiview.Node, active int, selected bool) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	th := r.f.th
	st := th.Tabs()
	width := gtx.Constraints.Max.X
	h := gtx.Dp(unit.Dp(float32(st.H)))
	pad := gtx.Dp(unit.Dp(float32(st.Pad)))
	line := max(gtx.Dp(unit.Dp(float32(st.Width))), 1)
	rr := min(gtx.Dp(unit.Dp(float32(st.Radius))), h/2)

	// Each title is measured first, so that the rows are known before
	// any draws: a segmented row draws its edge round all of its titles.
	type title struct {
		call op.CallOp
		size image.Point
		at   image.Rectangle
	}
	titles := make([]title, len(n.Titles))
	x, y := 0, 0
	for i, s := range n.Titles {
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max.X = max(width-2*pad, 0)
		m := op.Record(gtx.Ops)
		ld := r.plainLabel(g, s, "body", th.Tab(i == active).Text)
		w := min(ld.Size.X+2*pad, width)
		if x > 0 && x+w > width {
			x, y = 0, y+h
		}
		titles[i] = title{call: m.Stop(), size: ld.Size, at: image.Rect(x, y, x+w, y+max(h, ld.Size.Y))}
		x += w
	}
	high := y + h
	if len(titles) > 0 {
		high = titles[len(titles)-1].at.Max.Y
	}
	if st.Shape == "segmented" {
		// One edge round each row of segments, a line between two
		// segments of a row, and the active one filled inside the edge,
		// under the lines.
		rowOf := func(t title) image.Rectangle {
			row := t.at
			for _, u := range titles {
				if u.at.Min.Y == t.at.Min.Y {
					row = row.Union(u.at)
				}
			}
			return row
		}
		if active < len(titles) {
			t := titles[active]
			outer := clip.UniformRRect(rowOf(t), rr).Push(gtx.Ops)
			paint.FillShape(gtx.Ops, r.flat(th.Tab(true).Fill), clip.Rect(t.at).Op())
			outer.Pop()
		}
		for _, t := range titles {
			if t.at.Min.X > 0 {
				paint.FillShape(gtx.Ops, r.flat(st.Line), clip.Rect(image.Rect(t.at.Min.X, t.at.Min.Y, t.at.Min.X+line, t.at.Max.Y)).Op())
			} else {
				edgeLine(gtx, rowOf(t), rr, line, r.flat(st.Line))
			}
		}
	}
	if st.Shape == "underline" && st.Line.A != 0 {
		paint.FillShape(gtx.Ops, r.flat(st.Line), clip.Rect(image.Rect(0, high-line, width, high)).Op())
	}
	for i, t := range titles {
		ts := th.Tab(i == active)
		c := r.wd.tabClick(k, i)
		o := op.Offset(t.at.Min).Push(gtx.Ops)
		c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := t.at.Size()
			if st.Shape == "pill" && ts.Fill.A != 0 {
				paint.FillShape(gtx.Ops, r.flat(ts.Fill), clip.UniformRRect(image.Rectangle{Max: size}, rr).Op(gtx.Ops))
			}
			if ts.Mark.A != 0 {
				ind := max(gtx.Dp(unit.Dp(float32(st.Indicator))), 1)
				paint.FillShape(gtx.Ops, r.flat(ts.Mark), clip.Rect(image.Rect(0, size.Y-ind, size.X, size.Y)).Op())
			}
			lt := op.Offset(image.Pt((size.X-t.size.X)/2, (size.Y-t.size.Y)/2)).Push(gtx.Ops)
			t.call.Add(gtx.Ops)
			lt.Pop()
			return layout.Dimensions{Size: size}
		})
		// The ring draws after the Clickable, which clips what it draws
		// to its own area.
		if i == active && selected {
			r.selectionRing(gtx, image.Rectangle{Max: t.at.Size()}.Inset(3*gtx.Dp(unit.Dp(float32(th.Ring)))), st.Radius)
			// The focus is the active title (B33).
			r.focusPart(seq, n, t.at)
		}
		o.Pop()
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedTab, key: k, source: n.ID, item: i, rect: t.at})
		}
	}
	size := image.Pt(width, high)
	if seq != 0 {
		r.placed = append(r.placed, placedAt{kind: placedTabs, key: k, source: n.ID, rect: image.Rectangle{Max: size}})
	}
	return layout.Dimensions{Size: size}
}
