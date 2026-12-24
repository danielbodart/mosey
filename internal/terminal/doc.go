// Package terminal is the client's own terminal: raw mode, its size and
// changes to it, and keystrokes in. While a session runs, the client
// writes to it only through package render.
//
// Raw mode is a separate step from opening, because the terminal must stay
// cooked until the handshake is done (bootstrap.md §4.3): ssh may still
// need it for a password prompt, which reads a line from /dev/tty, and in
// raw mode Enter sends CR and the prompt never ends.
//
// Once, before the bootstrap, the client asks the terminal for its colours
// (Colorer, bootstrap.md §6.2.1). That is the one place the client reads
// escape sequences, and they are the answers of the user's own terminal,
// never the server's output (D9).
//
// On Unix, the TTY reads the tty's bytes, and SIGWINCH and SIGCONT say
// the size may have changed (tty_unix.go). Windows has no SIGWINCH: the
// console puts a size change in its input queue as a record, mixed with
// the keys (docs/plans/gui-and-platforms.md §6.1). So on Windows the TTY
// reads records (tty_windows.go) [D: Dan, 2026-12-24]. While the
// terminal is raw, one goroutine, the pump (pump.go), waits for records,
// decodes them with winconsole, and puts the keys in a bounded stage
// (stage.go), where Read takes them. A size record signals Resized if
// the size really changed. The pump and the stage have no build tag, so
// their tests run on any platform, in a synctest bubble.
//
// The pump starts in Raw, not in Open: before raw mode, a passphrase
// prompt reads the console itself, and a pump would take its keys.
package terminal
