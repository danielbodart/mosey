//go:build !linux

package galleyask

import (
	"errors"
	"net"
)

// peerUID is unsupported off Linux: galley is a Linux program, so there
// is no galley to check, and moseygui asks its own question.
func peerUID(*net.UnixConn) (int, error) {
	return 0, errors.ErrUnsupported
}
