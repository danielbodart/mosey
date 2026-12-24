//go:build !linux && !darwin && !windows

package client

import (
	"errors"
	"os"
)

// echoOff needs termios, which this platform does not have in the same
// form: there is no terminal passphrase prompt here (ssh.md §4.3.2).
func echoOff(*os.File) (func(), error) { return nil, errors.ErrUnsupported }
