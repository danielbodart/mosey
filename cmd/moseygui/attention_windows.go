package main

import (
	"unsafe"

	gioapp "gioui.org/app"
	"golang.org/x/sys/windows"
)

// The request for attention on Windows (terminal.md §1.6, GO10):
// FlashWindowEx on the session window's HWND, which Gio gives in its
// Win32ViewEvent, so it needs no change to the Gio fork. FLASHW_TRAY
// flashes the taskbar button only, not the title bar, which moseygui draws
// itself. FLASHW_TIMERNOFG keeps it until the window comes to the front, as
// the urgency hint of a Linux desktop does.

var flashWindowEx = windows.NewLazySystemDLL("user32.dll").NewProc("FlashWindowEx")

// flashWInfo is FLASHWINFO (winuser.h).
type flashWInfo struct {
	size    uint32
	hwnd    uintptr
	flags   uint32
	count   uint32
	timeout uint32
}

const (
	flashTray    = 0x2 // FLASHW_TRAY
	flashTimerNF = 0xc // FLASHW_TIMERNOFG
)

// viewHandle is the HWND of a Win32ViewEvent, or 0: Gio sends one with no
// HWND when the window goes.
func viewHandle(e gioapp.ViewEvent) uintptr {
	if v, ok := e.(gioapp.Win32ViewEvent); ok {
		return v.HWND
	}
	return 0
}

// askAttention flashes the taskbar button of the window until the user
// brings it to the front. It does nothing with no native window.
func (w *window) askAttention() {
	hwnd := w.view.Load()
	if hwnd == 0 {
		return
	}
	fi := flashWInfo{hwnd: hwnd, flags: flashTray | flashTimerNF}
	fi.size = uint32(unsafe.Sizeof(fi))
	flashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
}
