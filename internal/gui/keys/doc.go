// Package keys turns a key press in moseygui's window into the bytes a
// terminal sends to the program: xterm's encoding by default
// (docs/plans/gui-and-platforms.md §3.5). Under a terminal, the terminal
// does this, and the mosey client only reads the bytes. In moseygui the
// window is the terminal, so it must do it itself.
//
// It is pure Go with no GUI types, so it is tested here and not in the
// cgo module (§3.8). The window gives a key as a Key (a named key) or a
// rune (a character key with Ctrl or Alt), with its modifiers. Text with
// no Ctrl or Alt comes from the input method as text, and is sent as it
// is: it does not pass through here.
//
// The encoding is xterm's "PC-style" function keys with modifyCursorKeys
// and modifyFunctionKeys at their defaults: a modified key carries the
// parameter 1 + (Shift 1 | Alt 2 | Ctrl 4), as in CSI 1;5D for Ctrl+Left
// (xterm's ctlseqs, "PC-Style Function Keys"). GNOME Terminal (VTE) sends
// the same. The kitty keyboard protocol comes later, in its own encoder.
package keys
