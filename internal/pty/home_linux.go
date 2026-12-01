package pty

import (
	"errors"
	"os"
)

// foregroundHome reads /proc/PGID/environ of the foreground group's
// leader: a group's id is its leader's pid. A pty with no foreground
// group has no leader, and so no home.
func foregroundHome(master *os.File) (string, error) {
	pgrp, err := foregroundGroup(master)
	if err != nil {
		return "", err
	}
	if pgrp <= 0 {
		return "", errors.New("the pty has no foreground process group")
	}
	return homeIn("/proc", pgrp)
}
