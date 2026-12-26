package keys

import (
	"fmt"
	"unicode/utf8"
)

// Logged is what the key log may know about one key event of the window.
// The log is the driver's event log (docs/spec/driver.md §7), which any
// process of the user's uid can read while the driver is on.
type Logged struct {
	// Name is the toolkit's name of the key.
	Name string
	// Named says that the window encodes the key as a named key
	// (Return, an arrow, F1, a modifier), not as a character.
	Named bool
	// Modifiers and State are the toolkit's text for them.
	Modifiers, State string
	// Surface says that a surface has the keyboard focus, not the
	// terminal.
	Surface bool
}

// KeyLine is the key log's line for a key event. With a surface in the
// focus, the line is only the event's type: the key may be one
// character of a password in an obscured TextField (ui.md §5.6). With the
// terminal in the focus, a character key's name is "[char]": what the
// user types into the terminal can be a password too, if the program has
// echo off. The name of a named key stays, so that the log still shows
// where keys stop (GO3) [D: Claude, 2026-12-26].
func KeyLine(k Logged) string {
	if k.Surface {
		return "key.Event"
	}
	name := k.Name
	if !k.Named && utf8.RuneCountInString(name) == 1 {
		name = "[char]"
	}
	return fmt.Sprintf("key.Event {Name:%s Modifiers:%s State:%s}", name, k.Modifiers, k.State)
}

// TextLine is the key log's line for text from the input method. It is
// only the event's type, for a surface and for the terminal alike: the
// text is what the user typed [D: Claude, 2026-12-26].
func TextLine() string { return "key.EditEvent" }
