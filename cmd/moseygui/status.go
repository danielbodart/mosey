package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/screen"
)

// statusState is the program status that the window shows (§3.1,
// "Program status"): the mark in the bar, the window title's prefix, and
// the desktop notification. The rules are internal/gui/statusmark's;
// this is the glue. Its fields are under the window's mu, but notes and
// the name, which have their own.
type statusState struct {
	// focus is the window's focus, as the event loop saw it last: Render
	// runs on the session's goroutine and needs it too.
	focus bool
	watch statusmark.Watch
	note  statusmark.Notifier
	// mark is the mark that the bar draws. logged is the line that the
	// key log showed for it last.
	mark   statusmark.Mark
	logged string
	// wake is the timer for a note that waits for the rate limit.
	wake *time.Timer
}

// noteSender sends and closes the window's desktop notification
// (notify_linux.go). Its methods return at once: the work runs on its
// own goroutine, so the window never waits for the desktop.
type noteSender interface {
	send(statusmark.Note)
	close()
}

// windowName is the window title that the window set last, with its own
// lock: Render and the event loop both set it.
type windowName struct {
	mu   sync.Mutex
	name string
}

// statusUpdate takes the newest records and focus, and does what they
// ask: a new mark, the window title's prefix, and a note to send or to
// close. Render calls it on each screen, the event loop on each change of
// the focus, and a timer when a note waits for the rate limit.
func (w *window) statusUpdate() {
	w.mu.Lock()
	var rs []screen.StatusRecord
	title := ""
	if w.grid != nil {
		rs, title = w.grid.Status, titlebar.Text(w.grid.Title)
	}
	s := &w.status
	m := s.watch.Mark(rs, s.focus)
	a := s.note.Update(time.Now(), m, s.focus, titlebar.Host(w.barFacts()))
	changed := m != s.mark
	s.mark = m
	if !a.Wake.IsZero() {
		if s.wake != nil {
			s.wake.Stop()
		}
		s.wake = time.AfterFunc(time.Until(a.Wake), w.statusUpdate)
	}
	w.mu.Unlock()

	w.setName(m.Prefix(), title)
	if a.Send != nil {
		keylogf("notify summary=%q body=%q", a.Send.Summary, a.Send.Body)
		if w.notes != nil {
			w.notes.send(*a.Send)
		}
	}
	if a.Close {
		keylogf("notify close")
		if w.notes != nil {
			w.notes.close()
		}
	}
	if changed {
		w.w.Invalidate()
	}
}

// setName sets the window title, which the taskbar and Alt+Tab show: the
// mark's prefix, then the bar's top line, made safe to draw, because the
// remote program sets it (§3.8). The prefix shows a window that waits
// for the user from outside it (§3.1).
func (w *window) setName(prefix, title string) {
	name := "mosey"
	if title != "" {
		name = title
	}
	name = prefix + name
	w.name.mu.Lock()
	defer w.name.mu.Unlock()
	if name != w.name.name {
		w.name.name = name
		keylogf("window title=%q", name)
		w.w.Option(gioapp.Title(name))
	}
}

// startNotes starts the notification sender. Without one (no session
// bus, or not Linux), the window logs why and sends none.
func (w *window) startNotes(g guienv.Env) {
	n, err := newNoteSender(g)
	if err != nil {
		keylogf("notify: %v", err)
		return
	}
	w.notes = n
}

// The mark's size and colours. The mark is a circle of markDp, as tall
// as a line of the bar's text, with markGap on each side [D]. Red is
// Adwaita's accent red at full strength, not the bar's dark form: the
// mark must stand out on every bar colour, the red root bar too. Green is
// Adwaita's green 3 (the libadwaita palette).
const (
	markDp  = unit.Dp(16)
	markGap = unit.Dp(7)
)

var (
	markRed   = titlebar.AccentRed
	markGreen = color.NRGBA{R: 0x33, G: 0xd1, B: 0x7a, A: 0xff}
)

// statusMark is the mark that the bar draws now.
func (w *window) statusMark() statusmark.Mark {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status.mark
}

// markWidth is the width in pixels that the mark and its app take at the
// left end of the bar, gaps included, or 0 for no mark.
func (w *window) markWidth(gtx layout.Context, m statusmark.Mark) int {
	if !m.Shows() {
		return 0
	}
	gap := gtx.Dp(markGap)
	width := gap + gtx.Dp(markDp) + gap
	if m.App != "" {
		width += w.barTextWidth(m.App) + gap
	}
	return width
}

