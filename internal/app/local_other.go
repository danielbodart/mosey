//go:build !unix

package app

// localSessions says that this OS runs no session on this machine: the
// server runs on Linux and macOS only, and the Windows mosey is only a
// client [D: Dan, 2026-12-24: the Windows client, stage 1].
const localSessions = false
