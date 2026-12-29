package links

import (
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/windows"
)

// Open opens uri in the user's browser, through the shell's handler for
// its scheme (ShellExecuteW with the "open" verb), as a click on a link
// in another Windows program does. It refuses what ShellOpenable
// refuses (G15, gui-and-platforms.md §3.8). uri is the file argument and
// there are no parameters, so no byte of it is a command line of its own.
//
// It returns when the shell has started the handler, which may take a
// moment, so the window calls it on a goroutine of its own. The browser
// gets moseygui's own
// environment; on Windows that holds no MOSEY_FROM that it could use
// (bootstrap.md §9.2.4: the Windows client takes no host from it).
func Open(uri string) error {
	if !ShellOpenable(uri) {
		return errors.New("opening a link: refused")
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return fmt.Errorf("opening a link: %w", err)
	}
	// The shell may run a COM handler for the scheme, so the thread is
	// a COM apartment for the call, as ShellExecute's docs ask. OLE1
	// DDE is off: no handler of today needs it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
		defer windows.CoUninitialize()
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("opening a link: %w", err)
	}
	return nil
}
