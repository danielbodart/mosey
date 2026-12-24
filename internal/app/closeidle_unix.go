//go:build unix

package app

import (
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/userenv"
)

// closeLocalIfIdle ends the local session sid if its shell is idle
// (-close-if-idle, bootstrap.md §2.2). It is in a file of its own, so
// that the Windows client, which has no local sessions, does not link
// internal/server.
func closeLocalIfIdle(d userenv.Dirs, uid int, sid [16]byte, cred [8]byte) error {
	return server.CloseIfIdle(d, uid, sid, cred)
}
