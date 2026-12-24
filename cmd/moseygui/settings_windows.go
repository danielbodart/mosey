package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/danielbodart/mosey/internal/gui/desktop"
	"github.com/danielbodart/mosey/internal/gui/guienv"
)

// caretKey is where Windows keeps the caret's blink settings for the
// user: CursorBlinkRate, which the Keyboard control panel sets, and
// CaretTimeout.
const caretKey = `Control Panel\Desktop`

// watchDesktop gives the Windows desktop settings to set: the window
// buttons of a Windows window, and the caret's blink rate and timeout
// from the registry (desktop.FromWindows). It then gives each change of
// the caret key, for as long as the process runs. It returns at once,
// and the watch runs on its own goroutine. If the key does not open, the
// window keeps desktop.Default's blink.
func watchDesktop(_ guienv.Env, set func(namespace, name string, value any)) error {
	set(desktop.ButtonsKey.Namespace, desktop.ButtonsKey.Name, desktop.WindowsButtons)
	k, err := registry.OpenKey(registry.CURRENT_USER, caretKey, registry.QUERY_VALUE|registry.NOTIFY)
	if err != nil {
		return fmt.Errorf("opening HKCU\\%s: %w", caretKey, err)
	}
	ev, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		k.Close()
		return fmt.Errorf("watching HKCU\\%s: %w", caretKey, err)
	}
	go func() {
		defer k.Close()
		defer windows.CloseHandle(ev)
		// Windows ends a change watch when the thread that asked for
		// it ends, so the goroutine keeps its thread.
		runtime.LockOSThread()
		for {
			// Watch before the read, so that no change falls between.
			if err := windows.RegNotifyChangeKeyValue(windows.Handle(k), false, windows.REG_NOTIFY_CHANGE_LAST_SET, ev, true); err != nil {
				log.Printf("moseygui: watching HKCU\\%s: %v; a change of the caret's blink shows at the next start", caretKey, err)
				return
			}
			readCaret(k, set)
			if _, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil {
				return
			}
		}
	}()
	return nil
}

// readCaret gives the caret's values in k to set. A value that is not
// there, or not of its type, gives nothing.
func readCaret(k registry.Key, set func(namespace, name string, value any)) {
	rate, _, err := k.GetStringValue("CursorBlinkRate")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		keylogf("desktop settings: CursorBlinkRate: %v", err)
	}
	timeout, _, terr := k.GetIntegerValue("CaretTimeout")
	have := terr == nil && timeout <= 0xffffffff
	for _, v := range desktop.FromWindows(rate, uint32(timeout), have) {
		set(v.Namespace, v.Name, v.V)
	}
}
