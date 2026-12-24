package desktop

import (
	"strconv"
	"strings"
)

// Windows has no settings portal. moseygui reads two values of the
// user's HKCU\Control Panel\Desktop key there (settings_windows.go), and
// these functions turn them into the values that Set takes, so that
// tests reach them on any OS and the window keeps one settings model.

// WindowsButtons is the button layout of a Windows window: minimise,
// maximise and close on the right. Windows has no setting for it.
const WindowsButtons = ":minimize,maximize,close"

// Value is one setting, as Set takes it.
type Value struct {
	Key
	V any
}

// FromWindows turns CursorBlinkRate (REG_SZ: the milliseconds between
// two changes of the caret, or -1 for no blink) and CaretTimeout
// (REG_DWORD: the milliseconds after the last key that the caret stops
// blinking) into the values that Set takes. haveTimeout says that
// CaretTimeout was there. GNOME's cursor-blink-time is a whole cycle,
// on and off, so it is twice the rate; its cursor-blink-timeout is in
// seconds, so a part of a second rounds up. A value that does not parse
// gives nothing, and the window keeps what it has.
func FromWindows(blinkRate string, caretTimeout uint32, haveTimeout bool) []Value {
	var out []Value
	// The rate comes from the registry, which any program of the user
	// may write: it is bounded before it is doubled.
	switch n, err := strconv.ParseInt(strings.TrimSpace(blinkRate), 10, 32); {
	case err != nil:
	case n == -1:
		out = append(out, Value{Key{iface, blinks}, false})
	case n > 0:
		out = append(out, Value{Key{iface, blinks}, true}, Value{Key{iface, blinkTime}, 2 * n})
	}
	if haveTimeout {
		out = append(out, Value{Key{iface, timeout}, (int64(caretTimeout) + 999) / 1000})
	}
	return out
}

// ButtonsKey is the button layout's key, for WindowsButtons.
var ButtonsKey = Key{wm, layout}
