//go:build unix

package terminal

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/screen"
)

// Colors asks the terminal for its colours (bootstrap.md §6.2.1): in raw
// mode, the OSC 10, 11 and 4 queries and a DA1 query after them, then it
// reads until the DA1 answer, MaxColorReplies bytes or ColorWait. Keys the
// user typed meanwhile are kept, and Read gives them first. The mode is
// put back as it was. A colour with no answer is DefaultColor.
func (t *TTY) Colors() screen.Colors {
	t.mu.Lock()
	wasRaw := t.saved != nil
	t.mu.Unlock()
	if !wasRaw {
		if err := t.Raw(); err != nil {
			return screen.Colors{}
		}
		defer t.Restore()
	}
	if _, err := t.out.Write(colorQuery); err != nil {
		return screen.Colors{}
	}
	buf := make([]byte, 0, MaxColorReplies)
	deadline := time.Now().Add(ColorWait)
	for len(buf) < cap(buf) {
		if c, typed, done := parseColorReplies(buf, false); done {
			t.giveBack(typed)
			return c
		}
		wait := time.Until(deadline)
		if wait <= 0 || !t.readable(wait) {
			break
		}
		n, err := t.in.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil {
			break
		}
	}
	c, typed, _ := parseColorReplies(buf, true)
	t.giveBack(typed)
	return c
}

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

var _ Colorer = (*TTY)(nil)
