package app

import (
	"os"
	"syscall"
)

// endSignals end the session cleanly, restoring the console. Go gives
// CTRL_CLOSE_EVENT (the window closes), CTRL_LOGOFF_EVENT and
// CTRL_SHUTDOWN_EVENT as SIGTERM, and Windows waits about 5 s for the
// process to end before it kills it (the os/signal package docs,
// "Windows"). os.Interrupt is CTRL_C_EVENT and CTRL_BREAK_EVENT: in raw
// mode the console gives Ctrl-C as a key, so only Ctrl-Break, or Ctrl-C
// before raw mode, ends the session.
var endSignals = []os.Signal{syscall.SIGTERM, os.Interrupt}
