// Package newwindow says how moseygui opens a new window "here" for
// Ctrl+Shift+N, as GNOME Console does with mosey's patch
// (docs/spec/terminal.md §7.1, docs/desktop.md "A new window in
// the same place").
//
// The new window is a new moseygui process with the desktop entry's
// arguments. For a shell on this machine, it starts in the shell's
// directory, and mosey takes that as the implicit directory of the new
// local session (bootstrap.md §9.2.4). For a shell on another host, it
// gets the shell's OSC 7 URI in MOSEY_FROM, exactly as Console gives it.
// mosey then connects to that host and starts in that directory. Thus
// the rules that check the host and the directory stay in one place:
// bootstrap.ParseFrom and the client's §9.2.4 rule.
//
// A nested client's remote mark ranks above the OSC 7 host, as in the
// bar (frame.TerminalFacts): the new window goes to the mark's host, in
// the OSC 7 directory only when the URI names that host or no host
// [D: Dan, 2026-12-28]. Otherwise, when the shell names no host in
// OSC 7, the window uses the client's own remote host. So the bar and
// the new window always agree on the host.
//
// A window whose top session is through a jump host, after a hand-up or
// -J, opens the new window through the same chain, with no MOSEY_FROM
// (jump.md §14.4, G21 (1)): B is the name that A resolves, and from
// here the same name can be another machine.
//
// The package is pure Go with no Gio, so the root module's tests cover
// it (gui-and-platforms.md §3.8). The window starts the process
// (cmd/moseygui/newwindow.go).
package newwindow
