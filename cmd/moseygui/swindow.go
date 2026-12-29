package main

import (
	"fmt"
	"image"
	"io"
	"log"
	"strings"

	gioapp "gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// In separate mode each surface of a group with no place has a native
// window of its own (docs/spec/ui.md §11). The windows are in this
// process, as more gioapp.Windows, because the surfaces come on the
// session's connection. Each window has its own event loop, so its own
// widget state, focus and text.Shaper; what it shares with the session's
// window is under w.mu.
//
// The window's title bar is the surface's frame (ui.md §13): moseygui
// draws it, in the `bar` shape, and a drag on it moves the window. The
// user closes the window as any other, with the compositor's key or
// menu: the surface is then hidden until its owner deletes it or creates
// it again (ui.md §11). moseygui sends nothing, because A2UI has no
// close.

// surfaceWinSize is a surface window's size when it opens [D: Claude,
// 2026-12-13, Dan's standing call: room for a short list and its
// buttons; the window manager places and sizes it after that].
var surfaceWinSize = [2]unit.Dp{360, 240}

// surfaceWin is one surface's own window.
type surfaceWin struct {
	parent *window
	seq    uint64
	w      *gioapp.Window
	// closing says that moseygui closes the window, because its surface
	// went or got a place in the layout, so its end is not the user's.
	// It is set under parent.mu.
	closing bool

	// The rest only the window's event loop uses.
	faces  []font.FontFace
	shaper *text.Shaper
	wd     uiWidgets
	// focused is whether the compositor gave the window the keyboard
	// focus. It does not give the surface the focus (ui.md §12).
	focused bool
	// tag takes the window's keys, to drop and log them (keys). held is
	// each key whose press sent an action, until its release, so that its
	// repeats send none.
	tag  int
	held map[key.Name]bool
	// paste asks for the clipboard's text, for the TextField that the
	// keys type into (ui.md §5.6 rule 4).
	paste bool
	// title and frameLine are what the window's title and the key log
	// showed last.
	title, frameLine string
	// jobs is the driver's work for the event loop, and facts the frame
	// that the last frame drew, for the driver's tree (driver.go).
	jobs  jobs
	facts frame.Facts
	// th is the theme that the frame drew facts with.
	th *theme.Theme
}

// syncWindows opens a window for each surface that the layout gives no
// place, in separate mode, and closes the windows of the surfaces that
// went or got a place (ui.md §11). It gives the windows that stay, to be
// asked for a frame after w.mu is let go: a new surface state may change
// what they show. The caller holds w.mu.
func (w *window) syncWindows() []*surfaceWin {
	if w.ui.faces == nil {
		// Open has not run: no surface comes before the first screen.
		return nil
	}
	want := map[uint64]*a2ui.Surface{}
	for _, s := range w.placement().Windows {
		want[s.Seq] = s
	}
	var stay []*surfaceWin
	for seq, sw := range w.ui.wins {
		if _, ok := want[seq]; ok {
			stay = append(stay, sw)
			continue
		}
		// The window closes itself in its own loop (surfaceWin.loop),
		// when the Invalidate after w.mu is let go wakes it: Gio's
		// Perform is not safe from another goroutine.
		sw.closing = true
		delete(w.ui.wins, seq)
		stay = append(stay, sw)
		keylogf("surface gone id=%d", seq)
	}
	for seq := range w.ui.hidden {
		if _, ok := want[seq]; !ok {
			delete(w.ui.hidden, seq)
			keylogf("surface gone id=%d", seq)
		}
	}
	for seq, s := range want {
		if _, ok := w.ui.wins[seq]; ok || w.ui.hidden[seq] {
			continue
		}
		releaseConsole()
		sw := &surfaceWin{parent: w, seq: seq, w: new(gioapp.Window), faces: w.ui.faces, wd: newUIWidgets(w.host.Zone, w.env.Locale), held: map[key.Name]bool{}}
		// Decorated(false): the frame is the title bar (ui.md §13). The
		// app_id is the group's (uilayout.AppID), so that the user's
		// window manager rules can place each kind of surface window: a
		// compositor takes no placement from the application (ui.md
		// §11). The title is the frame's line from the first frame on.
		id := uilayout.AppID(s.Group)
		sw.w.Option(gioapp.AppID(id), gioapp.Title(strings.Replace(id, ".", " ", 1)), gioapp.Size(surfaceWinSize[0], surfaceWinSize[1]), gioapp.Decorated(false))
		w.ui.wins[seq] = sw
		keylogf("surface shown id=%d group=%s place=window mode=%s", seq, s.Group, w.ui.lay.Mode)
		go sw.loop()
	}
	return stay
}

// loop is the surface window's event loop.
func (sw *surfaceWin) loop() {
	var ops op.Ops
	asked := false
	for {
		switch e := sw.w.Event().(type) {
		case gioapp.DestroyEvent:
			if e.Err != nil {
				log.Printf("moseygui: the window of surface %d: %v", sw.seq, e.Err)
			}
			// The window's copy of the data model goes with it: its
			// fields' text is zeroed (ui.md §5.6).
			sw.wd.wipeEdits(true)
			sw.parent.a11y.closed(sw.name())
			sw.ended()
			return
		case gioapp.ConfigEvent:
			if e.Config.Focused == sw.focused {
				continue
			}
			sw.focused = e.Config.Focused
			// No release comes for a key that goes up from now on.
			clear(sw.held)
			keylogf("surface window id=%d focused=%v", sw.seq, sw.focused)
			if !sw.focused && sw.wd.focus.Blur() {
				sw.wd.logFocus(sw.name())
			}
			sw.w.Invalidate()
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
			// The driver's acts go through the same handlers as Gio's
			// events, and its reads see what the frame drew (driver.go).
			frameJobs := sw.jobs.start(gtx)
			sw.frame(gtx)
			e.Frame(gtx.Ops)
			fe := frameEnd{gtx: gtx, ops: &ops, size: e.Size}
			frameJobs.end(fe)
			sw.parent.a11y.frame(sw.name(), func() driver.Window { return sw.treeOf(fe) }, sw.w.Invalidate)
		}
		// Every event checks for the close, not only a frame: a hidden
		// window, minimised or on another workspace, gets no frames, but
		// Gio gives an event for each Invalidate (syncWindows).
		if !asked && sw.isClosing() {
			asked = true
			sw.w.Perform(system.ActionClose)
		}
	}
}

// isClosing says whether moseygui closes the window (closing).
func (sw *surfaceWin) isClosing() bool {
	sw.parent.mu.Lock()
	defer sw.parent.mu.Unlock()
	return sw.closing
}

// name is the window's name in the key log.
func (sw *surfaceWin) name() string { return fmt.Sprint(sw.seq) }

// ended is the window's end. When moseygui did not close it, the user
// did: the surface stays hidden until its owner deletes it or creates it
// again (ui.md §11). The hosts list has no owner, so its close ends the
// process. A sessions list's connection ends instead.
func (sw *surfaceWin) ended() {
	p := sw.parent
	p.mu.Lock()
	user := !sw.closing && p.ui.wins[sw.seq] == sw
	var list *sessionsList
	asked := false
	if user {
		delete(p.ui.wins, sw.seq)
		p.ui.hidden[sw.seq] = true
		list = p.listBySeq(sw.seq)
		// A closed question is a no, as an empty line on the terminal
		// is (ui.md §7.4).
		asked = p.answerConsent(sw.seq, nil)
	}
	p.mu.Unlock()
	if asked {
		keylogf("surface window closed id=%d: the question is answered no", sw.seq)
		return
	}
	if list != nil {
		// A sessions list's window that the user closes ends its
		// connection: its seq goes when the connection ends, and a new
		// click on the host opens a new list (ui.md §7.1, §11).
		keylogf("surface window closed id=%d: the sessions list of %s ends", sw.seq, list.host)
		list.cancel()
		return
	}
	if user && sw.seq == hosts.Seq {
		// The hosts list has no owner. With -list it is the reason that
		// the process runs, so its close ends the process (ShowHosts).
		keylogf("surface window closed id=%d: the hosts list ends", sw.seq)
		p.mu.Lock()
		if c := p.ui.hostsClosed; c != nil {
			p.ui.hostsClosed = nil
			close(c)
		}
		p.mu.Unlock()
		return
	}
	if user {
		keylogf("surface window closed id=%d: hidden until its owner deletes it or creates it again", sw.seq)
	}
}

// frame draws the surface in all of the window, its frame on top as the
// title bar.
func (sw *surfaceWin) frame(gtx layout.Context) {
	p := sw.parent
	p.mu.Lock()
	closing := sw.closing
	var s *a2ui.Surface
	path := p.uiPath()
	if sw.seq == hosts.Seq {
		// The hosts list is local, not in the UI state; shownSurfaces
		// shows no remote surface with its seq (ui.md §7.1).
		s = p.ui.hostsList
	} else if c := p.consentSurface(); c != nil && c.Seq == sw.seq {
		// The copy question is local too (ui.md §7.4).
		s = c
	} else if l := p.listBySeq(sw.seq); l != nil {
		// A sessions list, on its own connection, with its own path
		// (ui.md §3.7, §7.1).
		s, path = l.surface, l.path
	} else if p.ui.surfaces != nil {
		s, _ = p.ui.surfaces.Get(sw.seq)
	}
	lay, local, asked := p.ui.lay, p.ui.hostsList, p.consentSurface()
	p.mu.Unlock()

	size := gtx.Constraints.Max
	th := p.th()
	// The panel is a little translucent (ui.md §7.2), so it goes over
	// the theme's surface, not over what Gio clears the window to.
	paint.FillShape(gtx.Ops, th.Surface, clip.Rect{Max: size}.Op())
	paint.FillShape(gtx.Ops, th.SurfaceContainer, clip.Rect{Max: size}.Op())
	// The window takes every key, so that a key that the user meant for
	// the terminal is dropped and logged here, not lost unseen
	// (ui.md §12).
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, &sw.tag)
	gtx.Execute(key.FocusCmd{Tag: &sw.tag})
	sw.keys(gtx, lay)
	sw.pasteWork(gtx)
	if closing || s == nil {
		return
	}
	if sw.shaper == nil {
		sw.shaper = text.NewShaper(text.WithCollection(sw.faces))
	}

	facts := factsOf(path, s, s == local || s == asked, sw.wd.focus.At() == sw.seq)
	sw.facts, sw.th = facts, th
	sw.frameLine = logFrame(th, sw.seq, facts, sw.frameLine)
	if t := facts.Line(); t != sw.title {
		sw.title = t
		sw.w.Option(gioapp.Title(t))
	}
	r := &renderer{
		wd: &sw.wd, shaper: sw.shaper,
		// hosts names the hosts list, so that the frame it draws is
		// this machine's, as the one that the key log has (factsOf).
		f: &uiFrame{lay: lay, path: path, th: th, hosts: local, consent: asked}, press: p.pressed, titleBar: true,
	}
	gtx.Constraints.Min = image.Point{}
	r.surface(gtx, s, "bar")
	// The window's edge: the focus ring while the surface has the focus,
	// else the hairline edge (ui.md §7.2, §12).
	r.outline(gtx, image.Rectangle{Max: size}, 0, sw.wd.focus.At() == sw.seq)
	sw.wd.endFrame(gtx, r.placed, sw.name())
	// Gio draws a hidden window no frame (askSlides), and a surface's
	// window has no mode of its own here.
	sw.wd.askSlides(gtx, r.placed, th.Progress(), sw.name(), false)
	// The window takes the keys while the window manager gives it the
	// focus, as any app's window does [D: Dan, 2026-12-16, step 26 (5)].
	// It is done after the frame, because Take needs a surface that a
	// frame drew: the window's first frame comes after its first focus.
	if sw.focused && sw.wd.focus.Take(sw.seq) {
		sw.wd.logFocus(sw.name())
		gtx.Execute(op.InvalidateCmd{})
	}
}

