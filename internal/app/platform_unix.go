//go:build unix

package app

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/userenv"
)

// The client's parts that differ between Unix and Windows, other than
// the server's roles (server_unix.go). platform_other.go has the
// Windows side. They are in these files so that the Windows client
// does not link internal/server or golang.org/x/sys/unix
// (windows_imports_test.go).

// localSessions says that this OS runs a session on this machine
// (bootstrap.md §2.2): the server runs here too.
const localSessions = true

// endSignals end the session cleanly, restoring the terminal: SIGTERM,
// and SIGHUP, which a closed terminal window sends.
var endSignals = []os.Signal{syscall.SIGTERM, syscall.SIGHUP}

// leadsSession says whether this process leads its session, as a command
// that a terminal starts does. It is process identity, not a host fact,
// so it is asked here.
func leadsSession() bool {
	sid, err := unix.Getsid(0)
	return err == nil && sid == os.Getpid()
}

// closeLocalIfIdle ends the local session sid if its shell is idle
// (-close-if-idle, bootstrap.md §2.2).
func closeLocalIfIdle(d userenv.Dirs, uid int, sid [16]byte, cred [8]byte) error {
	return server.CloseIfIdle(d, uid, sid, cred)
}
