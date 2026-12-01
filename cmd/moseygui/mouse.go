package main

import (
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/mouse"
	"github.com/danielbodart/mosey/internal/screen"
)

// pointerState is the mouse state from one pointer event to the next.
// Only the event loop's goroutine uses it.
type pointerState struct {
	// tracker decides where each press, drag and release goes (§3.4).
	tracker mouse.Tracker
	// buttons is the buttons that were down after the last event. Gio
	// gives the set of buttons, not the one that changed.
	buttons pointer.Buttons
	// taken is the buttons whose press the right-click menu took, so
	// that their release goes nowhere either (links.go).
	taken pointer.Buttons
	// wheelX and wheelY turn Gio's wheel distances into steps (§3.2).
	// wheelTo is where their steps went last: a remainder that was
	// meant for the history must not become a step for the program.
	wheelX, wheelY mouse.Wheel
	wheelTo        mouse.Target
	// at is the time of the event that is being handled, for the click
	// count of a double-click (selection.Clicks).
	at time.Duration
	// pos is the pointer's last position in pixels, and inside says that
	// it is in the window: the link under it shows (G15), and the menu
	// opens there (§3.3).
	pos    f32.Point
	inside bool
}

// wheelStep is the distance of one wheel step, in Gio's scroll units.
// Gio on Wayland gives one notch of a mouse wheel as ten times the
// compositor's axis value (app/os_wayland.go, flushScroll). libinput
// gives a notch as its click angle in degrees, 15 by default (libinput's
// documentation, "Wheel scrolling"). [derived] So a notch is 150, and
// one notch is one wheel button for the program, as xterm sends one
// button event for each notch. A wheel with another click angle, or a
// touchpad, carries the remainder to the next event (mouse.Wheel). The
// history scrolls by its own step (wheelRow, history.go).
const wheelStep = 150

// buttonOf is the mouse package's name for each Gio button.
var buttonOf = []struct {
	gio pointer.Buttons
	b   mouse.Button
}{
	{pointer.ButtonPrimary, mouse.Left},
	{pointer.ButtonTertiary, mouse.Middle},
	{pointer.ButtonSecondary, mouse.Right},
	{pointer.ButtonQuaternary, mouse.Back},
	{pointer.ButtonQuinary, mouse.Forward},
}

// pointerInput takes this frame's pointer events. While the program asks
// for the mouse, the tracker encodes them and they go to the program
// through the key queue, in order with the keys. Otherwise they stay in
// the window (§3.4).
func (w *window) pointerInput(gtx layout.Context, tag *int) {
	m := w.modes()
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: tag,
			Kinds:  pointer.Press | pointer.Release | pointer.Move | pointer.Drag | pointer.Scroll | pointer.Cancel | pointer.Enter | pointer.Leave,
			// Every distance: the Wheel bounds the steps itself.
			ScrollX: pointer.ScrollRange{Min: math.MinInt32, Max: math.MaxInt32},
			ScrollY: pointer.ScrollRange{Min: math.MinInt32, Max: math.MaxInt32},
		})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		// The harness reads these lines: a move's modifiers say that
		// Shift reached the window (scripts/gui-smoke.sh).
		keylogf("pointer %v mods=%v buttons=%v at %v scroll=%v", e.Kind, e.Modifiers, e.Buttons, e.Position, e.Scroll)
		w.pointerEvent(m, e)
	}
}

// modes is the newest screen's modes.
func (w *window) modes() screen.Modes {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return screen.Modes{}
	}
	return w.grid.Modes
}

