package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	gioapp "gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// statusState is the program status that the window shows (terminal.md §1.6,
// "Program status"): the mark and the app at the start of the bar's top
// line, "● App · Title". The window title carries no status (Dan,
// 2026-12-06). The rules are internal/gui/statusmark's and
// internal/gui/titlebar's; this is the glue. Its fields are under the
// window's mu.
type statusState struct {
	// focus is the window's focus, as the event loop saw it last: Render
	// runs on the session's goroutine and needs it too.
	focus bool
	watch statusmark.Watch
	// mark is the mark that the bar draws. logged is the line that the
	// key log showed for it last.
	mark   statusmark.Mark
	logged string
}

// statusUpdate takes the newest records and focus, and makes the mark
// that they ask for. Render calls it on each screen, and the event loop
// on each change of the focus.
func (w *window) statusUpdate() {
	w.mu.Lock()
	before := w.status.mark
	changed := w.updateStatus(w.status.focus)
	ask := w.status.mark.WantsAttention(before, w.status.focus)
	w.mu.Unlock()

	if ask {
		// The harness waits for it.
		keylogf("attention")
		w.attention.Store(true)
	}
	if changed || ask {
		// The event loop asks for the attention after any event.
		w.w.Invalidate()
	}
}

// updateStatus takes the newest records of v's screen, and focus, and
// makes the mark that they ask for. It says whether the mark changed. A
// session under the top of the stack has no focus: it is not seen
// (layer.go). The caller holds the window's mu.
func (v *sessionView) updateStatus(focus bool) bool {
	var rs []screen.StatusRecord
	if v.grid != nil {
		rs = v.grid.Status
	}
	s := &v.status
	m := s.watch.Mark(rs, focus)
	changed := m != s.mark
	s.mark = m
	return changed
}

// The mark's sizes and colours are the theme's status.* tokens
// (theme.StatusStyle, B15).

// markWidth is the width in pixels that the mark takes before the top
// line's text, the gap after it included, or 0 for no mark. The app is
// part of the text (titlebar.Header.Title).
func (w *window) markWidth(gtx layout.Context, m statusmark.Mark) int {
	if !m.Shows() {
		return 0
	}
	st := w.th().Status
	return gtx.Dp(unit.Dp(float32(st.Size))) + gtx.Dp(unit.Dp(float32(st.Gap)))
}

// drawMark draws mark m in the bar from x, in the middle of the top
// line, whose top is at y, in the look st. bg is the bar's colour. A spinner asks Gio
// for a frame at its next step, and only while the window is not
// minimised; Gio draws only on the compositor's frame callback, so a
// hidden window draws nothing.
func (w *window) drawMark(gtx layout.Context, st theme.StatusStyle, m statusmark.Mark, x, y int, bg color.NRGBA) {
	if !m.Shows() {
		w.logMark(m, image.Point{}, 0)
		return
	}
	size := gtx.Dp(unit.Dp(float32(st.Size)))
	c := image.Pt(x+size/2, y+w.barCellH/2)
	r := float32(size) / 2
	w.logMark(m, c, size/2)

	// The label for a screen reader: mosey's words, never the program's.
	area := clip.Rect{Min: c.Sub(image.Pt(size/2, size/2)), Max: c.Add(image.Pt(size/2, size/2))}.Push(gtx.Ops)
	semantic.LabelOp(m.Label()).Add(gtx.Ops)
	area.Pop()

	cf := f32.Pt(float32(c.X), float32(c.Y))
	stroke := float32(gtx.Dp(unit.Dp(float32(st.Stroke))))
	switch {
	case m.Spins():
		steps := int(st.SpinnerSteps)
		step, next := statusmark.Spin(gtx.Now, steps, st.SpinnerTurn)
		spinner(gtx, cf, r, step, steps, stroke, bg, st.SpinnerFade)
		if w.bar.mode != gioapp.Minimized {
			gtx.Execute(op.InvalidateCmd{At: next})
		}
	case m.HasProgress():
		ring(gtx, cf, r-stroke/2, float32(m.Progress)/100, stroke, bg, st)
	case m.State == screen.StatusBlocked:
		disc(gtx, cf, r, st.Error)
		bang(gtx, cf, r, stroke, st.Glyph)
	case m.State == screen.StatusError:
		disc(gtx, cf, r, st.Error)
		cross(gtx, cf, r*0.4, stroke, st.Glyph)
	case m.State == screen.StatusDone:
		disc(gtx, cf, r*0.5, st.OK)
	}
}

