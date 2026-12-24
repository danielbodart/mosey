//go:build unix

package client

import "syscall"

// clearBroadcast clears SO_BROADCAST on the socket fd (listenFor).
func clearBroadcast(fd uintptr) error {
	return syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 0)
}
