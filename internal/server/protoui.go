package server

import (
	"errors"
	"io"
	"sync"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/uisock"
)

// UIConn hands the session a connection to its session socket, with the
// origin that the spawner measured (server.md §2.13, jump.md §11.1).
// proto serves it for as long as it stays open (ui.md §5.1). Past
// MaxUIConns at once, or once the session has ended, it is closed
// unanswered.
func (s *Session) UIConn(c io.ReadWriteCloser, origin ipc.Origin) {
	s.takeUIConn(c, uiListener{kind: origin})
}

// takeUIConn serves c, a connection on the listener l. Slice D's origin
// listeners come in here too, with their id (ui.md §14.2).
func (s *Session) takeUIConn(c io.ReadWriteCloser, l uiListener) {
	s.init()
	select {
	case <-s.done:
		c.Close()
		return
	default:
	}
	if !s.ui.admit(l) {
		s.Log.Info("closing a session-socket connection unanswered: too many are open", "listener", l.id, "limit", MaxUIConns)
		c.Close()
		return
	}
	go s.serveUI(c, l)
}

// uiOwner is one session-socket connection that proto serves: the owner
// of the surfaces it creates (ui.md §5.5).
type uiOwner struct {
	c    io.ReadWriteCloser
	from uiListener
	// hops is the hop chain of each surface it creates (ui.md §8).
	hops hop.Chain
	// wmu keeps each line whole: the reader's error lines and a hand-up's
	// answers both write here, so lines never mix (ui.md §5.1).
	wmu sync.Mutex
	// gone closes when proto stops reading the connection: its EOF, a
	// framing error, or the session's end. A hand-up on it takes that as
	// the command going (jump.md §12.3).
	gone chan struct{}
	// ids maps the owner's surfaceId to the surface's seq; the store's mu
	// guards it (ui.md §4.1, §5.5).
	ids map[string]uint64
}

// Write writes one whole line.
func (u *uiOwner) Write(b []byte) (int, error) {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	return u.c.Write(b)
}

// serveUI reads lines on c until it ends, and answers each that proto
// refuses with an error line (ui.md §5.1, §5.3). A refused message keeps
// the connection open: a long-lived owner must not lose its other
// surfaces for one bad message. A framing error closes it, after an
// error line, because the next line boundary is then not sure. When it
// ends, each surface it owns goes, in one Set (ui.md §5.5).
func (s *Session) serveUI(c io.ReadWriteCloser, l uiListener) {
	u := &uiOwner{c: c, from: l, hops: hopsFor(l, s.Host), gone: make(chan struct{}), ids: map[string]uint64{}}
	var handups sync.WaitGroup
	finished := make(chan struct{})
	defer func() {
		// The reader has stopped, so the command has gone (jump.md
		// §12.3). Close the connection before the wait, so that a
		// hand-up blocked in a write to a peer that does not read ends
		// too. The surfaces go after the hand-ups end.
		close(u.gone)
		c.Close()
		handups.Wait()
		s.ui.close(u)
		close(finished)
	}()
	go func() {
		select {
		case <-s.done:
			c.Close()
		case <-finished:
		}
	}()
	lines := uisock.NewLineReader(c)
	for {
		line, err := lines.Next()
		if err != nil {
			if uisock.Refused(err) {
				// A line over MaxUILine, or a partial line at EOF: a
				// framing error, answered while the socket still takes a
				// line.
				s.refuseUI(u, "", err)
			}
			return
		}
		if !s.uiLine(u, line, &handups) {
			return
		}
	}
}

// uiLine serves one line from u, and says whether proto goes on reading
// the connection. It routes mosey_handup to hand-up (jump.md §12), and
// every other type to a2ui's checks and then the store (ui.md §5.2,
// §5.3). mosey_origin comes with slice D (ui.md §14); until then a2ui
// refuses it as unsupported.
func (s *Session) uiLine(u *uiOwner, line []byte, handups *sync.WaitGroup) bool {
	env, err := uisock.ParseEnvelope(line)
	if err != nil {
		s.refuseUI(u, "", err)
		return !errors.Is(err, uisock.ErrNotJSON)
	}
	if env.Type == handup.TypeHandup {
		if u.from.origin() {
			// The REQUEST's origin knows only user and root, and a
			// container must not pass as the user (ui.md §5.2, G21 (6)).
			s.refuseUI(u, "", errUINotAllowed)
			return true
		}
		req, err := handup.ParseLine(line)
		if err != nil {
			s.refuseUI(u, "", err)
			return true
		}
		s.startHandUp(u, req, handups)
		return true
	}
	m, err := a2ui.CheckJSONLine(line, a2ui.Remote)
	if err != nil {
		id := ""
		var le *a2ui.LineError
		if errors.As(err, &le) {
			id = le.SurfaceID
		}
		s.refuseUI(u, id, err)
		return !errors.Is(err, uisock.ErrNotJSON)
	}
	if err := s.ui.apply(u, m); err != nil {
		s.refuseUI(u, m.SurfaceID, err)
	}
	return true
}

// refuseUI answers a refused line on u with A2UI's error line, which
// names the surface that the message named, or none (ui.md §5.3).
func (s *Session) refuseUI(u *uiOwner, surfaceID string, err error) {
	s.Log.Info("refusing a session-socket line", "listener", u.from.id, "origin", u.from.kind, "err", err)
	code, text := uiErrorFor(err)
	s.answerUI(u, func() ([]byte, error) { return uisock.MarshalError(code, surfaceID, text) })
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
