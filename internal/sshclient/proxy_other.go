//go:build !unix

package sshclient

import (
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/danielbodart/mosey/internal/userenv"
)

// startProxy is ErrUnsupported where there is no /bin/sh: Windows
// (ssh.md §7). Android has one, so it uses proxy_unix.go.
func startProxy(string, userenv.Environ, bool, io.Writer) (net.Conn, error) {
	return nil, fmt.Errorf("ProxyCommand does not work on this platform yet: %w", errors.ErrUnsupported)
}
