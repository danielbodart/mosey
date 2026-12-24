//go:build !windows

package main

import gioapp "gioui.org/app"

// Only Windows has a request for attention: Gio has no urgency hint on
// Wayland or macOS, and the fork patch that would add one is for Dan to
// decide (GO10).
func viewHandle(gioapp.ViewEvent) uintptr { return 0 }

func askAttention(uintptr) {}
