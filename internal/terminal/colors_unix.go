//go:build unix

package terminal

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/screen"
)

// Colors asks the terminal for its colours (bootstrap.md §6.2.1): in raw
// mode, the OSC 10, 11 and 4 queries, the kitty keyboard query, the
// program-status probe and a DA1 query after them, then it reads until
// the DA1 answer, MaxColorReplies bytes or ColorWait. Keys the user
// typed meanwhile are kept, and Read gives them first. The mode is put
// back as it was. A colour with no answer is DefaultColor. The terminal
// is asked once; later calls, KittyKeys and ProgramStatus give the same
// answers.
func (t *TTY) Colors() screen.Colors {
	t.probe()
	return t.colors
}

// KittyKeys says whether the terminal answered the kitty keyboard query
// that Colors sends (G17). It asks the terminal if Colors has not.
func (t *TTY) KittyKeys() bool {
	t.probe()
	return t.found.kitty
}

// ProgramStatus says whether the terminal answered the program-status
// probe that Colors sends (docs/spec/screen.md §4.11). It asks the
// terminal if Colors has not.
func (t *TTY) ProgramStatus() bool {
	t.probe()
	return t.found.status
}

// probe sends the query once, and keeps the answers.
func (t *TTY) probe() {
	t.probed.Do(func() { t.colors, t.found = t.ask() })
}

func (t *TTY) ask() (screen.Colors, features) {
	t.mu.Lock()
	wasRaw := t.saved != nil
	t.mu.Unlock()
	if !wasRaw {
		if err := t.Raw(); err != nil {
			return screen.Colors{}, features{}
		}
		defer t.Restore()
	}
	if _, err := t.out.Write(colorQuery); err != nil {
		return screen.Colors{}, features{}
	}
	buf := make([]byte, 0, MaxColorReplies)
	deadline := time.Now().Add(ColorWait)
	for len(buf) < cap(buf) {
		if c, f, typed, done := parseColorReplies(buf, false); done {
			t.giveBack(typed)
			return c, f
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
	c, f, typed, _ := parseColorReplies(buf, true)
	t.giveBack(typed)
	return c, f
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

var (
	_ Colorer      = (*TTY)(nil)
	_ KittyProber  = (*TTY)(nil)
	_ StatusProber = (*TTY)(nil)
)
