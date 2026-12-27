//go:build !windows

package main

import (
	gioapp "gioui.org/app"
	"gioui.org/io/system"
)

// On Wayland the request for attention is Gio's
// system.ActionRequestAttention, from the fork (G14 (14), GO10): the
// window asks for its own activation with an xdg-activation token that
// has no input serial. So the compositor does not give it the focus,
// but marks it as one that wants attention: sway marks it urgent, and
// GNOME shows its own "is ready" message. Gio does nothing with the
// action on macOS. Only Windows uses the native handle.
func viewHandle(gioapp.ViewEvent) uintptr { return 0 }

// askAttention asks the desktop to draw the user's attention to the
// window. Only the event loop calls it.
func (w *window) askAttention() {
	w.w.Perform(system.ActionRequestAttention)
}
