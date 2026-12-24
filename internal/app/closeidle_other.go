//go:build !unix

package app

import (
	"errors"

	"github.com/danielbodart/mosey/internal/userenv"
)

// closeLocalIfIdle has no local session to end off unix: refuseLocal stops a
// local session before it starts.
func closeLocalIfIdle(userenv.Dirs, int, [16]byte, [8]byte) error {
	return errors.ErrUnsupported
}
