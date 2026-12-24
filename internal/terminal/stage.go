package terminal

import (
	"io"
	"sync"
	"time"
)

// stageLimit bounds the bytes that the Windows record pump keeps for
// Read: client.MaxRead, the most one read of the terminal gives
// (ssp.md §10.1). When the stage is full, the pump reads no more
// records, so the keys wait in the console and the client's flow
// control holds, as it does on Unix, where they wait in the tty
// [derived].
const stageLimit = 16 << 10

// stage is the bytes that the pump decoded and that Read has not taken
// yet, with the end of the input after them. It is not tagged for
// Windows, so its tests run on any platform, in a synctest bubble.
//
// A change wakes the waiters by closing wake and making a new one: a
// channel, not a sync.Cond, so a wait can also have a timeout (readable)
// or a stop.
type stage struct {
	mu     sync.Mutex
	buf    []byte
	limit  int
	err    error // the end of the input, given once buf is empty
	closed bool
	wake   chan struct{}
}

// newStage makes the buffer at its full size once: put never needs more
// (waitRoom), so append never moves the keys to a new array and leaves
// a copy of them in the old one.
func newStage(limit int) *stage {
	return &stage{buf: make([]byte, 0, limit), limit: limit, wake: make(chan struct{})}
}

// changedLocked wakes every waiter. s.mu is held.
func (s *stage) changedLocked() {
	close(s.wake)
	s.wake = make(chan struct{})
}

// waitRoom waits until the stage has room for at least need bytes, and
// says how much room it has. It gives 0 once stop is closed or the
// stage is closed or failed.
func (s *stage) waitRoom(need int, stop <-chan struct{}) int {
	for {
		s.mu.Lock()
		if s.closed || s.err != nil {
			s.mu.Unlock()
			return 0
		}
		if room := s.limit - len(s.buf); room >= need {
			s.mu.Unlock()
			return room
		}
		wake := s.wake
		s.mu.Unlock()
		select {
		case <-wake:
		case <-stop:
			return 0
		}
	}
}

// put adds b. The caller asked waitRoom for the room first.
func (s *stage) put(b []byte) {
	if len(b) == 0 {
		return
	}
	s.mu.Lock()
	s.buf = append(s.buf, b...)
	s.changedLocked()
	s.mu.Unlock()
}

// fail ends the input with err, which Read gives after the bytes that
// are already here. The first end counts.
func (s *stage) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
		s.changedLocked()
	}
	s.mu.Unlock()
}

// close ends the input for good: a pending or later read gives what is
// left, then io.EOF.
func (s *stage) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.changedLocked()
	}
	s.mu.Unlock()
}

// read waits for bytes or the end of the input, and gives what is there,
// at most len(p).
func (s *stage) read(p []byte) (int, error) {
	for {
		s.mu.Lock()
		if len(s.buf) > 0 {
			n := copy(p, s.buf)
			s.buf = s.buf[:copy(s.buf, s.buf[n:])]
			// Keys can be a password typed to the remote: clear the
			// bytes that the move left behind, as the pump clears its own.
			clear(s.buf[len(s.buf):cap(s.buf)])
			s.changedLocked() // room for the pump
			s.mu.Unlock()
			return n, nil
		}
		switch {
		case s.err != nil:
			err := s.err
			s.mu.Unlock()
			return 0, err
		case s.closed:
			s.mu.Unlock()
			return 0, io.EOF
		}
		wake := s.wake
		s.mu.Unlock()
		<-wake
	}
}

// readable waits up to d for bytes or the end of the input, and says
// whether a read would now return at once.
func (s *stage) readable(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		s.mu.Lock()
		ready := len(s.buf) > 0 || s.err != nil || s.closed
		wake := s.wake
		s.mu.Unlock()
		if ready {
			return true
		}
		select {
		case <-wake:
		case <-timer.C:
			return false
		}
	}
}
