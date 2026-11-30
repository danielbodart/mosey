package keys

import (
	"io"
	"sync"
)

// Queue holds the bytes of key presses until the session reads them. It
// is the window's side of what a pty is under a terminal.
//
// It never drops a key (G16). Input flow control (docs/spec/ssp.md §10.1)
// stops the client's reads while 64 KiB of input waits on the server.
// Under a terminal the keys then wait in the pty, and other terminals
// queue them too. Typing is human-paced, so the queue stays small.
type Queue struct {
	mu     sync.Mutex
	ready  *sync.Cond
	buf    []byte
	closed bool
}

// NewQueue is an empty, open queue.
func NewQueue() *Queue {
	q := &Queue{}
	q.ready = sync.NewCond(&q.mu)
	return q
}

// Push adds b. After Close it does nothing.
func (q *Queue) Push(b []byte) {
	if len(b) == 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.buf = append(q.buf, b...)
	q.ready.Signal()
}

// Close makes Read return io.EOF once the queue is empty: the window
// closed, which the session takes as a terminal's end (G8).
func (q *Queue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.ready.Broadcast()
}

// Read waits for bytes and gives as many as fit in p.
func (q *Queue) Read(p []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.buf) == 0 && !q.closed {
		q.ready.Wait()
	}
	if len(q.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, q.buf)
	q.buf = q.buf[n:]
	if len(q.buf) == 0 {
		// Give the array back, so a large paste does not stay held.
		q.buf = nil
	}
	return n, nil
}
