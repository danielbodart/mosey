package main

import (
	"gioui.org/io/key"

	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The keys of the layout and the surfaces (docs/spec/ui.md §12). The
// layout binds keys to the local actions in its mosey_keys, and a
// surface binds keys to A2UI actions for its owner. internal/gui/layout
// says where a press goes (Route); this file gives it the press in the
// key grammar and acts on what it says.

// wireNames is the key grammar's name for each Gio key name that is not a
// single character (ui.md §12): the one table between Gio and the wire.
// Gio names the keypad's Enter apart from Return; the grammar has one
// Enter. A single character is the same in both (wireName).
var wireNames = map[key.Name]string{
	key.NameReturn: "Enter", key.NameEnter: "Enter",
	key.NameTab: "Tab", key.NameEscape: "Escape",
	key.NameDeleteBackward: "Backspace", key.NameDeleteForward: "Delete",
	key.NameUpArrow: "ArrowUp", key.NameDownArrow: "ArrowDown",
	key.NameLeftArrow: "ArrowLeft", key.NameRightArrow: "ArrowRight",
	key.NamePageUp: "PageUp", key.NamePageDown: "PageDown",
	key.NameHome: "Home", key.NameEnd: "End", key.NameSpace: "Space",
	key.NameF1: "F1", key.NameF2: "F2", key.NameF3: "F3", key.NameF4: "F4",
	key.NameF5: "F5", key.NameF6: "F6", key.NameF7: "F7", key.NameF8: "F8",
	key.NameF9: "F9", key.NameF10: "F10", key.NameF11: "F11", key.NameF12: "F12",
}

// wireKey is the press e in the key grammar, or "" when the grammar has
// no name for it, so that no binding takes it. Gio names a letter by its
// capital and another character key by its character with the Shift
// state applied, as the grammar does (uilayout.KeyName). Caps Lock and
// Num Lock are states, not held keys, so they change no binding. macOS's
// Command counts as Super, as the key encoder counts it (input.go).
func wireKey(e key.Event) string {
	var m uilayout.Mods
	mods := e.Modifiers.WithoutLocks()
	if mods.Contain(key.ModCtrl) {
		m |= uilayout.Ctrl
	}
	if mods.Contain(key.ModShift) {
		m |= uilayout.Shift
	}
	if mods.Contain(key.ModAlt) {
		m |= uilayout.Alt
	}
	if mods&(key.ModSuper|key.ModCommand) != 0 {
		m |= uilayout.Super
	}
	name, ok := wireNames[e.Name]
	if !ok {
		name = string(e.Name)
	}
	k, _ := uilayout.KeyName(m, name)
	return k
}

// routeKey acts on a key press in the session's window when a binding
// takes it: a local action of the layout, or an action of the surface
// with the focus. It says whether it took the key. A key that it does
// not take goes on: to the surface's drop, the search or the terminal
// (input). The focused surface is the one that the last frame drew, not
// the newest state, so that its action resolves from the data that the
// user sees, as a Button's does.
func (w *window) routeKey(e key.Event) bool {
	w.mu.Lock()
	lay := w.ui.lay
	w.mu.Unlock()
	var focused *a2ui.Surface
	if seq := w.uiDraw.focus.At(); seq != uilayout.NoSurface {
		focused = w.uiDraw.drawnSurface(seq)
	}
	k := wireKey(e)
	var step uiview.Step
	var parts []uiview.Part
	if focused != nil {
		step, parts = w.uiDraw.selectKey(focused, k)
	}
	d, a := lay.Route(k, focused, true, step.Taken)
	switch {
	case d == uilayout.ToLocal && a.Name == uilayout.ActPaste && w.uiDraw.selectedField(focused) != nil:
		// A paste goes into the TextField that the keys type into
		// (ui.md §5.6): clipboardWork reads the clipboard.
		if !w.eaten[e.Name] {
			w.pasting.readClipboard, w.pasting.toField = true, true
		}
		return true
	case d == uilayout.ToLocal && a.Name == uilayout.ActCopy && w.uiDraw.localCopy(focused):
		// A copy takes the selection of the TextField that the keys
		// type into, not the terminal's (B34): clipboardWork writes it.
		return true
	case d != uilayout.ToLocal && d != uilayout.ToWidget && w.fieldKey(&w.uiDraw.uiWidgets, focused, k):
		// The field's own keys come before the surface's mosey_keys
		// (ui.md §12).
		w.w.Invalidate()
		return true
	}
	switch d {
	case uilayout.ToLocal:
		return w.localAction(a.Name, !w.eaten[e.Name])
	case uilayout.ToWidget:
		w.takeStep(&w.uiDraw.uiWidgets, focused.Seq, step, parts, !w.eaten[e.Name])
		w.w.Invalidate()
		return true
	case uilayout.ToSurface:
		if !w.eaten[e.Name] {
			w.keyAction(&w.uiDraw.uiWidgets, focused, a)
		}
		return true
	}
	return false
}

// keyAction sends the action a that a key of the surface s gives, as a
// Button's press goes (window.act): once for each press, not for each
// repeat, and never one that breaks a bound of ui.md §6. s is the window
// d's copy (drawnSurface), so the context carries what the user typed. A
// local surface, such as the copy question, acts on it here. The key
// itself is not logged.
func (w *window) keyAction(d *uiWidgets, s *a2ui.Surface, a a2ui.Action) {
	if a.Call != nil {
		// A call, such as openUrl: as a Button's press (runCall).
		open, err := uiview.KeyCall(s, a, d.locale)
		w.runCall(d, s.Seq, open, err, uiview.KeySource, "key")
		return
	}
	ev, err := uiview.KeyAction(s, a, d.locale)
	if err != nil {
		// A call of the context failed (B24): as a Button's press.
		uilogf("surface key id=%d source=%s action=%s not sent: %v", s.Seq, uiview.KeySource, a2ui.LogID(a.Name), err)
		return
	}
	w.act(d, s.Seq, ev, uiview.KeySource, "key")
}

// localAction does the local action name (ui.md §12), from a key of the
// layout or a press on one of its Buttons. first is false for a held
// key's repeat: the actions that open, copy or paste act once for each
// press, and the zoom, the paging and the focus repeat, as before.
//
// It says whether it took the key. While the search is open, the search
// widget has the keys, but for the new window, the zoom and the focus
// (ui.md §12: keys that act inside a widget are the widget's): copy,
// paste, find and the paging do nothing then, and the key goes on to the
// search, as it went before the layout held the keys. pageUp and
// pageDown do nothing on the alternate screen, which has no history, and
// there the key goes on to the program.
func (w *window) localAction(name string, first bool) bool {
	keylogf("local action=%s", name)
	switch name {
	case uilayout.ActNewWindow:
		if first {
			w.openWindow()
		}
		return true
	case uilayout.ActZoomIn:
		w.setZoom(w.zoom.In())
		return true
	case uilayout.ActZoomOut:
		w.setZoom(w.zoom.Out())
		return true
	case uilayout.ActZoomReset:
		w.setZoom(0)
		return true
	case uilayout.ActFocusNext, uilayout.ActFocusPrevious:
		if w.uiDraw.focus.Cycle(name == uilayout.ActFocusPrevious) {
			w.uiDraw.logFocus("main")
			w.w.Invalidate()
		}
		return true
	}
	if w.findOpen() {
		return false
	}
	switch name {
	case uilayout.ActCopy:
		if first {
			// clipboardWork copies after this frame's events, with the
			// frame's context.
			w.linking.copyWant = true
		}
		return true
	case uilayout.ActPaste:
		if first {
			w.pasting.readClipboard = true
		}
		return true
	case uilayout.ActFind:
		return w.openFind()
	case uilayout.ActPageUp, uilayout.ActPageDown:
		return w.page(name == uilayout.ActPageUp)
	}
	return false
}
