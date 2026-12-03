//go:build !unix || android

package sshclient

import (
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/danielbodart/mosey/internal/userenv"
)

// startProxy is ErrUnsupported where there is no /bin/sh for the app:
// Android and Windows (ssh.md §7). The wake-on-LAN host needs another way
// there later, for example a magic packet then a direct connection (plan
// §5); this step does not build it.
func startProxy(string, userenv.Environ, bool, io.Writer) (net.Conn, error) {
	return nil, fmt.Errorf("ProxyCommand does not work on this platform yet: %w", errors.ErrUnsupported)
}
