//go:build !unix

package app

import (
	"fmt"
	"os"

	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// runServer refuses every server role: the server runs on Linux and
// macOS only. The Windows mosey is a client of a server on one of them
// [D: Dan, 2026-12-24: the Windows client, stage 1]. Without the roles,
// the Windows binary links none of internal/server, ipc, pty, sandbox,
// install or spawn (windows_imports_test.go).
func runServer(Options, string, startup.Process, []string, userenv.Environ, userenv.Host) {
	fmt.Fprintln(os.Stderr, "mosey --serve: the server runs on Linux and macOS only")
	os.Exit(1)
}
