// Package app is the mosey command: its command line, the client
// (main.go) and the server roles (server.go). cmd/mosey is only its main.
//
// It is a package, not a main, so that every binary that runs mosey runs
// the same code (Dan, 2026-11-30: no duplication between mosey and a mosey
// GUI). cmd/mosey runs it on the terminal it was started in. A GUI build
// gives a Frontend, its window's terminal and painter, and the rest is
// unchanged: the same flags, the same bootstrap, the same session.
package app
