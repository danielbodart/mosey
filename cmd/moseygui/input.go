package main

import (
	"log"
	"os"
	"strconv"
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

// kittyFlags is MOSEYGUI_KITTY (main.go), a test aid: the window encodes
// keys as if the program had set these kitty flags. The server's
// emulator does not pass a program's flags yet (docs/spec/screen.md §6.1
// and §11 item 8), so without it no program can turn the kitty encoder
// on.
var kittyFlags = func() keys.KittyFlags {
	n, err := strconv.ParseUint(os.Getenv("MOSEYGUI_KITTY"), 10, 8)
	if err != nil {
		return 0
	}
	return keys.KittyFlags(n) & 31
}()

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

// input takes this frame's key events and queues their bytes for the
// session, as a terminal would. It gives every press, repeat and release
// to the key tracker, which encodes them for the program's modes (§3.5).
func (w *window) input(gtx layout.Context, tag *int) {
	gtx.Execute(key.FocusCmd{Tag: tag})
	w.mu.Lock()
	modes := keys.Modes{Kitty: kittyFlags}
	if w.grid != nil {
		modes.AppCursor = w.grid.Modes.AppCursorKeys
		if f := keys.KittyFlags(w.grid.Modes.KittyKeyboard); f != 0 {
			modes.Kitty = f
		}
	}
	w.mu.Unlock()
	// The window takes Super keys only while the program asks for kitty
	// codes: only that encoding carries Super. Otherwise they stay with
	// Gio and the desktop, as before.
	optional := key.ModCtrl | key.ModAlt | key.ModShift
	if modes.Kitty != 0 {
		optional |= key.ModSuper | key.ModCommand
	}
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
		keylogf("%T %+v", ev, ev)
		switch e := ev.(type) {
		case key.EditEvent:
			// Text from the input method: a printable key with no Ctrl
			// or Alt, or composed text. The IME's edit model comes later
			// (§3.5). While the search is open, the text is for it.
			if w.findOpen() {
				w.findText(e.Text)
				continue
			}
			w.toProgram(w.tracker.Text(e.Text, modes))
		case key.Event:
			if w.eatRelease(e) {
				continue
			}
			if w.menuKey(e) {
				w.eat(e)
				continue
			}
			if e.State == key.Press && w.historyKey(e) {
				w.eat(e)
				continue
			}
			if w.copyShortcut(gtx, e) || w.pasteShortcut(e) {
				continue
			}
			b := w.keyBytes(e, modes)
			if modifierKey(e.Name) {
				// Shift must not put the view at the bottom before
				// Shift+Page Up comes.
				w.keys.Push(b)
				continue
			}
			w.toProgram(b)
		}
	}
}

// toProgram queues b for the program. Bytes for the program put the view
// back at the bottom, as in GNOME Terminal, so that the user sees what
// the program does with them (§3.2).
func (w *window) toProgram(b []byte) {
	if len(b) == 0 {
		return
	}
	w.toBottom()
	w.keys.Push(b)
}

// keyBytes is the bytes for a key event, or nil when the input method
// brings the key as text instead. Gio gives no Caps Lock or Num Lock, so
// the encoder never gets the lock modifiers.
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
	pressed := e.State == key.Press
	if k, ok := named[e.Name]; ok {
		return w.tracker.Named(k, m, pressed, modes)
	}
	// A character key: Gio names a letter by its capital, and another
	// key by its character with the Shift state applied. The tracker
	// finds the key's unshifted character.
	r, size := utf8.DecodeRuneInString(string(e.Name))
	if size != len(e.Name) {
		return nil
	}
	return w.tracker.Char(r, m, pressed, modes)
}
