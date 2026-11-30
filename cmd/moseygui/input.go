package main

import (
	"log"
	"os"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/keys"
)

// keylog is MOSEYGUI_KEYLOG=1 (main.go).
var keylog = os.Getenv("MOSEYGUI_KEYLOG") == "1"

func keylogf(format string, args ...any) {
	if keylog {
		log.Printf("keylog: "+format, args...)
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
}

// input takes this frame's key events and queues their bytes for the
// session, as a terminal would.
func (w *window) input(gtx layout.Context, tag *int) {
	gtx.Execute(key.FocusCmd{Tag: tag})
	w.mu.Lock()
	modes := keys.Modes{}
	if w.grid != nil {
		modes.AppCursor = w.grid.Modes.AppCursorKeys
	}
	w.mu.Unlock()
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: tag},
			// Name "" is every key that no other filter takes. Tab is
			// named so that Gio does not use it to move the focus.
			key.Filter{Focus: tag, Optional: key.ModCtrl | key.ModAlt | key.ModShift},
			key.Filter{Focus: tag, Name: key.NameTab, Optional: key.ModShift | key.ModCtrl | key.ModAlt},
		)
		if !ok {
			return
		}
		keylogf("%T %+v", ev, ev)
		switch e := ev.(type) {
		case key.EditEvent:
			// Text from the input method: a printable key with no Ctrl
			// or Alt, or composed text. The IME's edit model comes later
			// (§3.5).
			w.keys.Push([]byte(e.Text))
		case key.Event:
			if e.State == key.Press {
				w.keys.Push(keyBytes(e, modes))
			}
		}
	}
}

// keyBytes is the bytes for a key press, or nil when the input method
// brings the key as text instead.
func keyBytes(e key.Event, modes keys.Modes) []byte {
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
	if k, ok := named[e.Name]; ok {
		return keys.Named(k, m, modes)
	}
	// A character key: Gio names a letter by its capital, whatever the
	// Shift state. Another key's name is its unshifted character, so
	// Alt+Shift+1 sends ESC 1, not ESC !. Not confirmed how often that
	// matters; the kitty encoder will carry the shifted key.
	r, size := utf8.DecodeRuneInString(string(e.Name))
	if size != len(e.Name) {
		return nil
	}
	if m&keys.Shift == 0 {
		r = unicode.ToLower(r)
	}
	return keys.Char(r, m)
}
