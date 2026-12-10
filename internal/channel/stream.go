package channel

import (
	"errors"
	"io"
	"net/netip"
	"os"
	"time"
)

type state uint8

const (
	// stateOpening: this side sent OPEN and waits for the answer.
	stateOpening state = iota
	// stateAccepting: the peer sent OPEN and the owner is deciding.
	stateAccepting
	stateOpen
	// stateDone: both directions ended; the stream lingers (agent.md §5.6).
	stateDone
	// stateFailed: reset by either side, or its mux stopped.
	stateFailed
)

// Stream is one reliable byte stream (agent.md §5). Read and Write may be
// called from different goroutines, each from one at a time; Close and
// CloseWrite from any.
type Stream struct {
	m     *Mux
	id    uint32
	typ   uint8
	state state
	// host and port are a direct-tcp or direct-udp stream's destination,
	// and reached the address its ACCEPT said it was reached on (jump.md
	// §4.2, §4.3).
	host    string
	port    uint16
	reached netip.Addr
	err     error

	opened   chan struct{}
	readable chan struct{}
	writable chan struct{}

	// The sending half: sbuf holds the bytes from sUna, the oldest not
	// acknowledged, to the end of what was written. sNxt is the next to
	// send (it goes back to sUna on a timeout), sMax the highest ever sent.
	sbuf             []byte
	sUna, sNxt, sMax uint64
	peerLimit        uint64
	finQueued        bool
	finSent          bool
	finAcked         bool
	rtoAt            time.Time
	openBy           time.Time
	// One RTT measurement at a time, on bytes sent once (Karn).
	timing  bool
	timeEnd uint64
	timeAt  time.Time

	// The receiving half: rbuf holds bytes received and not yet read,
	// rNext the next expected, and rFinAt the end once the FIN is in.
	rbuf       []byte
	rNext      uint64
	rFin       bool
	rFinAt     uint64
	eofRead    bool
	advertised uint32

	lingerUntil time.Time

	// readBy and writeBy are the deadlines of Read and Write, zero for
	// none, as a net.Conn has them: the jump host's direct-tcp stream is
	// the SSH connection to B, and ConnectTimeout is a deadline on it
	// (jump.md §7.1, ssh.md §4.1).
	readBy, writeBy time.Time
}

// ID is the stream's id; Type the channel type it was opened with.
func (s *Stream) ID() uint32  { return s.id }
func (s *Stream) Type() uint8 { return s.typ }

// Host and Port are the destination of a direct-tcp or direct-udp stream
// (jump.md §4.2); Reached is the address its ACCEPT said the destination
// was reached on (§4.3), which the client sends B's UDP to (§7.2).
func (s *Stream) Host() string        { return s.host }
func (s *Stream) Port() uint16        { return s.port }
func (s *Stream) Reached() netip.Addr { return s.reached }

func (s *Stream) end() uint64 { return s.sUna + uint64(len(s.sbuf)) }

// outstanding says whether anything sent is waiting for an ACK.
func (s *Stream) outstanding() bool {
	return s.sNxt > s.sUna || s.finSent && !s.finAcked
}

func (s *Stream) window() uint32 { return uint32(RecvBuffer - len(s.rbuf)) }

func (s *Stream) signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (s *Stream) wakeAll() {
	s.signal(s.readable)
	s.signal(s.writable)
}

// wait waits for a signal on c, or until by when it is not zero. It
// returns false once by has passed. The caller does not hold the lock.
func wait(c <-chan struct{}, by time.Time) bool {
	if by.IsZero() {
		<-c
		return true
	}
	d := time.Until(by)
	if d <= 0 {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-c:
		return true
	case <-t.C:
		return false
	}
}

// SetReadDeadline makes a Read that waits past t return
// os.ErrDeadlineExceeded, as on a net.Conn; the zero t is no deadline. A
// later t lets reads go on. It wakes a Read that is waiting, so the new
// deadline counts at once.
func (s *Stream) SetReadDeadline(t time.Time) error {
	s.m.mu.Lock()
	s.readBy = t
	s.m.mu.Unlock()
	s.signal(s.readable)
	return nil
}

// SetWriteDeadline is SetReadDeadline for Write, which waits while the
// stream's SendBuffer is full. A Write that times out has queued only
// the bytes it reports.
func (s *Stream) SetWriteDeadline(t time.Time) error {
	s.m.mu.Lock()
	s.writeBy = t
	s.m.mu.Unlock()
	s.signal(s.writable)
	return nil
}