// keys takes this frame's keys. A key that the layout binds does its
// local action, as in a session's window (localAction, uilayout.Route,
// ui.md §12). While the surface has the focus, a key that it binds in
// mosey_keys sends its action to the owner. Every other key is dropped,
// and each press is logged: only a TextField takes text, so a
// surface takes no other key, and without the focus it may take none.
// The key itself is not logged: it may be a password that the user
// typed for the terminal.
func (sw *surfaceWin) keys(gtx layout.Context, lay *uilayout.Layout) {
	all := key.ModCtrl | key.ModAlt | key.ModShift | key.ModSuper | key.ModCommand
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: &sw.tag},
			key.Filter{Focus: &sw.tag, Optional: all},
			// Tab is named so that Gio does not use it to move its focus.
			key.Filter{Focus: &sw.tag, Name: key.NameTab, Optional: all},
		)
		if !ok {
			return
		}
		sw.keyEvent(ev, lay)
	}
}

// keyEvent takes one key event or text event: from Gio, or from the
// driver, which comes here as a real key does (driver.go).
func (sw *surfaceWin) keyEvent(ev event.Event, lay *uilayout.Layout) {
	pressed := false
	switch e := ev.(type) {
	case key.Event:
		pressed = e.State == key.Press
		if !pressed {
			delete(sw.held, e.Name)
			return
		}
		// The surface that the last frame drew, so that the action
		// resolves from the data that the user sees (routeKey).
		var focused *a2ui.Surface
		if sw.wd.focus.At() == sw.seq {
			focused = sw.wd.drawnSurface(sw.seq)
		}
		k := wireKey(e)
		var step uiview.Step
		var parts []uiview.Part
		if focused != nil {
			step, parts = sw.wd.selectKey(focused, k)
		}
		d, a := lay.Route(k, focused, false, step.Taken)
		switch {
		case d == uilayout.ToLocal && a.Name == uilayout.ActPaste && sw.wd.selectedField(focused) != nil:
			// A paste goes into the TextField (ui.md §5.6).
			if !sw.held[e.Name] {
				sw.paste = true
			}
			sw.held[e.Name] = true
			sw.w.Invalidate()
			return
		case d == uilayout.ToLocal && a.Name == uilayout.ActCopy && sw.wd.localCopy(focused):
			// A copy takes the field's selection (B34): pasteWork
			// writes it.
			sw.w.Invalidate()
			return
		case d != uilayout.ToLocal && d != uilayout.ToWidget && sw.parent.fieldKey(&sw.wd, focused, k):
			sw.w.Invalidate()
			return
		}
		switch d {
		case uilayout.ToWidget:
			sw.parent.takeStep(&sw.wd, sw.seq, step, parts, !sw.held[e.Name])
			sw.held[e.Name] = true
			sw.w.Invalidate()
			return
		case uilayout.ToLocal:
			sw.localAction(a.Name, !sw.held[e.Name])
			sw.held[e.Name] = true
			return
		case uilayout.ToSurface:
			// A held key sends its action once (keymap.go).
			if !sw.held[e.Name] {
				sw.held[e.Name] = true
				sw.parent.keyAction(&sw.wd, focused, a)
			}
			return
		}
	case key.EditEvent:
		// A TextField that the keys type into takes the text
		// (ui.md §5.6); it is not logged.
		if sw.wd.focus.At() == sw.seq && sw.parent.fieldText(&sw.wd, e.Text) {
			sw.w.Invalidate()
			return
		}
		pressed = true
	}
	if !pressed {
		return
	}
	if sw.wd.focus.At() == sw.seq && sw.wd.selectedField(sw.wd.drawnSurface(sw.seq)) != nil {
		// The key's text comes again as text, for the field
		// (fieldText).
		return
	}
	if sw.wd.focus.At() != sw.seq {
		uilogf("surface key id=%d dropped: the surface does not have the focus", sw.seq)
	} else {
		uilogf("surface key id=%d dropped: no field takes it", sw.seq)
	}
}

