// Package mouse decides where a mouse event in moseygui's window goes, and
// writes the bytes a terminal sends to the program for it
// (docs/spec/terminal.md §4). Under a terminal, the terminal
// does this. In moseygui the window is the terminal, so it must do it
// itself.
//
// Mouse reporting is off until the program asks for it with the modes in
// screen.Modes: Mouse says which events, MouseEncoding says which format.
// While it is off, the mouse selects text. Shift with a click or a drag
// always selects text, also while the program gets the mouse (terminal.md §4). A
// Tracker applies these rules. The press decides, and the drag and the
// release go where the press went. Thus a selection that starts with
// Shift ends as a selection, also if Shift comes up during the drag.
//
// Encode writes xterm's formats, from xterm's "Control Sequences"
// document (ctlseqs), section "Mouse Tracking". It writes only what
// internal/screen can report: the modes 1000, 1002 and 1003 (mode 9 comes
// as 1000), and the default and SGR (1006) encodings. Encodings 1005 and
// 1015 have no screen.MouseEncoding (docs/spec/screen.md §11 item 10). An
// event that the encoding cannot express gives no bytes. It is not
// wrapped or clamped, because a wrong position is worse than none.
//
// Gio gives the wheel as a distance, not as steps (terminal.md §2). Wheel
// turns a distance into whole steps and keeps the remainder for the next
// event. The same Wheel serves the program's wheel buttons and the
// scrollback.
//
// It is pure Go with no Gio types, so the root module's tests and fuzz
// targets cover it (gui-and-platforms.md §3.8).
package mouse
