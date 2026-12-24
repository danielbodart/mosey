//go:build !windows

package client

import "os"

// openLogFile opens path for append, making it 0600: it may hold
// addresses and hostnames, which are the user's business.
func openLogFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
}

// rotateLogFile moves path to path.1, replacing it. A mosey that still
// appends to either file keeps its own inode.
func rotateLogFile(path string) error {
	return os.Rename(path, path+".1")
}