// localAction does the local action name in a surface's own window (ui.md
// §12) [D: Dan, 2026-12-16, step 26 (5): the layout keys act there too].
// first is false for a held key's repeat. The new window opens as from
// the session's window, and the focus actions keep the keys in the
// surface, the window's one stop. The others act on a terminal, which
// this window does not have, so they do nothing here and are logged
// [D: Claude].
func (sw *surfaceWin) localAction(name string, first bool) {
	switch name {
	case uilayout.ActNewWindow:
		keylogf("surface window id=%d local action=%s", sw.seq, name)
		if first {
			sw.parent.openWindow()
		}
	case uilayout.ActFocusNext, uilayout.ActFocusPrevious:
		keylogf("surface window id=%d local action=%s", sw.seq, name)
		if sw.wd.focus.Take(sw.seq) {
			sw.wd.logFocus(sw.name())
			sw.w.Invalidate()
		}
	default:
		keylogf("surface window id=%d local action=%s: no terminal here", sw.seq, name)
	}
}

// pasteWork reads the clipboard when a paste asked for it, and puts its
// text in the TextField that the keys type into (ui.md §5.6). It writes a
// field's copy to the clipboard too.
func (sw *surfaceWin) pasteWork(gtx layout.Context) {
	// A field's copy, and its Ctrl+V (caret.go).
	sw.wd.writeFieldClip(gtx)
	if sw.wd.fieldClip.read {
		sw.wd.fieldClip.read, sw.paste = false, true
	}
	if sw.paste {
		sw.paste = false
		gtx.Execute(clipboard.ReadCmd{Tag: &sw.tag})
	}
	for {
		ev, ok := gtx.Event(transfer.TargetFilter{Target: &sw.tag, Type: textType})
		if !ok {
			return
		}
		e, ok := ev.(transfer.DataEvent)
		if !ok {
			continue
		}
		r := e.Open()
		// The longest text that a field takes, a longText field's; the
		// field refuses a paste that is too long for it.
		b, err := io.ReadAll(io.LimitReader(r, secret.MaxLongText+1))
		r.Close()
		if err == nil && sw.wd.focus.At() == sw.seq {
			sw.parent.fieldPaste(&sw.wd, b)
			sw.w.Invalidate()
		}
		clear(b)
	}
}
