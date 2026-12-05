//go:build !linux

package main

import (
	"errors"

	"github.com/danielbodart/mosey/internal/gui/guienv"
)

// newNoteSender has no sender outside Linux yet: the notification server
// on the session bus is a Linux desktop's (D22). The mark and the window
// title still show the program status.
func newNoteSender(g guienv.Env) (noteSender, error) {
	return nil, errors.ErrUnsupported
}
