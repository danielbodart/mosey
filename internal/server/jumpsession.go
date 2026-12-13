package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/transport"
)

// JumpIdle is how long a jump session lives with nothing authentic from
// its client (jump.md §5.3) [choice: much longer than a dead spot on a
// train, short enough that the jump session of a client that went away
// does not stay]. A jump connection has no SSP, so the client's
// keepalives every 3 s are what keep it.
const JumpIdle = 5 * time.Minute

// ErrJumpEnded is the end of a session with no terminal, a jump session
// or a sessions session: its client sent END, or nothing authentic came
// for JumpIdle (server.md §2.12, §2.16). proto tells the spawner
// Exit{JumpEnded}.
var ErrJumpEnded = errors.New("server: the jump connection ended")

// JumpSession is what proto runs for a jump session (server.md §2.12,
// jump.md §5): a connection with no terminal, for a client's -J. It has
// no pty, no emu, no SSP and no screen. It serves direct-tcp and
// direct-udp as a terminal session does (server.md §2.14), and nothing
// else. With List set it is a sessions session instead (server.md
// §2.16): it serves the UI channel alone, with the sessions list, and no
// streams. The two kinds share the life of a session with no terminal:
// the credential's wait, JumpIdle, END and the takeover. It is not resumable: a client that connects again with a
// credential of this session takes it over, as D26 says, but no
// launcher mints one, so a new jump connection is a new jump session.
type JumpSession struct {
	Listener *transport.Listener
	// Forward connects one socket to the destination of each direct-tcp
	// and direct-udp stream: in production a Forward to the spawner, which
	// starts the forward role (server.md §2.14).
	Forward jump.Dial
	Log     *slog.Logger
	// Attached, if set, is called when a client confirms a credential,
	// so the spawner stops its backstop (bootstrap.md §4.5).
	Attached func(peer netip.AddrPort, host string, credential [8]byte)
	// Ending, if set, is called once with what Run will return, after the
	// connection is closed: proto tells the spawner here.
	Ending func(err error)
	// List, if set, makes this a sessions session: each connection gets
	// the sessions list on its UI channel, and Forward is not used.
	List *SessionsList

	// idle is JumpIdle, and noClientAfter handshake.CredentialTTL, when
	// zero. Tests shorten them.
	idle          time.Duration
	noClientAfter time.Duration
}

// jumpConn is the client's connection and its streams.
type jumpConn struct {
	conn *transport.Conn
	stop context.CancelFunc
	// gone carries why the connection ended, once: the mux's Run returns
	// the connection's own error (transport.ErrEnded for END).
	gone chan error
	at   time.Time
}

// heard is when the client last sent anything authentic, or when it
// attached if it has sent nothing since.
func (j *jumpConn) heard() time.Time {
	if h := j.conn.LastHeard(); h.After(j.at) {
		return h
	}
	return j.at
}

// Run serves the session until it ends: ErrJumpEnded when the client
// sent END or was silent for JumpIdle, ErrNoClient when no client
// confirmed a credential in time, and otherwise why it stopped.
func (s *JumpSession) Run(ctx context.Context) error {
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	idle := s.idle
	if idle == 0 {
		idle = JumpIdle
	}
	noClientAfter := s.noClientAfter
	if noClientAfter == 0 {
		noClientAfter = handshake.CredentialTTL
	}
	parent := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	conns := make(chan *transport.Conn)
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		if err := acceptInto(ctx, s.Listener, conns); err != nil {
			cancel(err)
		}
	}()

	// Until a client attaches, the session lives as long as its credential
	// could still be confirmed (server.md §2.4).
	noClient := time.NewTimer(noClientAfter)
	defer noClient.Stop()
	attachedOnce := false
	var check <-chan time.Time
	var cur *jumpConn
	var gone <-chan error
	// last is when the client was last heard, kept after its connection
	// failed: a client in a dead spot dials again within JumpIdle.
	var last time.Time
	heard := func() time.Time {
		if cur != nil {
			last = cur.heard()
		}
		return last
	}
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-noClient.C:
			if !attachedOnce {
				cancel(ErrNoClient)
			}
		case <-check:
			if since := time.Since(heard()); since >= idle {
				s.Log.Info("nothing heard from the client; the jump session ends", "for", since.Round(time.Millisecond))
				cancel(fmt.Errorf("%w: idle for %v", ErrJumpEnded, idle))
				continue
			}
			check = time.After(time.Until(heard().Add(idle)))
		case c := <-conns:
			// The listener revoked any other connection as it confirmed
			// this one (D26).
			if cur != nil {
				cur.close()
			}
			cur = s.attach(parent, c)
			gone = cur.gone
			attachedOnce = true
			noClient.Stop()
			check = time.After(time.Until(heard().Add(idle)))
			if s.Attached != nil {
				s.Attached(c.Peer(), c.ClientHost(), c.CredentialID())
			}
		case err := <-gone:
			heard()
			cur.close()
			cur, gone = nil, nil
			switch {
			case errors.Is(err, transport.ErrEnded):
				s.Log.Info("the client ended the jump connection")
				cancel(fmt.Errorf("%w: the client sent END", ErrJumpEnded))
			case errors.Is(err, transport.ErrRevoked):
				// Another connection is in its place, which Accept is
				// about to hand over.
			default:
				// It may dial again: the session waits out JumpIdle.
				s.Log.Info("the jump connection failed", "why", err)
			}
		}
	}
	if cur != nil {
		cur.close()
	}
	err := context.Cause(ctx)
	switch {
	case errors.Is(err, ErrJumpEnded), errors.Is(err, ErrNoClient):
	case parent.Err() != nil:
		err = parent.Err()
	}
	if s.Ending != nil {
		s.Ending(err)
	}
	cancel(nil)
	<-accepted
	return err
}

// attach serves c's streams until it ends or the session does.
func (s *JumpSession) attach(parent context.Context, c *transport.Conn) *jumpConn {
	s.Log.Info("client attached", "peer", c.Peer())
	ctx, stop := context.WithCancel(parent)
	j := &jumpConn{conn: c, stop: stop, gone: make(chan error, 1), at: time.Now()}
	if s.List != nil {
		// The listener admits only a sessions hello, which carries ui
		// alone (transport.md §3.6): no streams, so no forwarding.
		go func() {
			err := s.List.serve(ctx, c)
			if ctx.Err() == nil {
				j.gone <- err
			}
		}()
		return j
	}
	mux, _ := serveStreams(ctx, c, s.Forward, s.Log)
	if mux == nil {
		// The listener admits only a jump hello, which has both direct
		// types (transport.md §3.6): this is a bug, not a client.
		j.gone <- fmt.Errorf("a jump connection with no streams: %v", c.Channels())
		return j
	}
	go func() {
		err := mux.Run(ctx)
		if ctx.Err() == nil {
			j.gone <- err
		}
	}()
	return j
}

// close stops j's streams and closes its connection, which erases its
// keys and ends every flow (jump.md §4.5).
func (j *jumpConn) close() {
	j.stop()
	j.conn.Close()
}
