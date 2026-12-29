// Package keys turns a key press in moseygui's window into the bytes a
// terminal sends to the program: xterm's encoding by default
// (docs/spec/terminal.md §5). Under a terminal, the terminal
// does this, and the mosey client only reads the bytes. In moseygui the
// window is the terminal, so it must do it itself.
//
// It is pure Go with no GUI types, so it is tested here and not in the
// cgo module (gui-and-platforms.md §3.8). The window gives a key as a Key
// (a named key) or a rune (a character key with Ctrl or Alt), with its
// modifiers. Text with no Ctrl or Alt comes from the input method as text,
// and is sent as it is: it does not pass through here.
//
// The encoding is xterm's "PC-style" function keys with modifyCursorKeys
// and modifyFunctionKeys at their defaults: a modified key carries the
// parameter 1 + (Shift 1 | Alt 2 | Ctrl 4), as in CSI 1;5D for Ctrl+Left
// (xterm's ctlseqs, "PC-Style Function Keys"). GNOME Terminal (VTE) sends
// the same.
//
// While the program asks for it, the kitty keyboard protocol replaces
// that encoding (terminal.md §5), so that a program can tell Shift+Enter and
// Ctrl+Enter from Enter. KittyNamed, KittyChar and KittyText follow
// kitty's keyboard-protocol document, for the five progressive-
// enhancement flags. With no flags set, they give the xterm bytes, so the
// window can always call them. They also take the event type, because
// the protocol can report repeat and release events.
//
// One flag changes the rule for text. With ReportAllKeys, a key that
// types text is a key event too: the window sends it through KittyChar
// and does not send the input method's text for it. Text that no key
// gives, such as composed text, goes through KittyText. So the window
// gives Caps Lock and Num Lock in the modifiers: the protocol reports
// them, and Caps Lock sets the case of a letter key's text.
//
// A Tracker sits between the window and the kitty encoder. It keeps the
// state that the toolkit's key events do not carry: which keys are down,
// so that a press of a key that is down is a repeat, and which text a key
// event already sent. The window gives it each key event as it comes.
package keys
