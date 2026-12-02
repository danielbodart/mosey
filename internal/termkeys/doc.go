// Package termkeys reads the keys that the local terminal sends to the
// terminal client, so that a program in the session gets the kitty key
// codes it asked for (docs/plans/gui-and-platforms.md G17 (2) and (3)).
//
// The server's emulator always says that it supports the kitty keyboard
// protocol, and the screen carries the program's flags in
// Modes.KittyKeyboard (G17). The client then has two cases:
//
//   - The local terminal supports kitty keys (G17 (2)). The renderer sets
//     the program's flags in it, and the terminal itself sends the codes.
//     The client forwards them. Prediction (D12) cannot read kitty codes,
//     so Legacy gives it the text and edit keys of a read in xterm's
//     bytes.
//   - The local terminal does not support them, as GNOME Console and
//     other VTE terminals do not (G17 (3)). A Translator decodes the
//     xterm bytes into key events and encodes them again with
//     internal/gui/keys for the program's flags. Prediction gets the
//     bytes as they came.
//
// The translation cannot add what the xterm bytes lose: Shift+Enter is
// \r, Ctrl+H and Ctrl+Backspace are both BS (taken as Ctrl+H, which the
// program reads it as today), the unshifted key of a character such as !
// is not known, and no key sends a release. G17 accepts that: the program
// gets the form of codes that it asked for. One thing the bytes do tell
// is how they arrive. An Esc at the end of one read is the Esc key, and
// Esc and a key in the same read are Alt with that key: a terminal
// writes Alt+x in one write, and two keys a person types come in two
// reads while the client keeps up (G17). A read that waited for flow
// control can hold Esc and then x; that is the one case it reads wrong.
//
// The decoder takes only what xterm's encoding gives for a key: it
// encodes each key it decodes again with flags 0 and compares the result
// with the bytes it read. Anything else, such as a mouse report, a focus
// event or a sequence it does not know, goes through as it came. So with
// flags 0 the output is always the input, and the fuzz targets check
// that and the agreement with internal/gui/keys.
//
// The input is the user's own keys from the user's own terminal, never
// remote output, so the client still parses no remote escape sequence
// (D9, docs/spec/screen.md §9 item 1).
package termkeys
