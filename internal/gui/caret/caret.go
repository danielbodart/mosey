package caret

import (
	"image"
	"math"
	"unicode/utf8"
)

// Glyph is what the index needs of one shaped glyph: Gio's text.Glyph,
// with its fixed-point values in pixels.
type Glyph struct {
	// X is where the glyph's dot is on its line, and Advance its width.
	X, Advance float32
	// Y is the line's baseline; Ascent and Descent are the line's
	// height above and below it.
	Y               int
	Ascent, Descent float32
	// Runes is the number of runes of the glyph's cluster, on the last
	// glyph of the cluster.
	Runes int
	// LineBreak marks the last glyph of a line, ClusterBreak the last
	// glyph of a cluster, and ParagraphBreak a glyph that the shaper put
	// for an LF, which draws nothing.
	LineBreak, ClusterBreak, ParagraphBreak bool
}

// Line is one line of the text as it draws.
type Line struct {
	// Y is the baseline; Top and Bottom the line's edges.
	Y, Top, Bottom int
	// First and Last are the first and the last place of a character
	// start on the line, as rune offsets of the shown text.
	First, Last int
	// End is where the line's text ends.
	End float32
	// Soft says that the line wraps into the next one: it has no LF.
	Soft bool
}

// Index is the places of a shown text's characters.
type Index struct {
	// x and line are the place of each rune offset, 0 to the number of
	// runes: the dot of the rune that starts there, or the end.
	x    []float32
	line []int
	// lines are the lines, top first.
	lines []Line
}

// Build is the index of the glyphs that a shaper gave for a text, in
// their order.
func Build(gs []Glyph) *Index {
	ix := &Index{}
	runes := 0
	inCluster := false
	var start, adv float32
	cur := Line{Top: math.MaxInt32}
	put := func(r int, x float32) {
		for len(ix.x) <= r {
			ix.x = append(ix.x, x)
			ix.line = append(ix.line, len(ix.lines))
		}
		ix.x[r], ix.line[r] = x, len(ix.lines)
	}
	for _, g := range gs {
		cur.Y = g.Y
		cur.Top = min(cur.Top, g.Y-int(math.Ceil(float64(g.Ascent))))
		cur.Bottom = max(cur.Bottom, g.Y+int(math.Ceil(float64(g.Descent))))
		if !inCluster {
			start, adv, inCluster = g.X, 0, true
			put(runes, start)
		}
		adv += g.Advance
		cur.End = max(cur.End, g.X+g.Advance)
		if g.ClusterBreak {
			inCluster = false
			switch {
			case g.ParagraphBreak:
				// An LF: the next glyph, on the next line, places the
				// rune after it.
				runes += g.Runes
				cur.End = max(cur.End, start)
			case g.Runes > 0:
				for i := 1; i <= g.Runes; i++ {
					put(runes+i, start+adv*float32(i)/float32(g.Runes))
				}
				runes += g.Runes
			}
		}
		if g.LineBreak {
			cur.Soft = !g.ParagraphBreak
			ix.lines = append(ix.lines, cur)
			cur = Line{Top: math.MaxInt32}
		}
	}
	if cur.Top != math.MaxInt32 {
		ix.lines = append(ix.lines, cur)
	}
	if len(ix.lines) == 0 {
		ix.lines = []Line{{}}
	}
	// The last line wraps into nothing.
	ix.lines[len(ix.lines)-1].Soft = false
	// A text that the shaper ended early, or an LF with no glyph after
	// it, leaves the runes after it at the last place.
	for len(ix.x) <= runes {
		var last float32
		if len(ix.x) > 0 {
			last = ix.x[len(ix.x)-1]
		}
		put(len(ix.x), last)
	}
	for i := range ix.lines {
		ix.lines[i].First, ix.lines[i].Last = -1, -1
	}
	for r, l := range ix.line {
		l = min(l, len(ix.lines)-1)
		ix.line[r] = l
		if ix.lines[l].First < 0 {
			ix.lines[l].First = r
		}
		ix.lines[l].Last = r
	}
	// A line with no place of its own (no glyph started there) takes
	// the place after it.
	for i := len(ix.lines) - 1; i >= 0; i-- {
		if ix.lines[i].First < 0 {
			next := len(ix.x) - 1
			if i+1 < len(ix.lines) {
				next = ix.lines[i+1].First
			}
			ix.lines[i].First, ix.lines[i].Last = next, next
		}
	}
	return ix
}

// Runes is the number of runes of the shown text.
func (ix *Index) Runes() int { return len(ix.x) - 1 }

// Lines is the number of lines.
func (ix *Index) Lines() int { return len(ix.lines) }

// Line is the line i, held to the lines.
func (ix *Index) Line(i int) Line { return ix.lines[min(max(i, 0), len(ix.lines)-1)] }

