//go:build !unix

package driver

import (
	"errors"
	"fmt"
	"net"

	"github.com/danielbodart/mosey/internal/userenv"
)

// Listen has no driver to give off Unix yet. The driver's trust rule is
// the kernel's peer uid on a Unix socket (driver.md §2). Windows gives
// a Unix socket no peer credentials, so a socket there would let any
// local process in [D: Claude, 2026-12-24: a named pipe with a
// security descriptor of this user's alone is the Windows form, when
// someone needs the driver there].
func Listen(userenv.Dirs, int) (*Server, error) {
	return nil, fmt.Errorf("starting the driver: %w", errors.ErrUnsupported)
}

// samePeer is never so where there are no peer credentials.
func samePeer(*net.UnixConn) bool { return false }

// alive is never so off Unix: the client finds no driver there.
func alive(int) bool { return false }
