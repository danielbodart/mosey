//go:build !linux || mips || mipsle || mips64 || mips64le

package server

import (
	"errors"

	"github.com/danielbodart/mosey/internal/userenv"
)

// shellResets says that the shell role does not work here. On macOS, Go
// has no raw system call to reset the signals with. The spawner then
// starts the shell directly.
const shellResets = false

func execShell([]string, userenv.Environ) error { return errors.ErrUnsupported }