// clamp holds the rune offset r to the text.
func (ix *Index) clamp(r int) int { return min(max(r, 0), len(ix.x)-1) }

// Pos is the place of the rune offset r: its x and its line.
func (ix *Index) Pos(r int) (x float32, line int) {
	r = ix.clamp(r)
	return ix.x[r], ix.line[r]
}

// Caret is the rectangle of a caret w pixels wide at the rune offset r.
func (ix *Index) Caret(r, w int) image.Rectangle {
	x, l := ix.Pos(r)
	ln := ix.lines[l]
	left := int(math.Round(float64(x))) - w/2
	return image.Rect(left, ln.Top, left+max(w, 1), ln.Bottom)
}

// LineOf is the line of the point's y: the first line whose bottom is
// at or below y, or the last line.
func (ix *Index) LineOf(y float32) int {
	for i, l := range ix.lines {
		if y < float32(l.Bottom) {
			return i
		}
	}
	return len(ix.lines) - 1
}

// OnLine is the rune offset on line l nearest to x.
func (ix *Index) OnLine(l int, x float32) int {
	ln := ix.Line(l)
	best, dist := ln.First, float32(math.MaxFloat32)
	for r := ln.First; r <= ln.Last; r++ {
		if ix.line[r] != l {
			continue
		}
		if d := abs(ix.x[r] - x); d < dist {
			best, dist = r, d
		}
	}
	return best
}

// At is the rune offset nearest to the point (x, y): a click there puts
// the caret there.
func (ix *Index) At(x, y float32) int { return ix.OnLine(ix.LineOf(y), x) }

// Rects are the rectangles of the selection from the rune offset a to
// b, one for each line that it touches. A line that the selection goes
// on past is filled to its end.
func (ix *Index) Rects(a, b int) []image.Rectangle {
	a, b = ix.clamp(min(a, b)), ix.clamp(max(a, b))
	if a == b {
		return nil
	}
	var rs []image.Rectangle
	la, lb := ix.line[a], ix.line[b]
	for l := la; l <= lb; l++ {
		ln := ix.lines[l]
		x0, x1 := ix.x[ln.First], ln.End
		if l == la {
			x0 = ix.x[a]
		}
		if l == lb {
			x1 = ix.x[b]
		}
		if x1 <= x0 {
			continue
		}
		rs = append(rs, image.Rect(int(math.Floor(float64(x0))), ln.Top, int(math.Ceil(float64(x1))), ln.Bottom))
	}
	return rs
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// Shown maps a field's text to the text that it shows: At[i] is the
// rune offset in the shown text of the field's rune offset i, for i
// from 0 to the field's number of runes. A nil At is the same text.
type Shown struct {
	At []int
}

// ToShown is the shown rune offset of the field's rune offset i.
func (s Shown) ToShown(i int) int {
	if s.At == nil {
		return i
	}
	return s.At[min(max(i, 0), len(s.At)-1)]
}

// FromShown is the field's rune offset nearest to the shown rune offset
// j: in the spaces of a tab, its nearer side.
func (s Shown) FromShown(j int) int {
	if s.At == nil {
		return j
	}
	for i := 1; i < len(s.At); i++ {
		if s.At[i] >= j {
			if s.At[i]-j < j-s.At[i-1] {
				return i
			}
			return i - 1
		}
	}
	return len(s.At) - 1
}

// Tabs is the text s of a longText field as it draws, with its map: a
// tab as the spaces up to the next stop, every stop characters (the
// theme's control.field.tab-size, as CSS's tab-size), since the shaper
// draws no tab [D: Claude, 2026-12-29]. The field's text, and so its
// value, keeps the tab.
func Tabs(s string, stop int) (string, Shown) {
	stop = max(stop, 1)
	at := make([]int, 0, utf8.RuneCountInString(s)+1)
	out := make([]rune, 0, len(s))
	col := 0
	for _, c := range s {
		at = append(at, len(out))
		switch c {
		case '\t':
			pad := stop - col%stop
			for range pad {
				out = append(out, ' ')
			}
			col += pad
		case '\n':
			out = append(out, c)
			col = 0
		default:
			out = append(out, c)
			col++
		}
	}
	at = append(at, len(out))
	return string(out), Shown{At: at}
}

// RuneOffset is the rune offset of the byte offset i of b.
func RuneOffset(b []byte, i int) int { return utf8.RuneCount(b[:min(max(i, 0), len(b))]) }

// ByteOffset is the byte offset of the rune offset r of b, held to b.
func ByteOffset(b []byte, r int) int {
	i := 0
	for ; r > 0 && i < len(b); r-- {
		_, n := utf8.DecodeRune(b[i:])
		i += n
	}
	return i
}
