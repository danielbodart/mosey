//go:build linux || darwin

package server

import (
	"errors"
	"os"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
)

// uiPeers are the uids whose processes may use the session socket: this
// user's and root's, each an origin of its own (uiOrigin). The uid is the
// kernel's own, as in samePeer.
func uiPeers() []int { return []int{os.Getuid(), 0} }

// listenUI listens on dir/ui.sock (server.md §2.13).
func listenUI(dir string) (*peerListener, error) {
	return listenPeers(dir, uiName, "session", uiBacklog, uiPeers())
}

// uiConn is one accepted session-socket connection and its origin.
type uiConn struct {
	f      *os.File
	origin ipc.Origin
}

// serveUI accepts on the session socket until it closes, and passes each
// connection, with its origin, to the supervision loop for proto. A
// connection of another uid was closed unanswered by Accept (jump.md
// §11.1). Only a closed socket ends it.
func (s *spawner) serveUI() {
	self := os.Getuid()
	for {
		f, uid, err := s.ui.AcceptPeer()
		switch {
		case errors.Is(err, os.ErrClosed):
			return
		case errors.Is(err, errForeignPeer):
			s.log.Warn("refused a session-socket connection", "err", err)
			continue
		case err != nil:
			s.log.Warn("accepting on the session socket; trying again", "err", err)
			time.Sleep(acceptBackoff)
			continue
		}
		origin, ok := uiOrigin(uid, self)
		if !ok {
			// Accept admits only uiPeers, which uiOrigin maps; this is
			// the second lock on the same door.
			f.Close()
			continue
		}
		select {
		case s.uiConns <- uiConn{f, origin}:
		case <-s.uiDone:
			f.Close()
			return
		}
	}
}

// passUIConn hands proto a session-socket connection; proto serves it or
// closes it. The spawner keeps its copy until proto's Received for it
// (passed.go, server.md §2.13).
func (s *spawner) passUIConn(c uiConn) {
	m := ipc.UIConn{Origin: c.origin, Conn: c.f}
	if err := s.ctl.Send(m); err != nil {
		c.f.Close()
		s.log.Warn("handing proto a session-socket connection", "err", err)
		return
	}
	s.passed.hold(m, c.f)
}