// drawMark draws mark m in the bar, h pixels high, from x: the mark in
// the middle of the bar's height, then its app, small and dim. bg is the
// bar's colour. A spinner asks Gio for a frame at its next step, and
// only while the window is not minimised; Gio draws only on the
// compositor's frame callback, so a hidden window draws nothing.
func (w *window) drawMark(gtx layout.Context, m statusmark.Mark, x, h int, bg color.NRGBA) {
	if !m.Shows() {
		w.logMark(m, image.Point{}, 0)
		return
	}
	gap, size := gtx.Dp(markGap), gtx.Dp(markDp)
	c := image.Pt(x+gap+size/2, h/2)
	r := float32(size) / 2
	w.logMark(m, c, size/2)

	// The label for a screen reader: mosey's words, never the program's.
	area := clip.Rect{Min: c.Sub(image.Pt(size/2, size/2)), Max: c.Add(image.Pt(size/2, size/2))}.Push(gtx.Ops)
	semantic.LabelOp(m.Label()).Add(gtx.Ops)
	area.Pop()

	cf := f32.Pt(float32(c.X), float32(c.Y))
	stroke := float32(gtx.Dp(2))
	switch {
	case m.Spins():
		step, next := statusmark.Spin(gtx.Now)
		spinner(gtx, cf, r, step, stroke, bg)
		if w.bar.mode != gioapp.Minimized {
			gtx.Execute(op.InvalidateCmd{At: next})
		}
	case m.HasProgress():
		ring(gtx, cf, r-stroke/2, float32(m.Progress)/100, stroke, bg)
	case m.State == screen.StatusBlocked:
		disc(gtx, cf, r, markRed)
		bang(gtx, cf, r, stroke)
	case m.State == screen.StatusError:
		disc(gtx, cf, r, markRed)
		cross(gtx, cf, r*0.4, stroke)
	case m.State == screen.StatusDone:
		disc(gtx, cf, r*0.5, markGreen)
	}
	if m.App != "" {
		at := image.Pt(x+gap+size+gap, (h-w.barCellH)/2)
		w.barText(gtx, m.App, font.Normal, barDim, at, w.barTextWidth(m.App)+1, text.Start)
	}
}

// disc fills a circle of radius r at c.
func disc(gtx layout.Context, c f32.Point, r float32, col color.NRGBA) {
	ri := int(math.Round(float64(r)))
	ci := image.Pt(int(c.X), int(c.Y))
	paint.FillShape(gtx.Ops, col, clip.Ellipse{Min: ci.Sub(image.Pt(ri, ri)), Max: ci.Add(image.Pt(ri, ri))}.Op(gtx.Ops))
}

// bang draws a white "!" in a circle of radius r at c: a bar and a dot.
func bang(gtx layout.Context, c f32.Point, r, stroke float32) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r*0.55)))
	p.LineTo(c.Add(f32.Pt(0, r*0.12)))
	paint.FillShape(gtx.Ops, barText, clip.Stroke{Path: p.End(), Width: stroke}.Op())
	disc(gtx, c.Add(f32.Pt(0, r*0.45)), stroke*0.7, barText)
}

// cross draws a white "×" of half side s at c.
func cross(gtx layout.Context, c f32.Point, s, stroke float32) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(-s, -s)))
	p.LineTo(c.Add(f32.Pt(s, s)))
	p.MoveTo(c.Add(f32.Pt(s, -s)))
	p.LineTo(c.Add(f32.Pt(-s, s)))
	paint.FillShape(gtx.Ops, barText, clip.Stroke{Path: p.End(), Width: stroke}.Op())
}

// spinner draws the twelve spokes of a spinner at c, the spoke of step
// the strongest and each one before it fainter, as GNOME's spinner was
// before it turned into an arc [D]. The colours are mixed with the bar's
// in sRGB, as whiteOver says why.
func spinner(gtx layout.Context, c f32.Point, r float32, step int, stroke float32, bg color.NRGBA) {
	for i := range statusmark.SpinSteps {
		age := (step - i + statusmark.SpinSteps) % statusmark.SpinSteps
		strength := 1 - float64(age)/statusmark.SpinSteps*0.85
		a := float64(i) * 2 * math.Pi / statusmark.SpinSteps
		dx, dy := float32(math.Sin(a)), -float32(math.Cos(a))
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(c.Add(f32.Pt(dx*r*0.45, dy*r*0.45)))
		p.LineTo(c.Add(f32.Pt(dx*(r-stroke/2), dy*(r-stroke/2))))
		paint.FillShape(gtx.Ops, whiteOver(bg, strength), clip.Stroke{Path: p.End(), Width: stroke}.Op())
	}
}

// ring draws a progress ring of radius r at c: a faint circle, and over
// it the part done, from the top and clockwise.
func ring(gtx layout.Context, c f32.Point, r, done, stroke float32, bg color.NRGBA) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r)))
	p.ArcTo(c, c, 2*math.Pi)
	paint.FillShape(gtx.Ops, whiteOver(bg, 0.25), clip.Stroke{Path: p.End(), Width: stroke}.Op())
	if done <= 0 {
		return
	}
	p.Begin(gtx.Ops)
	p.MoveTo(c.Add(f32.Pt(0, -r)))
	// Gio's y axis points down, so a positive angle turns clockwise on
	// the screen.
	p.ArcTo(c, c, 2*math.Pi*min(done, 1))
	paint.FillShape(gtx.Ops, barText, clip.Stroke{Path: p.End(), Width: stroke}.Op())
}

// logMark writes the mark to the key log when it changes: its state,
// what it waits for, its progress, its app and its label, and its centre
// and radius in the window's pixels, where the harness reads its colour
// (scripts/gui-smoke.sh).
func (w *window) logMark(m statusmark.Mark, c image.Point, r int) {
	progress := "none"
	if m.Progress <= 100 {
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
