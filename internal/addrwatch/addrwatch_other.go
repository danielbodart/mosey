//go:build !linux

package addrwatch

import "errors"

// Only Linux (Android included) has a watcher. macOS is later work
// (transport.md §7.4); until then the server finds a roam on the
// client's next send.
func open() (source, error) { return nil, errors.ErrUnsupported }
