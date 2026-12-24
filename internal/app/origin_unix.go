//go:build unix

package app

import (
	"os"

	"golang.org/x/sys/unix"
)

// leadsSession says whether this process leads its session, as a command
// that a terminal starts does. It is process identity, not a host fact,
// so it is asked here.
func leadsSession() bool {
	sid, err := unix.Getsid(0)
	return err == nil && sid == os.Getpid()
}
