// Command mosey is the one mosey binary: the client, `mosey host`, which
// logs in with the system ssh, starts `mosey --serve` there, and then talks
// to it over UDP, roaming with the network and drawing the screen the
// server sends (or, for localhost, starts `mosey --serve` itself on this
// machine, docs/spec/bootstrap.md §2.2); and the server, `mosey --serve`,
// with its roles.
//
// The binary is one file for both because D7 copies the client's own build
// over as the server, so the copy is always the very file the client runs.
// It is static (D1), with no C, so that the copy runs on any Linux.
//
// The command itself is internal/app, so that a GUI build (moseygui on
// Linux) runs the very same code and draws in a window instead.
package main
