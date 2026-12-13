// Package clipwrite decides which of a program's clipboard writes (OSC
// 52, docs/spec/screen.md §4.4) moseygui puts in the system clipboard.
//
// Under a terminal, the mosey client passes each write on to the
// terminal (internal/render). In moseygui the window is the terminal, so
// it writes the clipboard itself: the emulator takes the writes, and a
// full client handles what the emulator offers [D: Dan, 2026-12-13]. It
// keeps the terminal client's rules (screen.md §8.4, D27):
//
//   - The grid's Clipboard.Seq rises with each write. Only a rise writes,
//     so a frame that repeats the grid writes nothing again.
//   - The first grid only records the count: an attach never replays an
//     old write.
//   - Data over MaxClipboard is not written. The grid check already
//     refuses it, so this is a second wall.
//   - A session under the top of the window's stack writes nothing, but
//     its count goes on, so its write does not come later, as under a
//     terminal (internal/client's stack).
//
// Reads are not here: the emulator never passes them on [D27], and
// moseygui never reads the clipboard for the server.
//
// The data may be any bytes (§4.4). The system clipboard takes it as
// UTF-8 text, so bytes that are not UTF-8 become U+FFFD [D]. An empty
// write is allowed and empties the clipboard.
//
// It is pure Go with no Gio, so that `mise run check` tests it
// (docs/plans/gui-and-platforms.md §3.8).
package clipwrite
