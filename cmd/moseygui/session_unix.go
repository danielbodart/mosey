//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// ownSession makes cmd the leader of a new session, as a terminal starts
// its command, so that mosey reads MOSEY_FROM (bootstrap.md §9.2.4). It
// also keeps the new window alive when this one's session ends.
func ownSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
