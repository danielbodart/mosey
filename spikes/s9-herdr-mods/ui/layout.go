package ui

import (
	"image/color"
	"math"
)

// Measurer measures text, in dp. maxW bounds a wrapping text; wrap false
// is one line however long.
type Measurer interface {
	Text(s string, size float32, weight int, maxW float32, wrap bool) (w, h float32)
}

// TextStyle is the inherited part of Style, resolved.
type TextStyle struct {
	Color    color.NRGBA
	Size     float32
	Weight   int
	NoWrap   bool
	Ellipsis bool
	Align    Align
}

// Inherit is the text style below an element with style s.
func (t TextStyle) Inherit(s *Style) TextStyle {
	if s.TextColor != nil {
		t.Color = *s.TextColor
	}
	if s.TextSize > 0 {
		t.Size = s.TextSize
	}
	if s.Weight > 0 {
		t.Weight = s.Weight
	}
	if s.NoWrap {
		t.NoWrap = true
	}
	if s.Ellipsis {
		t.Ellipsis = true
	}
	if s.TextAlign != AlignAuto {
		t.Align = s.TextAlign
	}
	return t
}

const inf = float32(1e9)

// Layout gives root the box (0, 0, w, h) and lays out everything below
// it. Hover, if set, is the node under the pointer: its hover style counts.
//
// It is CSS flexbox with these simplifications, enough for the tabs and
// agents mods:
//   - a block element is a column whose children stretch;
//   - an automatic minimum size is 0, not the min-content size (CSS
//     §4.5), so any item with shrink 1 can shrink to nothing;
//   - one pass: an item clamped by min or max does not hand its share of
//     the free space to the others (CSS §9.7's loop);
//   - no wrapping lines (flex-wrap), no baseline alignment, no absolute
//     positioning.
func Layout(root *Node, w, h float32, base TextStyle, m Measurer, hover *Node) {
	l := &layouter{m: m, hover: hover}
	root.X, root.Y, root.W, root.H = 0, 0, w, h
	l.place(root, base)
}

type layouter struct {
	m     Measurer
	hover *Node
}

// style is n's style with its hover style applied when the pointer is on it.
func (l *layouter) style(n *Node) *Style {
	if n == l.hover && len(n.Hover) > 0 {
		s := n.S
		for _, f := range n.Hover {
			f(&s)
		}
		return &s
	}
	return &n.S
}

func clamp(v float32, minL, maxL Len, base float32) float32 {
	if mx, ok := maxL.resolve(base); ok && v > mx {
		v = mx
	}
	if mn, ok := minL.resolve(base); ok && v < mn {
		v = mn
	}
	return max(v, 0)
}

// size is n's border box when it is laid out at its content size, with
// availW the width it may take (a text wraps at it).
func (l *layouter) size(n *Node, ts TextStyle, availW, availH float32) (w, h float32) {
	s := l.style(n)
	ts = ts.Inherit(s)
	switch n.Kind {
	case Text:
		wrap := !ts.NoWrap && !ts.Ellipsis
		return l.m.Text(n.Text, ts.Size, ts.Weight, availW, wrap)
	}
	padW := s.Pad[1] + s.Pad[3] + s.Border[1] + s.Border[3]
	padH := s.Pad[0] + s.Pad[2] + s.Border[0] + s.Border[2]
	ew, hasW := s.W.resolve(availW)
	eh, hasH := s.H.resolve(availH)
	if hasW && hasH {
		return clamp(ew, s.MinW, s.MaxW, availW), clamp(eh, s.MinH, s.MaxH, availH)
	}
	innerW := availW - padW
	if hasW {
		innerW = ew - padW
	}
	if mx, ok := s.MaxW.resolve(availW); ok && mx-padW < innerW {
		innerW = mx - padW
	}
	row := s.Flex && !s.Column
	var cw, ch float32
	count := 0
	for _, k := range n.Kids {
		ks := l.style(k)
		if ks.Absolute {
			continue
		}
		kw, kh := l.size(k, ts, innerW, inf)
		kw += ks.Margin[1] + ks.Margin[3]
		kh += ks.Margin[0] + ks.Margin[2]
		if row {
			cw += kw
			ch = max(ch, kh)
		} else {
			cw = max(cw, kw)
			ch += kh
		}
		count++
	}
	if count > 1 {
		if row {
			cw += s.Gap[0] * float32(count-1)
		} else if s.Flex {
			ch += s.Gap[1] * float32(count-1)
		}
	}
	w, h = cw+padW, ch+padH
	if hasW {
		w = ew
	}
	if hasH {
		h = eh
	}
	return clamp(w, s.MinW, s.MaxW, availW), clamp(h, s.MinH, s.MaxH, availH)
}

