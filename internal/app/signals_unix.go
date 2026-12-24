//go:build unix

package app

import (
	"os"
	"syscall"
)

// endSignals end the session cleanly, restoring the terminal: SIGTERM,
// and SIGHUP, which a closed terminal window sends.
var endSignals = []os.Signal{syscall.SIGTERM, syscall.SIGHUP}
