package main

import (
	"fmt"
	"image"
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

	"github.com/danielbodart/mosey/internal/gui/blink"
	"github.com/danielbodart/mosey/internal/gui/cursor"
	"github.com/danielbodart/mosey/internal/gui/decor"
	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// metrics measures one cell of the terminal's font: the advance of "M",
// exactly, and the line height, rounded up to whole pixels. It measures
// again only when the size in pixels or the font changes: a zoom, a new
// display scale or a new theme. The title bar's line height is measured
// in the UI's font, at the normal size.
func (w *window) metrics(gtx layout.Context) {
	th := w.th()
	if px, f := gtx.Sp(barSize(gtx, th)), face(th, roleUI); px != w.barPx || f != w.barFont {
		w.barPx, w.barFont = px, f
		_, w.barCellH, _ = w.measure(f, px)
	}
	px, f := gtx.Sp(w.textSize()), face(th, roleTerminal)
	if px == w.cellPx && f == w.cellFont {
		return
	}
	w.cellPx, w.cellFont = px, f
	w.cellW, w.cellH, w.ascent = w.measure(f, px)
	// The harness reads the cell's size to find the cell under a pixel
	// (scripts/gui-smoke.sh).
	keylogf("cell %vx%v", w.cellW, w.cellH)
}

// measure is one cell's width and height in the font f at px pixels per
// em, and the font's ascent: the baseline's distance from the cell's
// top.
func (w *window) measure(f font.Font, px int) (cw float32, ch, ascent int) {
	w.shaper.LayoutString(text.Parameters{
		Font:     f,
		PxPerEm:  fixed.I(px),
		MaxLines: 1,
		MaxWidth: 1 << 20,
	}, "M")
	for g, ok := w.shaper.NextGlyph(); ok; g, ok = w.shaper.NextGlyph() {
		cw = float32(g.Advance) / 64
		ch = (g.Ascent + g.Descent).Ceil()
		ascent = g.Ascent.Round()
	}
	return cw, ch, ascent
}

// draw draws the view: the rows of the history and the screen that it
// shows, the cursor, the link under the pointer, the search bar and the
// right-click menu. Every frame draws everything.
//
// While the view rests between rows, the rows, the cursor and the link's
// underline show sub pixels lower, with the row above in the gap
// (terminal.md §2). The clip keeps them off the title bar. The bars and the
// menu stay.
func (w *window) draw(gtx layout.Context, v view) {
	// Only the terminal's area: the title bar is above it (bar.go).
	area := clip.Rect{Max: gtx.Constraints.Max}
	paint.FillShape(gtx.Ops, v.th.Background, area.Op())
	if v.g == nil {
		return
	}
	cl := area.Push(gtx.Ops)
	shift := op.Offset(image.Pt(0, v.sub)).Push(gtx.Ops)
	w.drawCells(gtx, v)
	w.drawCursor(gtx, v)
	w.drawLinkLine(gtx, v)
	shift.Pop()
	cl.Pop()
	w.drawLinkBar(gtx, v)
	w.drawFind(gtx, v)
	w.drawMenu(gtx)
}

// cellStyle is what drawing needs of a cell's style (theme.Cell, which
// keeps RGB colours as they are).
type cellStyle = theme.Cell

func styleOf(th *theme.Theme, s screen.Style) cellStyle { return th.Cell(s) }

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
// underlines first, then the text, then the strikethroughs (decor). A
// cell wider than one column, or one that is not ASCII, is a run of its
// own placed at its column, so that a fallback font whose advance
// differs from the main font's cannot shift the cells after it (S8 §8). A selected cell gets
// the selection's background (terminal.md §3), and a cell of the search
// match the match's colours (terminal.md §2), so a run ends where they do.
// A history row keeps the width it had, so it is cut at the screen's width.
func (w *window) drawCells(gtx layout.Context, v view) {
	cols, _ := v.g.Size()
	var runs []run
	for y := -1; y <= len(v.rows); y++ {
		vr, ok := v.line(y)
		if !ok {
			continue
		}
		runs = runs[:0]
		n := v.top + uint64(y)
		row := vr.Cells
		if vr.Missed > 0 {
			row = markerCells(vr.Missed)
		}
		for x := range min(cols, len(row)) {
			c := row[x]
			if c.Width == 0 {
				continue // the second column of a wide character
			}
			st := styleOf(v.th, c.Style)
			if v.sel && v.span.Contains(selection.Pos{Row: n, Col: x}) {
				st.Bg = v.th.Selection
			}
			if v.found && v.match.Row == n && x >= v.match.Start && x < v.match.End {
				st.Fg, st.Bg = v.th.Background, v.th.Match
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
			if r.style.Bg != v.th.Background {
				paint.FillShape(gtx.Ops, r.style.Bg, clip.Rect(w.cells(r.x, y, r.w)).Op())
			}
			w.drawUnderline(gtx, v.th, r, y)
		}
		for _, r := range runs {
			if !blank(r.text) {
				w.drawText(gtx, r, y)
			}
			// Over the text, as a line through it is. A space gets it
			// too, so a struck-through phrase has one unbroken line [D].
			if r.style.Strike {
				t := cursor.Thickness(w.cellH, gtx.Metric.PxPerDp, v.th.LineRatio)
				paint.FillShape(gtx.Ops, r.style.Fg, clip.Rect(decor.Strike(w.cells(r.x, y, r.w), w.ascent, t)).Op())
			}
		}
	}
}

// drawUnderline draws the underline of r in its style and colour
// (internal/gui/decor): one or two lines, or a wave stroked as thick as
// a line.
func (w *window) drawUnderline(gtx layout.Context, th *theme.Theme, r run, y int) {
	u := r.style.Underline
	if u == decor.NoUnderline {
		return
	}
	cell := w.cells(r.x, y, r.w)
	t := cursor.Thickness(w.cellH, gtx.Metric.PxPerDp, th.LineRatio)
	col := r.style.UnderlineColor
	if u != decor.Curly {
		for _, rect := range decor.Lines(cell, u, t) {
			paint.FillShape(gtx.Ops, col, clip.Rect(rect).Op())
		}
		return
	}
	pts := decor.Wave(cell, 0, w.cellW, t, th.CurlHeight)
	if len(pts) == 0 {
		return
	}
	// The stroke's flat ends are square to the wave, so at a slope they
	// reach past the run's edges: keep them in the run's cells, so they
	// do not draw over a neighbour's text.
	defer clip.Rect(cell).Push(gtx.Ops).Pop()
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(pts[0].X, pts[0].Y))
	for _, q := range pts[1:] {
		p.LineTo(f32.Pt(q.X, q.Y))
	}
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: float32(t)}.Op())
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
	w.drawTextAt(gtx, r, f32.Pt(float32(r.x)*w.cellW, float32(y*w.cellH)))
}

