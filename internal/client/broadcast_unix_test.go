//go:build unix

package client

import "syscall"

// errBroadcastRefused is what a send to a broadcast address without
// SO_BROADCAST fails with: EACCES [POSIX: sendto].
const errBroadcastRefused = syscall.EACCES
