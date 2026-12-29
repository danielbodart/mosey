package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"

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
	"golang.org/x/image/math/fixed"

	"github.com/danielbodart/mosey/internal/gui/frame"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
)

// barState is the title bar that moseygui draws itself (terminal.md §1): the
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
	// buttons is the click gesture of each window button, by
	// titlebar.Button less one. Which show, and where, is the desktop's
	// button layout (titlebar.ParseButtons). placed is where they were
	// in the frame that the key log showed last.
	buttons      [3]barButton
	placed       []titlebar.Placed
	placedLogged bool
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
	// dimmed is whether the bar drew dimmed last, because a surface in
	// the window had the focus (drawBar), once dimLogged is set.
	dimmed, dimLogged bool
	// fitted is the last two lines cut to fit the bar: the header, the
	// width of the lines and of the mark, and the results, so a frame
	// measures text only when one of them changes. topWidth is the
	// width of top in pixels.
	fitted struct {
		h           titlebar.Header
		width, mark int
		// font and px are the bar's font and size that it measured in,
		// and title and subtitle the weights of its two lines: a theme
		// that changes only bar.title-weight or bar.subtitle-weight
		// changes the widths too.
		font            font.Font
		px              int
		title, subtitle int
		sub, top        string
		topWidth        int
	}
}

// barButton is one window button and the action it asks for. shown says
// that the last frame drew it, so that its gesture has a place.
type barButton struct {
	action system.Action
	click  gesture.Click
	shown  bool
}

func newBarState() barState {
	return barState{buttons: [3]barButton{
		titlebar.Minimize - 1: {action: system.ActionMinimize},
		titlebar.Maximize - 1: {action: system.ActionMaximize},
		titlebar.Close - 1:    {action: system.ActionClose},
	}}
}

// button is the state of one window button.
func (b *barState) button(t titlebar.Button) *barButton { return &b.buttons[t-1] }

// The bar's colours, sizes and strengths are the theme's bar.* tokens
// (theme.BarStyle, B15), so a later native look can change them.

// whiteOver is white at strength a over bg, mixed in sRGB as GTK mixes
// it. Gio blends a translucent colour in linear light, which makes a
// faint white much brighter than GTK's (14% where 10% was asked, from
// the harness's screenshot), so the window mixes it itself and paints it
// opaque.
func whiteOver(bg color.NRGBA, a float64) color.NRGBA {
	mix := func(c uint8) uint8 { return uint8(float64(c) + (255-float64(c))*a + 0.5) }
	return color.NRGBA{R: mix(bg.R), G: mix(bg.G), B: mix(bg.B), A: 0xff}
}

// barFacts is the terminal frame's facts for the newest screen, in the
// order of a surface's frame (frame.TerminalFacts): the hops the client
// measured, the server's facts, then the claims. The caller holds w.mu.
func (w *window) barFacts() frame.Facts {
	p := frame.Path{Here: w.here, Remote: w.remote, Jump: w.jump.Mark}
	var t frame.Terminal
	if g := w.grid; g != nil {
		p.Server = g.Host
		t = frame.Terminal{Root: g.Root, FarRemote: g.FarRemote, FarRoot: g.FarRoot, Cwd: g.Cwd,
			Container: g.Container.Name, Home: g.Home, Homes: w.homes}
	}
	return frame.TerminalFacts(p, t)
}

// header is what the bar shows for the newest screen, its facts, and the
// program status mark. The mark's app starts the top line (status.go).
// All come under one lock, so they agree.
func (w *window) header() (titlebar.Header, frame.Facts, statusmark.Mark) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := w.barFacts()
	title := ""
	if w.grid != nil {
		title = w.grid.Title
	}
	return titlebar.Bar(title, w.status.mark.App, f.Kind, f.Chain(), f.Dir, w.th()), f, w.status.mark
}

