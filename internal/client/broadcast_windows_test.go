package client

import "syscall"

// errBroadcastRefused is what a send to a broadcast address without
// SO_BROADCAST fails with: WSAEACCES [Microsoft: sendto function,
// Winsock2; M: Windows 11 26300, 2026-12-24].
const errBroadcastRefused = syscall.WSAEACCES
