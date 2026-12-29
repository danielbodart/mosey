package main

import "github.com/danielbodart/mosey/internal/gui/theme"

// setZoom sets the font zoom (terminal.md §8.1) to z. The local actions zoomIn,
// zoomOut and zoomReset come here (keymap.go). The built-in layouts bind
// them to Ctrl+plus or Ctrl+=, Ctrl+minus and Ctrl+0, as GNOME Console
// has them (ui.md §12); the keypad's keys have the same names. A held key
// repeats. The key log shows each step, also one that changes nothing.
//
// The window keeps its size, so the number of columns and rows changes,
// and layout tells the session.
func (w *window) setZoom(z theme.Zoom) {
	if z != w.zoom {
		w.zoom = z
		w.w.Invalidate()
	}
	keylogf("zoom scale=%v", w.zoom.Scale())
}
