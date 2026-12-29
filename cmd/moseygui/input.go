package main

import (
	"fmt"
	"unicode/utf8"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/keys"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
)

// drv is the driver (internal/gui/driver), which main gives newWindow:
// driver.Off, which keeps nothing, unless MOSEYGUI_DRIVER=1. newWindow
// sets it once, before anything logs or draws.
var drv driver.Sink = driver.Off{}

// keylogf adds a line to the key log: the driver's event log, which the
// harness and an agent read (docs/spec/driver.md §7). It has every focus
// change, key event and pointer event, and what each part of the window
// shows, to find where keys stop if the input freeze of 2026-11-30 comes
// back (GO3). With the driver off it makes nothing.
func keylogf(format string, args ...any) {
	if drv.On() {
		drv.Event(fmt.Sprintf(format, args...))
	}
}

// named is the keys package's name for each Gio key name it encodes.
var named = map[key.Name]keys.Key{
	key.NameReturn: keys.Enter, key.NameEnter: keys.Enter,
	key.NameTab: keys.Tab, key.NameDeleteBackward: keys.Backspace,
	key.NameEscape: keys.Escape, key.NameSpace: keys.Space,
	key.NameUpArrow: keys.Up, key.NameDownArrow: keys.Down,
	key.NameRightArrow: keys.Right, key.NameLeftArrow: keys.Left,
	key.NameHome: keys.Home, key.NameEnd: keys.End,
	key.NameInsert: keys.Insert, key.NameDeleteForward: keys.Delete,
	key.NamePageUp: keys.PageUp, key.NamePageDown: keys.PageDown,
	key.NameF1: keys.F1, key.NameF2: keys.F2, key.NameF3: keys.F3,
	key.NameF4: keys.F4, key.NameF5: keys.F5, key.NameF6: keys.F6,
	key.NameF7: keys.F7, key.NameF8: keys.F8, key.NameF9: keys.F9,
	key.NameF10: keys.F10, key.NameF11: keys.F11, key.NameF12: keys.F12,
	key.NameShift: keys.ShiftKey, key.NameCtrl: keys.CtrlKey,
	key.NameAlt: keys.AltKey, key.NameSuper: keys.SuperKey,
	key.NameCommand: keys.SuperKey,
}

// keypad is the keys package's keypad key for each Gio key name that the
// Gio fork marks as on the keypad (key.Event.Keypad, G14 (7)). With Num
// Lock off, Gio names a keypad key by the key it stands for, such as
// End for the 1 key.
var keypad = map[key.Name]keys.Key{
	"0": keys.KP0, "1": keys.KP1, "2": keys.KP2, "3": keys.KP3, "4": keys.KP4,
	"5": keys.KP5, "6": keys.KP6, "7": keys.KP7, "8": keys.KP8, "9": keys.KP9,
	".": keys.KPDecimal, "/": keys.KPDivide, "*": keys.KPMultiply,
	"-": keys.KPSubtract, "+": keys.KPAdd, "=": keys.KPEqual,
	key.NameEnter: keys.KPEnter, key.NameReturn: keys.KPEnter,
	key.NameLeftArrow: keys.KPLeft, key.NameRightArrow: keys.KPRight,
	key.NameUpArrow: keys.KPUp, key.NameDownArrow: keys.KPDown,
	key.NamePageUp: keys.KPPageUp, key.NamePageDown: keys.KPPageDown,
	key.NameHome: keys.KPHome, key.NameEnd: keys.KPEnd,
	key.NameInsert: keys.KPInsert, key.NameDeleteForward: keys.KPDelete,
}

// input takes this frame's key events and queues their bytes for the
// session, as a terminal would. It gives every press, repeat and release
// to the key tracker, which encodes them for the program's modes
// (terminal.md §5).
func (w *window) input(gtx layout.Context, tag *int) {
	gtx.Execute(key.FocusCmd{Tag: tag})
	modes, optional := w.keyModes()
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: tag},
			// Name "" is every key that no other filter takes. Tab is
			// named so that Gio does not use it to move the focus.
			key.Filter{Focus: tag, Optional: optional},
			key.Filter{Focus: tag, Name: key.NameTab, Optional: optional},
		)
		if !ok {
			return
		}
		w.keyEvent(ev, modes)
	}
}

// keyModes is the program's key modes for the encoder, and the modifiers
// that the window takes with a key. It takes Super keys only while the
// program asks for kitty codes: only that encoding carries Super.
// Otherwise they stay with Gio and the desktop, as before.
func (w *window) keyModes() (keys.Modes, key.Modifiers) {
	w.mu.Lock()
	var modes keys.Modes
	if w.grid != nil {
		modes.AppCursor = w.grid.Modes.AppCursorKeys
		modes.Kitty = keys.KittyFlags(w.grid.Modes.KittyKeyboard)
	}
	w.mu.Unlock()
	optional := key.ModCtrl | key.ModAlt | key.ModShift
	if modes.Kitty != 0 {
		optional |= key.ModSuper | key.ModCommand
	}
	return modes, optional
}

