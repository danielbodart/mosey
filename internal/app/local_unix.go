//go:build unix

package app

// localSessions says that this OS runs a session on this machine
// (bootstrap.md §2.2): the server runs here too.
const localSessions = true