// drawTextAt draws the text of r with its top left at the pixel at. The
// menu uses it, because it is not on the grid of cells.
func (w *window) drawTextAt(gtx layout.Context, r run, at f32.Point) {
	defer op.Affine(f32.AffineId().Offset(at)).Push(gtx.Ops).Pop()
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: r.style.Fg}.Add(gtx.Ops)
	material := m.Stop()
	// The terminal's font, which metrics measured the cells in.
	f := w.cellFont
	if r.style.Bold {
		f.Weight = font.Bold
	}
	if r.style.Italic {
		f.Style = font.Italic
	}
	c := gtx
	// Twice the run's width, so a glyph from a wider fallback font is not
	// cut; the next run is drawn at its own column anyway.
	c.Constraints = layout.Exact(image.Pt(int(float32(r.w)*w.cellW*2)+1, w.cellH))
	widget.Label{MaxLines: 1}.Layout(c, w.shaper, f, w.textSize(), string(r.text), material)
}

// drawCursor draws the cursor in its DECSCUSR shape (internal/gui/cursor):
// a block as a translucent rectangle over its cell, so the character
// shows through, and an underline or a bar as an opaque line, as thick
// as GNOME Console's. Without the focus each shape looks the same as
// with it. While the view is up in the history, the screen's rows show
// offset rows lower, and the cursor goes with them or out of the view.
//
// While the window has the keyboard focus, the cursor blinks as GNOME's
// settings say, unless the program asked for a steady shape (terminal.md §8.3,
// internal/gui/blink). The window asks Gio for a frame only at the next
// change, and for none after the blink's timeout. Without the focus, the
// cursor does not blink.
func (w *window) drawCursor(gtx layout.Context, v view) {
	g := v.g
	y := g.Cursor.Y + v.offset
	if !g.Cursor.Visible || y >= len(v.rows) {
		return
	}
	w.mu.Lock()
	s, active := w.desk.Blink, w.active
	w.mu.Unlock()
	var c blink.Cursor
	c.Reset(active)
	on, next := c.At(gtx.Now, s, w.focused && blink.Blinks(g.Cursor.Shape, s))
	if !next.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: next})
	}
	w.logBlink(on, !on || !next.IsZero())
	r := cursor.Rect(w.cells(g.Cursor.X, y, 1), g.Cursor.Shape, gtx.Metric.PxPerDp, v.th.LineRatio)
	w.logShape(g.Cursor.Shape, r)
	if !on {
		return
	}
	col := v.th.Cursor
	if cursor.Line(g.Cursor.Shape) {
		col.A = 0xff
	}
	paint.FillShape(gtx.Ops, col, clip.Rect(r).Op())
}

