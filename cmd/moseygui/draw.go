package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"golang.org/x/image/math/fixed"

	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// metrics measures one cell of the font once: the advance of "M",
// exactly, and the line height, rounded up to whole pixels.
func (w *window) metrics(gtx layout.Context) {
	if w.cellW > 0 {
		return
	}
	w.shaper.LayoutString(text.Parameters{
		Font:     w.mono,
		PxPerEm:  fixed.I(gtx.Sp(fontSize)),
		MaxLines: 1,
		MaxWidth: 1 << 20,
	}, "M")
	for g, ok := w.shaper.NextGlyph(); ok; g, ok = w.shaper.NextGlyph() {
		w.cellW = float32(g.Advance) / 64
		w.cellH = (g.Ascent + g.Descent).Ceil()
	}
	// The harness reads the cell's size to find the cell under a pixel
	// (scripts/gui-smoke.sh).
	keylogf("cell %vx%v", w.cellW, w.cellH)
}

// draw draws the whole screen: every frame draws everything.
// span is the selection, when sel is set.
func (w *window) draw(gtx layout.Context, g *screen.Grid, span selection.Span, sel bool) {
	paint.Fill(gtx.Ops, theme.Background)
	if g == nil {
		return
	}
	w.drawCells(gtx, g, span, sel)
	w.drawCursor(gtx, g)
}

// cellStyle is what drawing needs of a cell's style. It is comparable, so
// that neighbouring cells of one style join into one run.
type cellStyle struct {
	fg, bg       color.NRGBA
	bold, italic bool
	underline    bool
}

func styleOf(s screen.Style) cellStyle {
	st := cellStyle{
		fg:        theme.Resolve(s.Fg, theme.Foreground),
		bg:        theme.Resolve(s.Bg, theme.Background),
		bold:      s.Attrs&screen.Bold != 0,
		italic:    s.Attrs&screen.Italic != 0,
		underline: s.Attrs&(screen.Underlined|screen.DoubleUnderline|screen.CurlyUnderline) != 0,
	}
	if s.Attrs&screen.Reverse != 0 {
		st.fg, st.bg = st.bg, st.fg
	}
	if s.Attrs&screen.Faint != 0 {
		st.fg.A = 0xa0
	}
	if s.Attrs&screen.Invisible != 0 {
		st.fg = st.bg
	}
	return st
}

// run is a stretch of one row in one style, drawn as one string.
type run struct {
	x, w  int // first column, columns
	style cellStyle
	text  []byte
}

// simple says that the run is one-column ASCII cells only, so another
// such cell can join it.
func (r run) simple() bool { return len(r.text) == r.w }

// drawCells draws each row as runs of one style: backgrounds and
// underlines first, as rectangles, then the text. A cell wider than one
// column, or one that is not ASCII, is a run of its own placed at its
// column, so that a fallback font whose advance differs from the main
// font's cannot shift the cells after it (S8 §8). A selected cell gets
// the selection's background (§3.3), so a run ends where the selection
// does.
func (w *window) drawCells(gtx layout.Context, g *screen.Grid, span selection.Span, sel bool) {
	cols, rows := g.Size()
	var runs []run
	for y := range rows {
		runs = runs[:0]
		row := g.Row(y)
		for x := range cols {
			c := row[x]
			if c.Width == 0 {
				continue // the second column of a wide character
			}
			st := styleOf(c.Style)
			if sel && span.Contains(selection.Pos{Row: g.History.Next + uint64(y), Col: x}) {
				st.bg = theme.Selection
			}
			s := c.Text
			if s == "" {
				s = " "
			}
			simple := c.Width == 1 && len(s) == 1
			if n := len(runs); simple && n > 0 && runs[n-1].style == st && runs[n-1].x+runs[n-1].w == x && runs[n-1].simple() {
				runs[n-1].w++
				runs[n-1].text = append(runs[n-1].text, s...)
				continue
			}
			runs = append(runs, run{x: x, w: max(int(c.Width), 1), style: st, text: []byte(s)})
		}
		for _, r := range runs {
			if r.style.bg != theme.Background {
				paint.FillShape(gtx.Ops, r.style.bg, clip.Rect(w.cells(r.x, y, r.w)).Op())
			}
			if r.style.underline {
				rect := w.cells(r.x, y, r.w)
				rect.Min.Y = rect.Max.Y - 2
				rect.Max.Y--
				paint.FillShape(gtx.Ops, r.style.fg, clip.Rect(rect).Op())
			}
		}
		for _, r := range runs {
			if !blank(r.text) {
				w.drawText(gtx, r, y)
			}
		}
	}
}

// cells is the pixel rectangle of n cells from column x of row y, with
// its edges rounded to the nearest pixel, so that neighbours meet.
func (w *window) cells(x, y, n int) image.Rectangle {
	return image.Rect(
		int(math.Round(float64(float32(x)*w.cellW))), y*w.cellH,
		int(math.Round(float64(float32(x+n)*w.cellW))), (y+1)*w.cellH)
}

func blank(b []byte) bool {
	for _, c := range b {
		if c != ' ' {
			return false
		}
	}
	return true
}

func (w *window) drawText(gtx layout.Context, r run, y int) {
	defer op.Affine(f32.AffineId().Offset(f32.Pt(float32(r.x)*w.cellW, float32(y*w.cellH)))).Push(gtx.Ops).Pop()
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: r.style.fg}.Add(gtx.Ops)
	material := m.Stop()
	f := w.mono
	if r.style.bold {
		f.Weight = font.Bold
	}
	if r.style.italic {
		f.Style = font.Italic
	}
	c := gtx
	// Twice the run's width, so a glyph from a wider fallback font is not
	// cut; the next run is drawn at its own column anyway.
	c.Constraints = layout.Exact(image.Pt(int(float32(r.w)*w.cellW*2)+1, w.cellH))
	widget.Label{MaxLines: 1}.Layout(c, w.shaper, f, fontSize, string(r.text), material)
}

// drawCursor draws a block cursor as a translucent rectangle over its
// cell.
func (w *window) drawCursor(gtx layout.Context, g *screen.Grid) {
	if !g.Cursor.Visible {
		return
	}
	paint.FillShape(gtx.Ops, theme.Cursor, clip.Rect(w.cells(g.Cursor.X, g.Cursor.Y, 1)).Op())
}