// place lays out n's children inside n's box, which is set.
func (l *layouter) place(n *Node, ts TextStyle) {
	s := l.style(n)
	ts = ts.Inherit(s)
	if n.Kind != Box {
		return
	}
	x0 := n.X + s.Border[3] + s.Pad[3]
	y0 := n.Y + s.Border[0] + s.Pad[0]
	iw := n.W - s.Border[1] - s.Border[3] - s.Pad[1] - s.Pad[3]
	ih := n.H - s.Border[0] - s.Border[2] - s.Pad[0] - s.Pad[2]
	row := s.Flex && !s.Column
	var kids []*Node
	for _, k := range n.Kids {
		if !l.style(k).Absolute {
			kids = append(kids, k)
		}
	}
	if len(kids) == 0 {
		n.ContentW, n.ContentH = 0, 0
		return
	}
	mainAvail, crossAvail := ih, iw
	gap := s.Gap[1]
	if row {
		mainAvail, crossAvail = iw, ih
		gap = s.Gap[0]
	}
	if !s.Flex {
		gap = 0
	}
	scrollMain := (row && s.OverflowX == Scroll) || (!row && s.OverflowY == Scroll)

	type item struct {
		n                                *Node
		s                                *Style
		main, cross                      float32
		mBefore, mAfter, cBefore, cAfter float32
		grow, shrink                     float32
		basis                            float32
	}
	items := make([]item, len(kids))
	used := gap * float32(len(kids)-1)
	var growSum, shrinkSum float32
	for i, k := range kids {
		ks := l.style(k)
		it := item{n: k, s: ks, grow: ks.Grow, shrink: ks.Shrink}
		if row {
			it.mBefore, it.mAfter, it.cBefore, it.cAfter = ks.Margin[3], ks.Margin[1], ks.Margin[0], ks.Margin[2]
		} else {
			it.mBefore, it.mAfter, it.cBefore, it.cAfter = ks.Margin[0], ks.Margin[2], ks.Margin[3], ks.Margin[1]
		}
		if !s.Flex {
			it.grow, it.shrink = 0, 0
		}
		// The cross size first: a column's item wraps its text at its width.
		it.cross = l.crossSize(k, ks, ts, row, crossAvail-it.cBefore-it.cAfter, s.Items)
		mainL, minL, maxL := ks.H, ks.MinH, ks.MaxH
		if row {
			mainL, minL, maxL = ks.W, ks.MinW, ks.MaxW
		}
		switch b, ok := ks.Basis.resolve(mainAvail); {
		case ok:
			it.basis = b
		default:
			if v, ok := mainL.resolve(mainAvail); ok {
				it.basis = v
			} else if row {
				it.basis, _ = l.size(k, ts, mainAvail, it.cross)
			} else {
				_, it.basis = l.size(k, ts, it.cross, mainAvail)
			}
		}
		it.main = clamp(it.basis, minL, maxL, mainAvail)
		used += it.main + it.mBefore + it.mAfter
		growSum += it.grow
		shrinkSum += it.shrink * it.basis
		items[i] = it
	}
	free := mainAvail - used
	if free > 0 && growSum > 0 {
		for i := range items {
			it := &items[i]
			if it.grow > 0 {
				minL, maxL := it.s.MinH, it.s.MaxH
				if row {
					minL, maxL = it.s.MinW, it.s.MaxW
				}
				it.main = clamp(it.main+free*it.grow/growSum, minL, maxL, mainAvail)
			}
		}
		free = 0
	} else if free < 0 && !scrollMain && shrinkSum > 0 {
		for i := range items {
			it := &items[i]
			if it.shrink > 0 {
				minL, maxL := it.s.MinH, it.s.MaxH
				if row {
					minL, maxL = it.s.MinW, it.s.MaxW
				}
				it.main = clamp(it.main+free*it.shrink*it.basis/shrinkSum, minL, maxL, mainAvail)
			}
		}
		free = 0
	}
	if free < 0 {
		free = 0
	}
	// Justify.
	lead, between := float32(0), gap
	if s.Flex {
		switch s.Justify {
		case Center:
			lead = free / 2
		case End:
			lead = free
		case Between:
			if len(items) > 1 {
				between += free / float32(len(items)-1)
			}
		case Around:
			lead = free / float32(len(items)) / 2
			between += free / float32(len(items))
		case Evenly:
			lead = free / float32(len(items)+1)
			between += lead
		}
	}
	var offX, offY float32
	if n.Scroll != nil {
		offX, offY = n.Scroll.OffX, n.Scroll.OffY
	}
	pos := lead
	var extent float32
	for i := range items {
		it := &items[i]
		pos += it.mBefore
		align := it.s.Self
		if align == AlignAuto {
			align = s.Items
			if !s.Flex {
				align = Stretch
			}
		}
		cpos := it.cBefore
		space := crossAvail - it.cBefore - it.cAfter - it.cross
		switch align {
		case Center:
			cpos += space / 2
		case End:
			cpos += space
		}
		k := it.n
		if row {
			k.X, k.Y, k.W, k.H = x0+pos-offX, y0+cpos-offY, it.main, it.cross
		} else {
			k.X, k.Y, k.W, k.H = x0+cpos-offX, y0+pos-offY, it.cross, it.main
		}
		pos += it.main + it.mAfter
		extent = pos
		if i < len(items)-1 {
			pos += between
		}
		l.place(k, ts)
		if k.OnSize != nil {
			k.OnSize(k.W, k.H)
		}
	}
	if row {
		n.ContentW, n.ContentH = extent, ih
	} else {
		n.ContentW, n.ContentH = iw, extent
	}
	if sc := n.Scroll; sc != nil {
		sc.ViewW, sc.ViewH, sc.ContentW, sc.ContentH = iw, ih, max(n.ContentW, iw), max(n.ContentH, ih)
		if sc.WantItem >= 0 && sc.WantItem < len(items) {
			// scroll_to_item: the least movement that shows the item.
			k := items[sc.WantItem].n
			sc.WantItem = -1
			var lo, hi, view float32
			if row {
				lo, hi, view = k.X-x0+offX, k.X-x0+offX+k.W, iw
			} else {
				lo, hi, view = k.Y-y0+offY, k.Y-y0+offY+k.H, ih
			}
			cur := offX
			if !row {
				cur = offY
			}
			want := cur
			if lo < cur {
				want = lo
			} else if hi > cur+view {
				want = hi - view
			}
			if want != cur {
				if row {
					sc.OffX = want
				} else {
					sc.OffY = want
				}
				l.place(n, ts.Inherit(&Style{}))
			}
		}
	}
}

// crossSize is an item's size across its line.
func (l *layouter) crossSize(k *Node, ks *Style, ts TextStyle, row bool, avail float32, items Align) float32 {
	crossL, minL, maxL := ks.W, ks.MinW, ks.MaxW
	if row {
		crossL, minL, maxL = ks.H, ks.MinH, ks.MaxH
	}
	if v, ok := crossL.resolve(avail); ok {
		return clamp(v, minL, maxL, avail)
	}
	align := ks.Self
	if align == AlignAuto {
		align = items
	}
	if align == Stretch && avail < inf/2 {
		return clamp(avail, minL, maxL, avail)
	}
	var v float32
	if row {
		_, v = l.size(k, ts, inf, avail)
	} else {
		v, _ = l.size(k, ts, avail, inf)
	}
	return clamp(float32(math.Min(float64(v), float64(avail))), minL, maxL, avail)
}
