//go:build !linux

package main

import "errors"

// watchDesktop does nothing outside Linux yet: the XDG settings portal is
// a Linux desktop's. The window keeps desktop.Default.
func watchDesktop(set func(namespace, name string, value any)) error {
	return errors.ErrUnsupported
}
