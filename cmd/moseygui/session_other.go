//go:build !unix

package main

import "os/exec"

// ownSession does nothing where there are no sessions. mosey reads no
// MOSEY_FROM there, so a new window opens on this machine.
func ownSession(*exec.Cmd) {}
