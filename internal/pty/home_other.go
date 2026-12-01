//go:build !linux

package pty

import (
	"errors"
	"os"
)

// Outside Linux there is no /proc to read the environment from. macOS
// could read it with sysctl kern.procargs2, as programOf reads argv; that
// is not written yet (D22), so the session sends no home and the client
// falls back to its own.
func foregroundHome(*os.File) (string, error) { return "", errors.ErrUnsupported }
