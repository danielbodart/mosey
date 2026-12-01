package main

import (
	"gioui.org/io/key"
)

// zoomKey takes the font zoom keys (§3.6), as GNOME Console has them:
// Ctrl+plus or Ctrl+= one step larger, Ctrl+minus one step smaller, and
// Ctrl+0 the normal size. Shift may be down, since plus needs it on most
// layouts; the keypad's keys work too. A held key repeats. It is true
// when the window took the key, which then does not go to the program.
//
// The window keeps its size, so the number of columns and rows changes,
// and layout tells the session.
func (w *window) zoomKey(e key.Event) bool {
	if e.Modifiers.WithoutLocks()&^key.ModShift != key.ModCtrl {
		return false
	}
	z := w.zoom
	switch e.Name {
	case "+", "=":
		z = z.In()
	case "-":
		z = z.Out()
	case "0":
		z = 0
	default:
		return false
	}
	if z != w.zoom {
		w.zoom = z
		w.w.Invalidate()
	}
	keylogf("zoom scale=%v", w.zoom.Scale())
	return true
}