// barHeight is the bar's height in pixels: two lines and their padding,
// or 0 while the compositor draws the decorations or the window is in a
// full screen.
func (w *window) barHeight(gtx layout.Context) int {
	if w.bar.decorated || w.bar.mode == gioapp.Fullscreen {
		return 0
	}
	return 2*w.barCellH + 2*gtx.Dp(unit.Dp(float32(w.th().Bar.Pad)))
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
		if !b.shown {
			continue
		}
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
// and the window buttons (terminal.md §1.5). A drag on the bar outside the
// buttons moves the window, and a double-click maximises or restores it.
func (w *window) drawBar(gtx layout.Context, h int) {
	hd, _, mark := w.header()
	th := w.th()
	st := th.Bar
	width := gtx.Constraints.Max.X
	// The buttons are the theme's size (bar.button.*), centred on the
	// bar's height, in the desktop's layout (titlebar.Metrics). The
	// lines are centred in the space that the wider side leaves on both
	// sides, so that they stay in the middle of the window, as in
	// Console.
	m := barMetrics(gtx, st.Button)
	placed, left, right := w.desktop().Buttons.Place(width, h, m)
	side := max(left, right)
	lines := max(width-2*side, 0)
	// The program status mark goes just before the top line's text, and
	// the two are centred as one (status.go), as "● App · Title".
	markW := min(w.markWidth(gtx, mark), lines)
	var top string
	var topW int
	if h > 0 {
		hd.Subtitle, top, topW = w.fitLines(hd, lines, markW)
	}
	w.logBar(hd, h)
	if h == 0 {
		return
	}
	// The bar is the terminal's frame. While a surface in this window has
	// the focus, it draws dimmed, as the frame of a surface without the
	// focus does, so that only one frame says it has the keys
	// (ui.md §13 "Focus").
	bg := hd.Colour
	dimmed := w.uiDraw.focus.At() != uilayout.NoSurface
	if dimmed {
		bg = mix(bg, th.Frame.Panel, th.Frame.DimMix)
	}
	// A bell flashes the bar, lighter for a short time
	// (internal/gui/bell), with no sound.
	w.mu.Lock()
	flashing, next := w.flash.At(gtx.Now, st.BellTime)
	w.mu.Unlock()
	if flashing {
		bg = mix(bg, st.Text, st.BellFlash)
		gtx.Execute(op.InvalidateCmd{At: next})
	}
	if dimmed != w.bar.dimmed || !w.bar.dimLogged {
		keylogf("bar focus=%v", !dimmed)
		w.bar.dimmed, w.bar.dimLogged = dimmed, true
	}
	bar := clip.Rect{Max: image.Pt(width, h)}
	paint.FillShape(gtx.Ops, bg, bar.Op())

	// The whole bar moves the window. The buttons sit over it with an
	// action of their own, so a press on them does not move it (Gio's
	// router takes the first action under the pointer).
	area := bar.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	w.bar.drag.Add(gtx.Ops)
	area.Pop()

	pad := gtx.Dp(unit.Dp(float32(st.Pad)))
	textW := min(topW, lines-markW)
	x := side + (lines-markW-textW)/2
	w.drawMark(gtx, th.Status, mark, x, pad, bg)
	w.barText(gtx, top, weight(st.TitleWeight), st.Text, image.Pt(x+markW, pad), lines-markW-(x-side), text.Start)
	w.barLine(gtx, hd.Subtitle, weight(st.SubtitleWeight), st.Dim, image.Pt(side, pad+w.barCellH), lines)

	for i := range w.bar.buttons {
		w.bar.buttons[i].shown = false
	}
	for _, p := range placed {
		b := w.bar.button(p.Button)
		b.shown = true
		w.barButton(gtx, st.Button, b, p.Rect, m.Circle, bg)
	}
	w.logButtons(placed)
}

// barMetrics is the window buttons' metrics in pixels, from the theme's
// sizes in dp.
func barMetrics(gtx layout.Context, b theme.BarButtonStyle) titlebar.Metrics {
	return titlebar.MetricsOf(b, func(v float64) int { return gtx.Dp(unit.Dp(float32(v))) })
}

// weight is the CSS weight w as Gio's, which is CSS's less 400:
// font.Normal is 0.
func weight(w int) font.Weight { return font.Weight(w - 400) }

// logButtons writes the buttons and the centre of each, in the window's
// pixels, to the key log when they change. The harness clicks them there
// (scripts/gui-smoke.sh).
func (w *window) logButtons(placed []titlebar.Placed) {
	if w.bar.placedLogged && slices.Equal(placed, w.bar.placed) {
		return
	}
	w.bar.placed, w.bar.placedLogged = slices.Clone(placed), true
	s := "bar buttons="
	for i, p := range placed {
		if i > 0 {
			s += ","
		}
		c := p.Rect.Min.Add(p.Rect.Size().Div(2))
		s += fmt.Sprintf("%v@%d:%d", p.Button, c.X, c.Y)
	}
	keylogf("%s", s)
}

// barLine draws one line of the bar, centred in width pixels from at,
// cut with an ellipsis if it does not fit.
func (w *window) barLine(gtx layout.Context, s string, weight font.Weight, c color.NRGBA, at image.Point, width int) {
	w.barText(gtx, s, weight, c, at, width, text.Middle)
}

// barText draws s in the bar's font, in width pixels from at, with the
// alignment align, cut with an ellipsis if it does not fit.
func (w *window) barText(gtx layout.Context, s string, weight font.Weight, c color.NRGBA, at image.Point, width int, align text.Alignment) {
	if s == "" || width <= 0 {
		return
	}
	defer op.Offset(at).Push(gtx.Ops).Pop()
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	f := w.barFont
	f.Weight = weight
	lc := gtx
	lc.Constraints = layout.Exact(image.Pt(width, w.barCellH))
	widget.Label{MaxLines: 1, Alignment: align}.Layout(lc, w.shaper, f, barSize(gtx, w.th()), s, material)
}

// fitLines is hd's two lines cut to fit width pixels. The subtitle loses
// the start of its path (titlebar.Header.Fit): the label would cut its
// end, which is the part that tells where the shell is. The top line has
// mark pixels less, for the mark before it, and loses the end of the
// title, never the app (titlebar.Header.FitTitle). topWidth is the top
// line's width in pixels, to centre it with the mark.
func (w *window) fitLines(hd titlebar.Header, width, mark int) (sub, top string, topWidth int) {
	f := &w.bar.fitted
	st := w.th().Bar
	if f.h != hd || f.width != width || f.mark != mark || f.font != w.barFont || f.px != w.barPx ||
		f.title != st.TitleWeight || f.subtitle != st.SubtitleWeight {
		f.h, f.width, f.mark, f.font, f.px = hd, width, mark, w.barFont, w.barPx
		f.title, f.subtitle = st.TitleWeight, st.SubtitleWeight
		f.sub = hd.Fit(width, func(s string) int { return w.barTextWidthOf(s, weight(st.SubtitleWeight)) })
		bold := func(s string) int { return w.barTextWidthOf(s, weight(st.TitleWeight)) }
		f.top = hd.FitTitle(width-mark, bold)
		f.topWidth = bold(f.top)
	}
	return f.sub, f.top, f.topWidth
}

// barTextWidthOf is the width in pixels of s in the bar's font with
// weight: the sum of the advances of its glyphs.
func (w *window) barTextWidthOf(s string, weight font.Weight) int {
	f := w.barFont
	f.Weight = weight
	w.shaper.LayoutString(text.Parameters{
		Font:     f,
		PxPerEm:  fixed.I(w.barPx),
		MaxLines: 1,
		MaxWidth: 1 << 20,
	}, s)
	var adv fixed.Int26_6
	for g, ok := w.shaper.NextGlyph(); ok; g, ok = w.shaper.NextGlyph() {
		adv += g.Advance
	}
	return adv.Ceil()
}

// barButton draws one window button in r, a circle of circle pixels in
// its middle, on the bar's colour bg, and takes its clicks in all of r.
// st.Shape is always "circle", the one shape that the theme takes for
// now (theme.BarButtonStyle).
func (w *window) barButton(gtx layout.Context, st theme.BarButtonStyle, b *barButton, r image.Rectangle, circle int, bg color.NRGBA) {
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	size := r.Size()
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	// Any action other than a move stops Gio's search for one, so the
	// press goes to the click gesture (see drawBar).
	system.ActionInputOp(b.action).Add(gtx.Ops)
	b.click.Add(gtx.Ops)
	area.Pop()

	// A round button, as Adwaita draws them.
	r2 := circle / 2
	mid := size.Div(2)
	round := clip.Ellipse{Min: mid.Sub(image.Pt(r2, r2)), Max: mid.Add(image.Pt(r2, r2))}
	fill := st.Fill
	switch {
	case b.click.Pressed():
		fill = st.Press
	case b.click.Hovered():
		fill = st.Hover
	}
	paint.FillShape(gtx.Ops, whiteOver(bg, fill), round.Op(gtx.Ops))
	c := f32.Pt(float32(size.X)/2, float32(size.Y)/2)

	// The icon keeps the size it had to the circle before the buttons
	// took libadwaita's size: half its side is 10/21 of the circle's
	// radius.
	s := float32(circle) * 5 / 21
	stroke := float32(gtx.Dp(unit.Dp(float32(st.Stroke))))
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
	paint.FillShape(gtx.Ops, w.th().Bar.Text, clip.Stroke{Path: p.End(), Width: stroke}.Op())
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
