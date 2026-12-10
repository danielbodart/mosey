//go:build !linux && !darwin

package server

import (
	"io"
	"os"

	"github.com/danielbodart/mosey/internal/ipc"
)

// forwardedSocket: the server runs on Linux and macOS only (D22, server.md
// §10), so no socket is ever forwarded here.
func forwardedSocket(f *os.File, _ ipc.ForwardKind) io.ReadWriteCloser { return f }
