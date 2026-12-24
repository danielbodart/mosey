// Package driver is moseygui's driver (docs/spec/driver.md): a Unix
// socket, or on Windows a named pipe, that lets a program of the same
// user read what a moseygui window shows and act on it as the user
// does. An agent can drive the
// GUI with it, a person can watch what the agent sees, and the headless
// harness (scripts/gui-smoke.sh) reads the window through it [D: Dan,
// 2026-12-20: a product feature, in the release binary, off by default].
//
// The package is the part with no Gio in it, so that mise run check
// tests and fuzzes it: the request grammar (Parse), the event log and
// the newest screen (Server's Sink side), the socket with its peer check
// (Listen, Serve), the tree's types, and the shell client (Main).
// cmd/moseygui implements Target: it builds the tree from what each
// frame drew, and runs each act through the handler that a real key or
// click reaches, so the driver can do nothing that the user cannot.
//
// moseygui takes a Sink. Off, the one it has by default, does nothing,
// so with the driver off no socket exists and no event is kept. main
// gives it a Server only when MOSEYGUI_DRIVER=1 (internal/gui/guienv).
package driver
