package client

import "syscall"

// clearBroadcast clears SO_BROADCAST on the socket fd (listenFor). Go
// sets it on every IPv4 UDP socket on Windows too (net/sockopt_windows.go).
// Without it, Winsock's sendto refuses a broadcast address with
// WSAEACCES [Microsoft: sendto function, Winsock2].
func clearBroadcast(fd uintptr) error {
	return syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 0)
}
