//go:build !unix

package app

import (
	"errors"
	"os"
	"syscall"

	"github.com/danielbodart/mosey/internal/userenv"
)

// The Windows side of platform_unix.go.

// localSessions says that this OS runs no session on this machine: the
// server runs on Linux and macOS only, and the Windows mosey is only a
// client [D: Dan, 2026-12-24: the Windows client, stage 1].
const localSessions = false

// endSignals end the session cleanly, restoring the console. Go gives
// CTRL_CLOSE_EVENT (the window closes), CTRL_LOGOFF_EVENT and
// CTRL_SHUTDOWN_EVENT as SIGTERM, and Windows waits about 5 s for the
// process to end before it kills it (the os/signal package docs,
// "Windows"). os.Interrupt is CTRL_C_EVENT and CTRL_BREAK_EVENT: in raw
// mode the console gives Ctrl-C as a key, so only Ctrl-Break, or Ctrl-C
// before raw mode, ends the session.
var endSignals = []os.Signal{syscall.SIGTERM, os.Interrupt}

// leadsSession is false: Windows has no session leader. So a Windows
// client takes no host from MOSEY_FROM (bootstrap.md §9.2.4), which
// only a unix terminal sets.
func leadsSession() bool { return false }

// closeLocalIfIdle is never called here: -close-if-idle needs a local
// session (parseArgs), and refuseLocal refuses every local session
// before the session starts. main.go still names it, so it exists.
func closeLocalIfIdle(userenv.Dirs, int, [16]byte, [8]byte) error {
	return errors.ErrUnsupported
}
