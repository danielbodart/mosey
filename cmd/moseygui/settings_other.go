//go:build !linux && !windows

package main

import (
	"errors"

	"github.com/danielbodart/mosey/internal/gui/guienv"
)

// watchDesktop does nothing outside Linux and Windows yet: the XDG
// settings portal is a Linux desktop's, and macOS has no source here.
// The window keeps desktop.Default.
func watchDesktop(g guienv.Env, set func(namespace, name string, value any)) error {
	return errors.ErrUnsupported
}
