package main

import (
	"image"
	"image/color"
	"os"

	gioapp "gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/gui/titlebar"
)

// barState is the title bar that moseygui draws itself (§3.1): the
// client-side decorations that the Gio fork asks the compositor for
// (G14). Only the event loop's goroutine uses it.
type barState struct {
	// decorated says that the compositor draws the decorations, so the
	// window draws no bar. mode is the window's mode: a full screen has
	// no bar, and the maximise button shows the restore icon while the
	// window is maximised. The Gio fork reads the mode from the
	// compositor's states (G14 (8)), so it is the real one. tiled says
	// that the compositor fits the window's edges to others: the fork
	// then gives no resize edges, and moseygui draws no rounded corners
	// or shadow in any mode, so it has nothing more to hide.
	decorated bool
	mode      gioapp.WindowMode
	tiled     bool
	// configured says that a ConfigEvent has come.
	configured bool
	// buttons is the click gesture of each window button, in the order
	// they show from the left.
	buttons [3]barButton
	// drag is the click gesture of the rest of the bar: a double-click
	// maximises or restores the window, as in GNOME. The Gio fork
	// starts a move only when the pointer moves (G14 (9)), so the
	// clicks reach it.
	drag gesture.Click
	// shown is the header and the height that the key log showed last,
	// once logged is set.
	shown  titlebar.Header
	height int
	logged bool
}

// barButton is one window button and the action it asks for.
type barButton struct {
	action system.Action
	click  gesture.Click
}

func newBarState() barState {
	// GNOME's order, from the left: minimise, maximise, close.
	return barState{buttons: [3]barButton{
		{action: system.ActionMinimize},
		{action: system.ActionMaximize},
		{action: system.ActionClose},
	}}
}

// The bar's text and icons. Console's header bar in dark mode draws
// white text, and the subtitle dimmer (libadwaita's "dim-label" class,
// 55% opacity).
var (
	barText    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	barDim     = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x8c}
	barHover   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x20}
	barPressed = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
)

// barPad is the space above and below the two lines.
const barPad = unit.Dp(4)

// SetRemote takes the client's own remote fact (client.RemoteMarker):
// the bar is purple for a remote session (§3.1). In a local session the
// directory line writes this user's home as "~"; in a remote one the
// window does not know the far home, so the path shows in full.
func (w *window) SetRemote(host string) {
	home, _ := os.UserHomeDir()
	name, _ := os.Hostname()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.remote = host != ""
	w.homes = titlebar.Homes(w.remote, home, name)
}

// header is what the bar shows for the newest screen.
func (w *window) header() titlebar.Header {
	w.mu.Lock()
	defer w.mu.Unlock()
	var s titlebar.State
	if w.grid != nil {
		s = titlebar.StateOf(w.grid, w.homes)
	}
	return titlebar.Bar(s, w.remote)
}

// barHeight is the bar's height in pixels: two lines and their padding,
// or 0 while the compositor draws the decorations or the window is in a
// full screen.
func (w *window) barHeight(gtx layout.Context) int {
	if w.bar.decorated || w.bar.mode == gioapp.Fullscreen {
		return 0
	}
	return 2*w.barCellH + 2*gtx.Dp(barPad)
}

// barActions takes the clicks on the window buttons and the double-clicks
// on the bar from this frame, and asks the window for their actions.
func (w *window) barActions(gtx layout.Context) {
	for {
		e, ok := w.bar.drag.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindClick && e.NumClicks == 2 {
			w.barPerform(system.ActionMaximize)
		}
	}
	for i := range w.bar.buttons {
		b := &w.bar.buttons[i]
		for {
			e, ok := b.click.Update(gtx.Source)
			if !ok {
				break
			}
			if e.Kind != gesture.KindClick {
				continue
			}
			w.barPerform(b.action)
		}
	}
}

// barPerform asks the window for a button's action. Maximise restores a
// maximised window.
func (w *window) barPerform(a system.Action) {
	if a == system.ActionMaximize && w.bar.mode == gioapp.Maximized {
		a = system.ActionUnmaximize
	}
	keylogf("bar action=%v", a)
	w.w.Perform(a)
}

// barConfig takes the window's state from a ConfigEvent: whether the
// compositor draws the decorations, and the mode. The key log shows them
// when they change, for the harness.
func (w *window) barConfig(c gioapp.Config) {
	if c.Decorated != w.bar.decorated || c.Mode != w.bar.mode || c.Tiled != w.bar.tiled || !w.bar.configured {
		keylogf("window mode=%v decorated=%v tiled=%v", c.Mode, c.Decorated, c.Tiled)
	}
	w.bar.decorated, w.bar.mode, w.bar.tiled, w.bar.configured = c.Decorated, c.Mode, c.Tiled, true
}