// keyEvent takes one key event or text event: from Gio, or from the
// driver, which comes here as a real key does (driver.go).
func (w *window) keyEvent(ev event.Event, modes keys.Modes) {
	// A key or text may be a character of a password: for an obscured
	// TextField (ui.md §5.6), or for a program with echo off. The log
	// gets no character of it (keys.KeyLine).
	switch e := ev.(type) {
	case key.EditEvent:
		keylogf("%s", keys.TextLine())
	case key.Event:
		_, isNamed := named[e.Name]
		keylogf("%s", keys.KeyLine(keys.Logged{
			Name: string(e.Name), Named: isNamed,
			Modifiers: e.Modifiers.String(), State: e.State.String(),
			Surface: w.uiDraw.focus.At() != uilayout.NoSurface,
		}))
	default:
		keylogf("%T %+v", ev, ev)
	}
	switch e := ev.(type) {
	case key.EditEvent:
		// Any key starts the cursor's blink again (terminal.md §8.2).
		w.activity()
		// A TextField that the keys type into takes the text
		// (ui.md §12); it is not logged.
		if w.fieldText(&w.uiDraw.uiWidgets, e.Text) {
			return
		}
		if w.surfaceKey() {
			return
		}
		// Text from the input method: a printable key with no Ctrl
		// or Alt, or composed text. The IME's edit model comes later
		// (terminal.md §5). While the search is open, the text is for it.
		if w.findOpen() {
			w.findText(e.Text)
			return
		}
		w.toProgram(w.tracker.Text(e.Text, modes))
	case key.Event:
		if e.State == key.Press {
			w.activity()
		}
		if w.eatRelease(e) {
			return
		}
		if w.menuKey(e) {
			w.eat(e)
			return
		}
		// The layout's keys first, then the keys of the surface with
		// the focus (ui.md §12, keymap.go).
		if e.State == key.Press && w.routeKey(e) {
			w.eat(e)
			return
		}
		if (e.State == key.Press || e.State == key.Release) && w.surfaceKeyEvent(e) {
			return
		}
		if e.State == key.Press && w.findKey(e) {
			w.eat(e)
			return
		}
		b := w.keyBytes(e, modes)
		if modifierKey(e.Name) {
			// Shift must not put the view at the bottom before
			// Shift+Page Up comes.
			w.keys.Push(b)
			return
		}
		w.toProgram(b)
	}
}

// surfaceKeyEvent drops e when a surface has the focus, and logs a press
// (surfaceKey). The layout's keys and the surface's own bindings come
// before it (routeKey), as the local actions come first (ui.md §12).
func (w *window) surfaceKeyEvent(e key.Event) bool {
	if w.uiDraw.focus.At() == uilayout.NoSurface {
		return false
	}
	if e.State == key.Press && w.uiDraw.selectedField(w.focusedSurface(&w.uiDraw.uiWidgets)) == nil {
		// A key of a TextField's text comes again as text
		// (fieldText); only a key that no field takes is logged.
		w.surfaceKey()
	}
	return true
}

// surfaceKey drops a key when a surface has the focus, logs it, and says
// so. Only a TextField takes text (fieldText), so the surface takes no
// other key, and the terminal gets none without the focus (ui.md §12).
// The key itself is not logged: it may be a password.
func (w *window) surfaceKey() bool {
	seq := w.uiDraw.focus.At()
	if seq == uilayout.NoSurface {
		return false
	}
	uilogf("surface key id=%d dropped: no field takes it", seq)
	return true
}

// toProgram queues b for the program. Bytes for the program put the view
// back at the bottom, as in GNOME Terminal, so that the user sees what
// the program does with them (terminal.md §2).
func (w *window) toProgram(b []byte) {
	if len(b) == 0 {
		return
	}
	w.toBottom()
	w.keys.Push(b)
}

// keyBytes is the bytes for a key event, or nil when the input method
// brings the key as text instead. The Gio fork gives Caps Lock and Num
// Lock (G14 (6)), which the kitty encoder reports.
func (w *window) keyBytes(e key.Event, modes keys.Modes) []byte {
	var m keys.Mod
	if e.Modifiers.Contain(key.ModShift) {
		m |= keys.Shift
	}
	if e.Modifiers.Contain(key.ModAlt) {
		m |= keys.Alt
	}
	if e.Modifiers.Contain(key.ModCtrl) {
		m |= keys.Ctrl
	}
	if e.Modifiers&(key.ModSuper|key.ModCommand) != 0 {
		m |= keys.Super
	}
	if e.Modifiers.Contain(key.ModCapsLock) {
		m |= keys.CapsLock
	}
	if e.Modifiers.Contain(key.ModNumLock) {
		m |= keys.NumLock
	}
	pressed := e.State == key.Press
	if k, ok := keypad[e.Name]; ok && e.Keypad {
		return w.tracker.Named(k, m, pressed, modes)
	}
	if k, ok := named[e.Name]; ok {
		return w.tracker.Named(k, m, pressed, modes)
	}
	// A character key: Gio names a letter by its capital, and another
	// key by its character with the Shift state applied. The Gio fork
	// gives the key's unshifted character in its layout (G14 (7));
	// without it, the tracker guesses it from the US layout.
	r, size := utf8.DecodeRuneInString(string(e.Name))
	if size != len(e.Name) {
		return nil
	}
	return w.tracker.Key(keys.CharFromKey(r, e.Unshifted, m&keys.Shift != 0), m, pressed, modes)
}