// logShape writes the cursor's shape and its rectangle in the terminal's
// area to the key log when either changes ("cursor shape=4
// rect=24,47-33,48"). The harness checks the underline and the bar by
// it, and their pixels in a screenshot (scripts/gui-smoke.sh).
func (w *window) logShape(s screen.CursorShape, r image.Rectangle) {
	if !drv.On() {
		return
	}
	l := fmt.Sprintf("cursor shape=%d rect=%d,%d-%d,%d", s, r.Min.X, r.Min.Y, r.Max.X, r.Max.Y)
	if l != w.shapeLog {
		keylogf("%s", l)
		w.shapeLog = l
	}
}

// blinkLog is the cursor's blink state that the key log showed last.
type blinkLog struct {
	on, blinking, logged bool
}

// logBlink writes the cursor's blink state to the key log when it
// changes: whether the cursor shows, and whether it blinks now. The
// harness counts the changes (scripts/gui-smoke.sh).
func (w *window) logBlink(on, blinking bool) {
	b := blinkLog{on: on, blinking: blinking, logged: true}
	if b != w.blink {
		keylogf("cursor on=%v blinking=%v", on, blinking)
		w.blink = b
	}
}

// drawFind draws the search bar over the bottom row while the search is
// open (terminal.md §2): the text the user types, the match's place ("3 of 17"),
// "wrapped" for a short time after a step went round an end, or "not
// found".
func (w *window) drawFind(gtx layout.Context, v view) {
	if !v.finding || len(v.rows) == 0 {
		return
	}
	cols, _ := v.g.Size()
	y := len(v.rows) - 1
	bar := "Find: " + v.query
	switch {
	case v.found && v.total > 0:
		bar += fmt.Sprintf("   %d of %d", v.n, v.total)
	case v.query != "":
		bar += "   (not found)"
	}
	if v.wrapped {
		bar += "   (wrapped)"
		// Draw again when the word must go.
		gtx.Execute(op.InvalidateCmd{At: v.wrapUntil})
	}
	st := cellStyle{Fg: v.th.Foreground, Bg: v.th.Selection}
	paint.FillShape(gtx.Ops, st.Bg, clip.Rect(w.cells(0, y, cols)).Op())
	w.drawText(gtx, run{x: 0, w: cols, style: st, text: []byte(bar)}, y)
}
