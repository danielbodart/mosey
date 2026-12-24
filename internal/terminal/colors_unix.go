//go:build unix

package terminal

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// readSome reads the terminal itself.
func (t *TTY) readSome(p []byte) (int, error) { return t.in.Read(p) }

// readable waits up to d for the input side to have bytes, with poll(2)
// on its fd, so a terminal that never answers costs a bounded wait and
// leaves no read pending that would take the user's first key.
func (t *TTY) readable(d time.Duration) bool {
	raw, err := t.in.SyscallConn()
	if err != nil {
		return false
	}
	ready := false
	raw.Control(func(fd uintptr) {
		deadline := time.Now().Add(d)
		for {
			ms := int(time.Until(deadline).Milliseconds())
			if ms <= 0 {
				return
			}
			fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
			n, err := unix.Poll(fds, ms)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			ready = err == nil && n > 0
			return
		}
	})
	return ready
}
