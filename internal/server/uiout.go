package server

import (
	"errors"
	"fmt"
	"io"
	"sync"
)

// MaxOutQueue is the most bytes of lines that wait to go out on one
// session-socket connection [choice, ui.md §5.4, §15: it holds the
// largest action line with sendDataModel, about 6 × (MaxSurface +
// MaxKeyEvent) + 2 × MaxKeyEvent = 229,376 B with the strings that a
// context references (ui.md §6)]. An owner that does not read fills it, and proto then
// closes the connection, so proto holds no unbounded memory for it
// (server.md §6.3). A bound open to discussion, not a hard limit (ui.md
// §15): an agent that hits it stops and tells Dan.
const MaxOutQueue = 256 << 10

var (
	// errOutFull is a line that would take the queue past MaxOutQueue:
	// proto closes the connection (ui.md §5.4).
	errOutFull = errors.New("the connection's out queue is full")
	// errOutClosed is a line for a connection that takes no more: its
	// reader has stopped, or its queue filled, or a write failed.
	errOutClosed = errors.New("the connection takes no more lines")
)

// uiOut is a connection's out queue and the one writer of its lines
// (ui.md §5.1, §5.4). Every line that proto sends on the connection goes
// through it: the error lines, the actions and hand-up's answers. So
// lines never mix, and no sender waits for a peer that does not read: the
// reader serves the next line, and the actions of other owners go on.
type uiOut struct {
	c io.WriteCloser

	mu sync.Mutex
	// lines wait in order; held is the bytes of them and of the line
	// being written, which count against MaxOutQueue until written.
	lines [][]byte
	held  int
	// finishing says the writer writes what waits and then closes the
	// connection; dead says it drops what waits, and the connection is
	// closed.
	finishing, dead bool
	wake            chan struct{}
	// done closes when the writer has stopped and closed the connection.
	done chan struct{}
}

func newUIOut(c io.WriteCloser) *uiOut {
	return &uiOut{c: c, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// send queues one whole line. A line that would take the queue past
// MaxOutQueue closes the connection at once, and its owner's surfaces go
// when its reader stops (ui.md §5.4, §5.5). A connection that takes no
// more drops the line.
//
// send owns line from the call on: it zeroes it once written or dropped
// (ui.md §5.6), so the caller gives a line of its own.
func (q *uiOut) send(line []byte) error {
	q.mu.Lock()
	if q.dead || q.finishing {
		q.mu.Unlock()
		clear(line)
		return errOutClosed
	}
	if held := q.held; held+len(line) > MaxOutQueue {
		q.dead = true
		q.drop()
		q.mu.Unlock()
		clear(line)
		q.c.Close()
		q.poke()
		return fmt.Errorf("%w: %d bytes wait, and a line of %d would pass %d", errOutFull, held, len(line), MaxOutQueue)
	}
	q.lines = append(q.lines, line)
	q.held += len(line)
	q.mu.Unlock()
	q.poke()
	return nil
}

// finish makes the writer write the lines that wait, then close the
// connection; send takes no more. So the error line of a framing error
// still goes out before the close (ui.md §5.3).
func (q *uiOut) finish() {
	q.mu.Lock()
	q.finishing = true
	q.mu.Unlock()
	q.poke()
}

// drop zeroes and lets go of the lines that wait, which may hold an
// obscured TextField's value (ui.md §5.6). q.mu is held.
func (q *uiOut) drop() {
	for _, l := range q.lines {
		clear(l)
	}
	q.lines = nil
}

func (q *uiOut) poke() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// run is the writer: it writes the lines in order until finish and an
// empty queue, a full queue, or a write that fails, and then closes the
// connection. A write fails once the peer goes or proto closes the
// connection at the session's end.
func (q *uiOut) run() {
	defer close(q.done)
	defer q.c.Close()
	for {
		q.mu.Lock()
		if q.dead {
			q.mu.Unlock()
			return
		}
		if len(q.lines) == 0 {
			finishing := q.finishing
			q.mu.Unlock()
			if finishing {
				return
			}
			<-q.wake
			continue
		}
		line := q.lines[0]
		q.lines[0] = nil
		q.lines = q.lines[1:]
		q.mu.Unlock()
		_, err := q.c.Write(line)
		// A line may hold an obscured TextField's value (ui.md §5.6):
		// it is zeroed once written, or once it cannot be.
		clear(line)
		q.mu.Lock()
		q.held -= len(line)
		if err != nil {
			q.dead = true
			q.drop()
		}
		q.mu.Unlock()
		if err != nil {
			return
		}
	}
}
