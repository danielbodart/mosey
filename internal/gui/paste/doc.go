// Package paste turns text from the clipboard, or files dropped on the
// window, into the bytes that moseygui sends to the program
// (docs/plans/gui-and-platforms.md §3.3 and §3.6). Under a terminal, the
// terminal does this. In moseygui the window is the terminal, so it must
// do it itself.
//
// It is pure Go with no GUI types, so the root module's tests and fuzz
// targets cover it (§3.8).
//
// # Bracketed paste
//
// When the program sets mode 2004 (screen.Modes.BracketedPaste), Paste
// puts the text between ESC[200~ and ESC[201~. Then the program knows that
// the text is a paste and not typed keys. The remote program, or a web
// page, can control the text. If the text holds ESC[201~, the program
// sees the paste end there, and the rest of the text runs as typed keys.
// Thus a paste never ends bracketed paste early (§3.3): Paste removes
// every ESC[201~ from the text. It also removes every ESC[200~, so the
// program sees exactly one start and one end. One removal can join two
// halves into a new marker, so Paste removes markers until none is left.
//
// # Newlines
//
// Paste sends each newline (LF, or CR LF) as CR, in both modes. CR is what
// the Enter key sends. xterm and GNOME Terminal (VTE) do the same. GNOME
// Terminal is what moseygui replaces (G10), so moseygui matches it.
//
// # Other control characters
//
// Paste sends all other bytes as they are: tabs, other control
// characters, and bytes that are not UTF-8. GNOME Terminal does the same.
// moseygui does not ask the user to confirm a paste, and it does not
// remove characters that a program can use. The policy is to match other
// terminals and not to be stricter. The one exception is the
// bracketed-paste markers above, because they break the protection that
// the program asked for.
//
// # File drop
//
// QuotePath makes the text for files dropped on the window: each path in
// POSIX shell single quotes, with a space after each path. GNOME Terminal
// does the same, so the user can drop a file after a command and continue
// to type. Single quotes keep every byte as it is. The single quote itself
// cannot occur in single quotes. Thus QuotePath closes the quotes, writes
// a backslash and the quote, and opens the quotes again.
package paste
