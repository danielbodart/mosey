//go:build !unix && !windows

package driver

import (
	"errors"
	"fmt"
	"net"

	"github.com/danielbodart/mosey/internal/userenv"
)

// Listen has no driver to give where there is neither a Unix socket
// with a peer uid nor a Windows named pipe (driver.md §3).
func Listen(userenv.Dirs, int) (*Server, error) {
	return nil, fmt.Errorf("starting the driver: %w", errors.ErrUnsupported)
}

// SocketPath names no socket here.
func SocketPath(userenv.Dirs, int) string { return "" }

func sockets(userenv.Dirs) (paths, pids []string) { return nil, nil }

func dialPath(string) (net.Conn, error) {
	return nil, fmt.Errorf("connecting to the driver: %w", errors.ErrUnsupported)
}

// samePeer is never so where there are no peer credentials.
func samePeer(net.Conn) bool { return false }

// alive is never so here: the client finds no driver.
func alive(int) bool { return false }