// drawBar draws the title bar, h pixels high, at the top of the window:
// the colour of what has the keyboard, the title, the directory line,
// and the window buttons (§3.1). A drag on the bar outside the buttons
// moves the window, and a double-click maximises or restores it.
func (w *window) drawBar(gtx layout.Context, h int) {
	hd := w.header()
	w.logBar(hd, h)
	if h == 0 {
		return
	}
	width := gtx.Constraints.Max.X
	bar := clip.Rect{Max: image.Pt(width, h)}
	paint.FillShape(gtx.Ops, hd.Colour, bar.Op())

	// The whole bar moves the window. The buttons sit over it with an
	// action of their own, so a press on them does not move it (Gio's
	// router takes the first action under the pointer).
	area := bar.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	w.bar.drag.Add(gtx.Ops)
	area.Pop()

	// The lines are centred in the space that the buttons leave on both
	// sides, so that they stay in the middle of the window, as in
	// Console.
	side := len(w.bar.buttons) * h
	pad := gtx.Dp(barPad)
	lines := max(width-2*side, 0)
	w.barLine(gtx, hd.Title, font.Bold, barText, image.Pt(side, pad), lines)
	w.barLine(gtx, hd.Subtitle, font.Normal, barDim, image.Pt(side, pad+w.barCellH), lines)

	for i := range w.bar.buttons {
		b := &w.bar.buttons[i]
		r := image.Rect(width-(len(w.bar.buttons)-i)*h, 0, width-(len(w.bar.buttons)-i-1)*h, h)
		w.barButton(gtx, b, r)
	}
}

// barLine draws one line of the bar, centred in width pixels from at,
// cut with an ellipsis if it does not fit.
func (w *window) barLine(gtx layout.Context, s string, weight font.Weight, c color.NRGBA, at image.Point, width int) {
	if s == "" || width == 0 {
		return
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	f := w.mono
	f.Weight = weight
	lc := gtx
	lc.Constraints = layout.Exact(image.Pt(width, w.barCellH))
	widget.Label{MaxLines: 1, Alignment: text.Middle}.Layout(lc, w.shaper, f, fontSize, s, material)
}

// barButton draws one window button in r and takes its clicks.
func (w *window) barButton(gtx layout.Context, b *barButton, r image.Rectangle) {
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	size := r.Size()
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	// Any action other than a move stops Gio's search for one, so the
	// press goes to the click gesture (see drawBar).
	system.ActionInputOp(b.action).Add(gtx.Ops)
	b.click.Add(gtx.Ops)
	area.Pop()

	// A round button, as Adwaita draws them, that shows only under the
	// pointer.
	r2 := size.Y * 7 / 20
	mid := size.Div(2)
	circle := clip.Ellipse{Min: mid.Sub(image.Pt(r2, r2)), Max: mid.Add(image.Pt(r2, r2))}
	switch {
	case b.click.Pressed():
		paint.FillShape(gtx.Ops, barPressed, circle.Op(gtx.Ops))
	case b.click.Hovered():
		paint.FillShape(gtx.Ops, barHover, circle.Op(gtx.Ops))
	}
	c := f32.Pt(float32(size.X)/2, float32(size.Y)/2)

	// The icon: a square of a third of the button's height.
	s := float32(size.Y) / 6
	stroke := float32(gtx.Dp(1.5))
	var p clip.Path
	p.Begin(gtx.Ops)
	switch b.action {
	case system.ActionMinimize:
		p.MoveTo(c.Add(f32.Pt(-s, s)))
		p.LineTo(c.Add(f32.Pt(s, s)))
	case system.ActionMaximize:
		if w.bar.mode == gioapp.Maximized {
			// Restore: a smaller square.
			s *= 0.7
		}
		p.MoveTo(c.Add(f32.Pt(-s, -s)))
		p.LineTo(c.Add(f32.Pt(s, -s)))
		p.LineTo(c.Add(f32.Pt(s, s)))
		p.LineTo(c.Add(f32.Pt(-s, s)))
		p.Close()
	case system.ActionClose:
		p.MoveTo(c.Add(f32.Pt(-s, -s)))
		p.LineTo(c.Add(f32.Pt(s, s)))
		p.MoveTo(c.Add(f32.Pt(s, -s)))
		p.LineTo(c.Add(f32.Pt(-s, s)))
	}
	paint.FillShape(gtx.Ops, barText, clip.Stroke{Path: p.End(), Width: stroke}.Op())
}

// logBar writes the header and the bar's height to the key log when they
// change. The harness reads them: the height, to find a cell under a
// pixel, and the header, to check the bar (scripts/gui-smoke.sh).
func (w *window) logBar(hd titlebar.Header, h int) {
	if h != w.bar.height || !w.bar.logged {
		keylogf("bar height=%d", h)
	}
	if hd != w.bar.shown || !w.bar.logged {
		c := hd.Colour
		keylogf("bar title=%q subtitle=%q kind=%v colour=%02x%02x%02x", hd.Title, hd.Subtitle, hd.Kind, c.R, c.G, c.B)
	}
	w.bar.shown, w.bar.height, w.bar.logged = hd, h, true
}