// fail ends the stream with err and wakes everything waiting on it. The
// caller holds the mux's lock.
func (s *Stream) fail(err error) {
	if s.state == stateFailed {
		return
	}
	wasOpening := s.state == stateOpening || s.state == stateAccepting
	s.state, s.err = stateFailed, err
	s.sbuf = nil
	if wasOpening {
		close(s.opened)
	}
	s.wakeAll()
}

// Read reads what the peer sent. It returns io.EOF once the peer's FIN
// has been read, and the stream's error once it was reset or its mux
// stopped.
func (s *Stream) Read(p []byte) (int, error) {
	m := s.m
	for {
		m.mu.Lock()
		if len(s.rbuf) > 0 {
			n := copy(p, s.rbuf)
			s.rbuf = s.rbuf[n:]
			if len(s.rbuf) == 0 {
				s.rbuf = nil
			}
			// A window update once a good part of the buffer is free, or
			// a shut window opens (agent.md §5.4).
			w := s.window()
			if s.state == stateOpen && (w >= s.advertised+RecvBuffer/2 || s.advertised < uint32(m.maxData) && w >= uint32(m.maxData)) {
				m.ack(s)
			}
			m.mu.Unlock()
			m.poke()
			return n, nil
		}
		switch {
		case s.state == stateFailed:
			err := s.err
			m.mu.Unlock()
			return 0, err
		case s.rFin && s.rNext == s.rFinAt:
			if !s.eofRead {
				s.eofRead = true
				m.maybeDone(s, time.Now())
			}
			m.mu.Unlock()
			m.poke()
			return 0, io.EOF
		case s.state == stateDone:
			m.mu.Unlock()
			return 0, io.EOF
		}
		by := s.readBy
		m.mu.Unlock()
		if !wait(s.readable, by) {
			return 0, os.ErrDeadlineExceeded
		}
	}
}

// ErrWriteClosed is Write's error after CloseWrite.
var ErrWriteClosed = errors.New("channel: write after CloseWrite")

// ErrNoBytes is Write's error on a direct-udp stream, which carries no
// bytes: its datagrams go in DATAGRAM frames (jump.md §4.5).
var ErrNoBytes = errors.New("channel: a direct-udp stream carries no bytes")

// Write queues p to send, waiting while the stream's SendBuffer is full:
// the back-pressure into whatever feeds it.
func (s *Stream) Write(p []byte) (int, error) {
	m := s.m
	if s.typ == TypeDirectUDP && len(p) > 0 {
		return 0, ErrNoBytes
	}
	written := 0
	for written < len(p) {
		m.mu.Lock()
		switch {
		case s.state == stateFailed:
			err := s.err
			m.mu.Unlock()
			return written, err
		case s.finQueued || s.state == stateDone:
			m.mu.Unlock()
			return written, ErrWriteClosed
		}
		room := SendBuffer - len(s.sbuf)
		if room == 0 {
			by := s.writeBy
			m.mu.Unlock()
			if !wait(s.writable, by) {
				return written, os.ErrDeadlineExceeded
			}
			continue
		}
		n := min(room, len(p)-written)
		s.sbuf = append(s.sbuf, p[written:written+n]...)
		written += n
		m.flush(s, time.Now())
		m.mu.Unlock()
		m.poke()
	}
	return written, nil
}

// CloseWrite ends this side's direction: the peer reads EOF after what was
// written.
func (s *Stream) CloseWrite() error {
	m := s.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.state == stateFailed {
		return s.err
	}
	if !s.finQueued {
		s.finQueued = true
		m.flush(s, time.Now())
		m.poke()
	}
	return nil
}

// Close ends the stream. After CloseWrite and a read to EOF it lets the
// stream finish by itself (its FIN may still need resending); otherwise it
// resets it (agent.md §5.6).
func (s *Stream) Close() error {
	m := s.m
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case s.state == stateFailed || s.state == stateDone:
		return nil
	case s.finQueued && s.eofRead:
		return nil
	}
	if !m.stopped {
		m.reset(s, ReasonAborted)
		m.poke()
	}
	return nil
}

// Reset ends the stream with a RESET of why, unless it has already ended:
// for an owner that finds the peer broke the protocol of the stream's
// type, which is RESET protocol (jump.md §13), where Close would say
// aborted.
func (s *Stream) Reset(why Reason) error {
	m := s.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.state == stateFailed || s.state == stateDone || m.stopped {
		return nil
	}
	m.reset(s, why)
	m.poke()
	return nil
}
