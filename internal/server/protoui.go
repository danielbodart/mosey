package server

import (
	"errors"
	"io"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
)

// MaxUIConns is how many session-socket connections proto serves at once
// (jump.md §11.1, §17) [choice: as MaxAttachConns]. It closes any more
// at once: each holds a goroutine and an fd while its command waits.
const MaxUIConns = 4

// UIConn hands the session a connection to its session socket, with the
// origin that the spawner measured (server.md §2.13, jump.md §11.1).
// proto reads one request line on it and answers (jump.md §12.2). Past
// MaxUIConns at once, or once the session has ended, it is closed
// unanswered.
func (s *Session) UIConn(c io.ReadWriteCloser, origin ipc.Origin) {
	s.init()
	select {
	case <-s.done:
		c.Close()
		return
	default:
	}
	select {
	case s.uiSlots <- struct{}{}:
	default:
		s.Log.Info("closing a session-socket connection unanswered: too many are open", "limit", MaxUIConns)
		c.Close()
		return
	}
	go func() {
		defer func() { <-s.uiSlots }()
		s.serveUI(c, origin)
	}()
}

// serveUI reads one line on c and answers it, then closes c. A line that
// is refused is answered with A2UI's error (jump.md §11.2). A request is
// answered by §12.2's checks; c also closes when the session ends, which
// ends the command's wait.
func (s *Session) serveUI(c io.ReadWriteCloser, origin ipc.Origin) {
	finished := make(chan struct{})
	defer close(finished)
	defer c.Close()
	go func() {
		select {
		case <-s.done:
			c.Close()
		case <-finished:
		}
	}()
	line, err := handup.NewLineReader(c).Next()
	var req handup.Request
	if err == nil {
		req, err = handup.ParseRequest(line)
	}
	switch {
	case err == nil:
		reason := s.handupNests()
		s.Log.Info("a hand-up request nests", "origin", origin, "destination", req.Destination, "reason", reason)
		s.answerUI(c, func() ([]byte, error) { return handup.MarshalNest(reason) })
	case isLineError(err):
		s.Log.Info("refusing a session-socket line", "origin", origin, "err", err)
		s.answerUI(c, func() ([]byte, error) { return handup.MarshalError(handup.ErrorMessage(err)) })
	default:
		// The command went, or the connection broke: nobody to answer.
	}
}

// isLineError says whether err is the line reader's or the parser's
// refusal of a line, which is answered, rather than the connection's own.
func isLineError(err error) bool {
	return errors.Is(err, handup.ErrInvalid) || errors.Is(err, handup.ErrUnsupported) || errors.Is(err, handup.ErrTooLong)
}

// answerUI writes one answer line on c.
func (s *Session) answerUI(c io.Writer, line func() ([]byte, error)) {
	b, err := line()
	if err == nil {
		_, err = c.Write(b)
	}
	if err != nil {
		s.Log.Info("answering on the session socket", "err", err)
	}
}

// handupNests is the reason that a hand-up request nests, by the checks
// of jump.md §12.2 in order: no client is attached, or the attached one
// did not negotiate handup, direct-tcp and direct-udp. This server does
// not offer handup yet (offeredChannels), so no attached connection
// carries it: the relay of §12.2's last step comes with the handup
// channel (§13), and until then every request with a client nests as
// old-client.
func (s *Session) handupNests() string {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return handup.ReasonNoClient
	}
	return handup.ReasonOldClient
}
