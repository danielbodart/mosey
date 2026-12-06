package addrwatch

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// groups are the rtnetlink multicast groups the socket joins: IPv4 and
// IPv6 addresses, and IPv4 and IPv6 routes, of which changed keeps only
// the default ones (transport.md §7.4).
const groups = unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_IPV6_IFADDR | unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE

// netlinkSource is a route socket in the runtime's poller, so that Close
// wakes a blocked Read.
type netlinkSource struct {
	f  *os.File
	rc syscall.RawConn
}

// open is also Android's, where an app may not bind a route socket
// (Android 11 and later): Watch then fails, and the client goes on
// without it (transport.md §7.4).
func open() (source, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("socket: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: groups}); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("bind: %w", err)
	}
	// A non-blocking descriptor goes into the runtime's poller.
	f := os.NewFile(uintptr(fd), "netlink-route")
	rc, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &netlinkSource{f: f, rc: rc}, nil
}

func (s *netlinkSource) Read(b []byte) (int, bool, error) {
	var (
		n    int
		from unix.Sockaddr
		rerr error
	)
	err := s.rc.Read(func(fd uintptr) bool {
		n, from, rerr = unix.Recvfrom(int(fd), b, 0)
		return !errors.Is(rerr, unix.EAGAIN)
	})
	switch {
	case err != nil:
		return 0, false, err
	case errors.Is(rerr, unix.ENOBUFS):
		// The socket's buffer overflowed: the kernel dropped what it had
		// for it, and the socket goes on.
		return 0, true, errMissed
	case errors.Is(rerr, unix.EINTR):
		return 0, false, nil
	case rerr != nil:
		return 0, false, rerr
	}
	// Port id 0 is the kernel (RFC 3549 §2.3.2). Any other sender is a
	// process on this machine, which does not speak for the network.
	nl, ok := from.(*unix.SockaddrNetlink)
	return max(n, 0), ok && nl.Pid == 0, nil
}

func (s *netlinkSource) Close() error { return s.f.Close() }