func (w *window) pointerEvent(m screen.Modes, e pointer.Event) {
	p := &w.pointer
	if e.Source != pointer.Mouse {
		// A touch screen gives no buttons. Touch is not in moseygui v1
		// (§3), so it does not reach the program.
		return
	}
	if e.Kind == pointer.Cancel {
		// Gio took the pointer away, and no release comes.
		p.tracker.Reset()
		p.buttons, p.taken = 0, 0
		w.pointerReset()
		return
	}
	p.pos, p.inside = e.Position, e.Kind != pointer.Leave
	if e.Kind == pointer.Enter || e.Kind == pointer.Leave {
		return
	}
	w.mu.Lock()
	cols, rows := w.cols, w.rows
	w.mu.Unlock()
	col, row := mouse.Cell(e.Position.X, e.Position.Y, w.cellW, float32(w.cellH), cols, rows)
	mod := modOf(e.Modifiers)
	p.at = e.Time
	switch e.Kind {
	case pointer.Press, pointer.Release:
		// One Gio event can change more than one button, if an event
		// was missed. Releases first, so that a lost release does not
		// keep the grab of an old press.
		for _, kind := range []mouse.Kind{mouse.Release, mouse.Press} {
			for _, bt := range buttonOf {
				was, is := p.buttons&bt.gio != 0, e.Buttons&bt.gio != 0
				switch {
				case kind == mouse.Release && was && !is && p.taken&bt.gio != 0:
					// The menu took the press (§3.3).
					p.taken &^= bt.gio
				case kind == mouse.Press && !was && is && w.menuPress(bt.gio, e.Position):
					p.taken |= bt.gio
				case (kind == mouse.Release && was && !is) || (kind == mouse.Press && !was && is):
					w.mouseEvent(m, mouse.Event{Kind: kind, Button: bt.b, Mod: mod, Col: col, Row: row})
				}
			}
		}
		p.buttons = e.Buttons
	case pointer.Move, pointer.Drag:
		w.mouseEvent(m, mouse.Event{Kind: mouse.Motion, Mod: mod, Col: col, Row: row})
	case pointer.Scroll:
		w.wheel(m, e, mod, col, row)
	}
}

// mouseEvent sends e to the program if the tracker gives it to the
// program. A local event is for the selection (§3.3, select.go).
func (w *window) mouseEvent(m screen.Modes, e mouse.Event) {
	to, b := w.pointer.tracker.Handle(m, e)
	if to == mouse.Program {
		w.keys.Push(b)
		return
	}
	w.localMouse(e, w.pointer.at)
}

// wheel turns a scroll distance into steps. While the program has the
// mouse, each step is a press of a wheel button at the pointer's cell,
// as in xterm. Otherwise the steps scroll the history, or on the
// alternate screen send cursor keys (§3.2).
func (w *window) wheel(m screen.Modes, e pointer.Event, mod mouse.Mod, col, row int) {
	p := &w.pointer
	to := mouse.Route(m, mod)
	if to != p.wheelTo {
		p.wheelX.Reset()
		p.wheelY.Reset()
		p.wheelTo = to
	}
	if to == mouse.Local {
		// The history turns the distance into rows itself, with its
		// own remainder (scrollback.Wheel). Gio gives Shift with the
		// vertical wheel as a horizontal distance (app/os_wayland.go).
		// Shift+wheel scrolls the history as the wheel does
		// (mouse.Route), so it counts as vertical.
		dist := e.Scroll.Y
		if mod&mouse.Shift != 0 {
			dist += e.Scroll.X
		}
		if mouse.AltScroll(m) {
			// The alternate screen has no history: each step is three
			// Up or Down keys for the program (§3.2), as xterm's mode
			// 1007 sends them. They go in order with the keys.
			if n := p.wheelY.Steps(dist, wheelStep); n != 0 {
				keylogf("wheel keys steps=%d", n)
				w.keys.Push(mouse.AltScrollBytes(m, n))
			}
			return
		}
		w.scrollHistory(dist)
		return
	}
	// A positive distance is down or right: the wheel turns towards the
	// user, and the text moves up.
	dy := p.wheelY.Steps(e.Scroll.Y, wheelStep)
	dx := p.wheelX.Steps(e.Scroll.X, wheelStep)
	w.wheelSteps(m, dy, mouse.WheelDown, mouse.WheelUp, mod, col, row)
	w.wheelSteps(m, dx, mouse.WheelRight, mouse.WheelLeft, mod, col, row)
}

// wheelSteps sends n steps of the button pos, or -n of neg if n is
// negative.
func (w *window) wheelSteps(m screen.Modes, n int, pos, neg mouse.Button, mod mouse.Mod, col, row int) {
	b := pos
	if n < 0 {
		b, n = neg, -n
	}
	for range n {
		w.mouseEvent(m, mouse.Event{Kind: mouse.Press, Button: b, Mod: mod, Col: col, Row: row})
	}
}

func modOf(k key.Modifiers) mouse.Mod {
	var m mouse.Mod
	if k.Contain(key.ModShift) {
		m |= mouse.Shift
	}
	if k.Contain(key.ModAlt) {
		m |= mouse.Alt
	}
	if k.Contain(key.ModCtrl) {
		m |= mouse.Ctrl
	}
	return m
}
