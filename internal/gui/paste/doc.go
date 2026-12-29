// Package paste turns text from the clipboard, or files dropped on the
// window, into the bytes that moseygui sends to the program
// (docs/spec/terminal.md §3 and §9). Under a terminal, the
// terminal does this. In moseygui the window is the terminal, so it must
// do it itself.
//
// It is pure Go with no GUI types, so the root module's tests and fuzz
// targets cover it (gui-and-platforms.md §3.8).
//
// # Bracketed paste
//
// When the program sets mode 2004 (screen.Modes.BracketedPaste), Paste
// puts the text between ESC[200~ and ESC[201~. Then the program knows that
// the text is a paste and not typed keys. The remote program, or a web
// page, can control the text. If the text holds ESC[201~, the program
// sees the paste end there, and the rest of the text runs as typed keys.
// Thus a paste never ends bracketed paste early (terminal.md §3): Paste removes
// every ESC[201~ from the text. It also removes every ESC[200~, so the
// program sees exactly one start and one end. One removal can join two
// halves into a new marker, so Paste removes markers until none is left.
// It does this in one pass, so a crafted paste takes linear time.
//
// # Newlines
//
// Paste sends each newline (LF, or CR LF) as CR, in both modes. CR is what
// the Enter key sends. xterm and GNOME Terminal (VTE) do the same. GNOME
// Terminal is what moseygui replaces (G10), so moseygui matches it.
//
// # Other control characters
//
// Paste removes every C0 control byte (0x00 to 0x1F) other than tab and
// newline, in both modes. ESC, ^C, NUL and BS are examples. It sends all
// other bytes as they are: DEL, C1 characters, and bytes that are not
// UTF-8. This is xterm's default: its allowPasteControls resource is
// false by default, and then xterm removes all C0 controls from a paste
// except the formatting ones, tab and newline (xterm(1), "Resources").
// The policy is to match other terminals, so moseygui uses xterm's
// documented default. moseygui does not ask the user to confirm a paste.
//
// Paste removes the bracketed-paste markers before the control bytes.
// Thus a marker goes in full, and its "[201~" does not stay as text.
//
// # File drop
//
// QuotePath makes the text for files dropped on the window: each path in
// POSIX shell single quotes, with a space after each path. GNOME Terminal
// does the same, so the user can drop a file after a command and continue
// to type. Single quotes keep every byte as it is. The single quote itself
// cannot occur in single quotes. Thus QuotePath closes the quotes, writes
// a backslash and the quote, and opens the quotes again.
//
// The Gio fork gives a drop as a text/uri-list (RFC 2483). DropPaths
// turns each local file URI into its path. Another URI stays as it is.
package paste