// disc fills a circle of radius r at c.
func disc(gtx layout.Context, c f32.Point, r float32, col color.NRGBA) {
	ri := int(math.Round(float64(r)))
	ci := image.Pt(int(c.X), int(c.Y))
	paint.FillShape(gtx.Ops, col, clip.Ellipse{Min: ci.Sub(image.Pt(ri, ri)), Max: ci.Add(image.Pt(ri, ri))}.Op(gtx.Ops))
}

// bang draws a "!" in col in a circle of radius r at c: a bar and a
// dot.
func bang(gtx layout.Context, c f32.Point, r, stroke float32, col color.NRGBA) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r*0.55)))
	p.LineTo(c.Add(f32.Pt(0, r*0.12)))
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: stroke}.Op())
	disc(gtx, c.Add(f32.Pt(0, r*0.45)), stroke*0.7, col)
}

// cross draws a "×" in col of half side s at c.
func cross(gtx layout.Context, c f32.Point, s, stroke float32, col color.NRGBA) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(-s, -s)))
	p.LineTo(c.Add(f32.Pt(s, s)))
	p.MoveTo(c.Add(f32.Pt(s, -s)))
	p.LineTo(c.Add(f32.Pt(-s, s)))
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: stroke}.Op())
}

// spinner draws the steps spokes of a spinner at c, the spoke of step
// the strongest and each one before it fainter, the oldest by fade, as
// GNOME's spinner was before it turned into an arc [D]. The colours are
// mixed with the bar's in sRGB, as whiteOver says why.
func spinner(gtx layout.Context, c f32.Point, r float32, step, steps int, stroke float32, bg color.NRGBA, fade float64) {
	for i := range steps {
		age := (step - i + steps) % steps
		strength := 1 - float64(age)/float64(steps)*fade
		a := float64(i) * 2 * math.Pi / float64(steps)
		dx, dy := float32(math.Sin(a)), -float32(math.Cos(a))
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(c.Add(f32.Pt(dx*r*0.45, dy*r*0.45)))
		p.LineTo(c.Add(f32.Pt(dx*(r-stroke/2), dy*(r-stroke/2))))
		paint.FillShape(gtx.Ops, whiteOver(bg, strength), clip.Stroke{Path: p.End(), Width: stroke}.Op())
	}
}

// ring draws a progress ring of radius r at c: a faint circle, its
// track, and over it the part done, from the top and clockwise.
func ring(gtx layout.Context, c f32.Point, r, done, stroke float32, bg color.NRGBA, st theme.StatusStyle) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r)))
	p.ArcTo(c, c, 2*math.Pi)
	paint.FillShape(gtx.Ops, whiteOver(bg, st.Track), clip.Stroke{Path: p.End(), Width: stroke}.Op())
	if done <= 0 {
		return
	}
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r)))
	// Gio's y axis points down, so a positive angle turns clockwise on
	// the screen.
	p.ArcTo(c, c, 2*math.Pi*min(done, 1))
	paint.FillShape(gtx.Ops, st.Glyph, clip.Stroke{Path: p.End(), Width: stroke}.Op())
}

// logMark writes the mark to the key log when it changes: its state,
// what it waits for, its progress, its app and its label, and its centre
// and radius in the window's pixels, where the harness reads its colour
// (scripts/gui-smoke.sh).
func (w *window) logMark(m statusmark.Mark, c image.Point, r int) {
	progress := "none"
	if m.Shows() && m.Progress <= 100 {
		progress = fmt.Sprint(m.Progress)
	}
	line := fmt.Sprintf("bar mark=%v kind=%v progress=%s app=%q label=%q at=%d:%d r=%d", m.State, m.Kind, progress, m.App, m.Label(), c.X, c.Y, r)
	w.mu.Lock()
	same := line == w.status.logged
	w.status.logged = line
	w.mu.Unlock()
	if !same {
		keylogf("%s", line)
	}
}
