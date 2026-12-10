//go:build linux || darwin

package server

import (
	"io"
	"os"
	"sync/atomic"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
)

// forwardedSocket is a socket the spawner passed on, as the jump layer
// uses it (jump.md §6.5): the os.File that ipc made with os.NewFile, never
// net.FileConn or net.FilePacketConn, which call getsockopt, getsockname
// and getpeername, none of which proto's policy has. proto uses only
// read, write and, for a TCP socket's half-close, shutdown.
func forwardedSocket(f *os.File, kind ipc.ForwardKind) io.ReadWriteCloser {
	if kind == ipc.ForwardUDP {
		return &udpSocket{f: f}
	}
	return tcpSocket{f}
}

// tcpSocket is a forwarded TCP socket. Reads and writes are the file's,
// which wait in the runtime's poller.
type tcpSocket struct{ *os.File }

// CloseWrite is the half-close of direct-tcp (jump.md §4.4): the client's
// FIN, once every byte before it is written, is a shutdown(SHUT_WR), so
// the destination reads its EOF and can still answer. The call acts only
// on this fd, so it gives proto no new reach.
func (t tcpSocket) CloseWrite() error {
	raw, err := t.SyscallConn()
	if err != nil {
		return err
	}
	var serr error
	if err := raw.Control(func(fd uintptr) { serr = unix.Shutdown(int(fd), unix.SHUT_WR) }); err != nil {
		return err
	}
	return serr
}

// udpSocket is a forwarded UDP socket, connected to its destination
// (jump.md §4.5).
type udpSocket struct {
	f *os.File
	// closed says Close was called: the raw calls then fail with the
	// poller's own error, which is not os.ErrClosed as the file's are.
	closed atomic.Bool
}

func (u *udpSocket) fail(err error) error {
	if u.closed.Load() {
		return os.ErrClosed
	}
	return err
}

// Read reads one datagram. os.File's own Read would report an empty
// datagram as io.EOF, the end of a file; here it is a datagram of 0
// bytes, which a flow carries as any other.
func (u *udpSocket) Read(p []byte) (int, error) {
	raw, err := u.f.SyscallConn()
	if err != nil {
		return 0, err
	}
	var n int
	var rerr error
	err = raw.Read(func(fd uintptr) bool {
		n, rerr = ignoringEINTR(func() (int, error) { return unix.Read(int(fd), p) })
		return rerr != unix.EAGAIN
	})
	if err != nil {
		return 0, u.fail(err)
	}
	if rerr != nil {
		return 0, os.NewSyscallError("read", rerr)
	}
	return n, nil
}

// Write sends one datagram, at once or not at all: a full socket buffer
// drops it (jump.md §4.5), where the file's Write would wait for room.
func (u *udpSocket) Write(p []byte) (int, error) {
	raw, err := u.f.SyscallConn()
	if err != nil {
		return 0, err
	}
	var n int
	var werr error
	err = raw.Write(func(fd uintptr) bool {
		n, werr = ignoringEINTR(func() (int, error) { return unix.Write(int(fd), p) })
		return true
	})
	if err != nil {
		return 0, u.fail(err)
	}
	if werr != nil {
		return 0, os.NewSyscallError("write", werr)
	}
	return n, nil
}

func (u *udpSocket) Close() error {
	u.closed.Store(true)
	return u.f.Close()
}

// ignoringEINTR calls f again while a signal interrupts it, as the
// runtime's own reads and writes do.
func ignoringEINTR(f func() (int, error)) (int, error) {
	for {
		n, err := f()
		if err != unix.EINTR {
			return n, err
		}
	}
}
