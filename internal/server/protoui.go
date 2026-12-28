package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/ssp"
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

// UIStats is the attached client's UI endpoint's view of the path, and
// false while no client that carries ui is attached. The latency gate
// reads it at each echo the server makes: an echo made while Fragmented
// is S14's in-flight key (ui.md §3.9).
func (s *Session) UIStats() (ssp.Stats, bool) {
	s.init()
	s.ui.mu.Lock()
	defer s.ui.mu.Unlock()
	if s.ui.ep == nil {
		return ssp.Stats{}, false
	}
	return s.ui.ep.Stats(), true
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
	// out is the connection's out queue and its one writer: the reader's
	// error lines, the actions and a hand-up's answers all go there, so
	// lines never mix (ui.md §5.1, §5.4).
	out *uiOut
	// gone closes when proto stops reading the connection: its EOF, a
	// framing error, or the session's end. A hand-up on it takes that as
	// the command going (jump.md §12.3).
	gone chan struct{}
	// ids maps the owner's surfaceId to the surface's seq; the store's mu
	// guards it (ui.md §4.1, §5.5).
	ids map[string]uint64
}

func newUIOwner(c io.ReadWriteCloser, l uiListener, host string) *uiOwner {
	return &uiOwner{c: c, from: l, hops: hopsFor(l, host), gone: make(chan struct{}), ids: map[string]uint64{}, out: newUIOut(c)}
}

// Write queues one whole line for the connection's writer (ui.md §5.4).
// It queues a copy: an io.Writer keeps no part of b and does not change
// it, and the queue zeroes each line it writes (§5.6).
func (u *uiOwner) Write(b []byte) (int, error) {
	if err := u.out.send(bytes.Clone(b)); err != nil {
		return 0, err
	}
	return len(b), nil
}

// serveUI reads lines on c until it ends, and answers each that proto
// refuses with an error line (ui.md §5.1, §5.3). A refused message keeps
// the connection open: a long-lived owner must not lose its other
// surfaces for one bad message. A framing error closes it, after an
// error line, because the next line boundary is then not sure. When it
// ends, each surface it owns goes, in one Set (ui.md §5.5).
func (s *Session) serveUI(c io.ReadWriteCloser, l uiListener) {
	u := newUIOwner(c, l, s.Host)
	go u.out.run()
	// The capabilities line goes first, before any answer, so an A2UI
	// library can choose a catalog itself (ui.md §5.4, B29 of
	// docs/plans/base-catalog-and-themes.md). The ids come from the
	// catalog table, so the list leaves out what mosey does not take.
	s.answerUI(u, func() ([]byte, error) { return uisock.MarshalCapabilities(a2ui.SupportedCatalogIDs) })
	var handups sync.WaitGroup
	finished := make(chan struct{})
	defer func() {
		// The reader has stopped, so the command has gone (jump.md
		// §12.3). The writer writes what waits, such as a framing error's
		// line, and then closes the connection. No hand-up waits on a
		// write: its answers go to the queue. The surfaces go after the
		// hand-ups end, and the connection counts against MaxUIConns
		// until its writer has stopped, so a peer that does not read
		// holds at most its own slot and MaxOutQueue (ui.md §5.1, §5.4).
		close(u.gone)
		u.out.finish()
		handups.Wait()
		s.ui.drop(u)
		<-u.out.done
		s.ui.release(u)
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

// serveActions reads the UI event stream of ep, the attached client's UI
// endpoint, in stream order, and gives each action to the owner of its
// surface (ui.md §6). It counts each event as consumed at once, so an
// action waits only behind the actions before it: a send never waits for
// an owner, it goes to the owner's queue. An action for a surface or an
// owner that has gone is dropped and logged at debug level (ui.md §5.5).
// A stream that has forgotten events not yet read is a client that
// ignored flow control: nothing is skipped silently (ssp.md §10.1), so
// the attachment ends. It returns when ctx is done.
func (s *Session) serveActions(ctx context.Context, ep *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events], leave func(error)) {
	act := func(a a2ui.ActionEvent) {
		if err := s.ui.action(a, time.Now()); err != nil {
			s.Log.Debug("dropping an action", "name", a.Name, "seq", a.Seq, "err", err)
		}
	}
	var read uint64
	for {
		stream, _ := ep.Remote()
		var err error
		if read, err = readActions(stream, read, act); err != nil {
			leave(err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ep.RemoteChanged():
		}
	}
}

// readActions gives act each action of stream from event read onwards, in
// stream order, and returns the stream's length: the next event to read.
// An ignorable event does nothing (ui.md §6). Events that the stream has
// forgotten before proto read them are an error, and act then sees none
// of the events: nothing is skipped silently (ssp.md §10.1).
func readActions(stream *a2ui.Events, read uint64, act func(a2ui.ActionEvent)) (uint64, error) {
	events := stream.Since(read)
	if first := stream.Len() - uint64(len(events)); first > read {
		return read, fmt.Errorf("the UI event stream forgot events %d to %d before proto read them", read, first)
	}
	for _, ev := range events {
		if ev.Other != 0 {
			// A later release's event that its sender marked as one to
			// ignore: it does nothing (ui.md §6).
			continue
		}
		act(ev.Action)
	}
	// proto consumed them: each marked event is in its owner's out
	// queue, and no SSP state keeps its body (ui.md §5.6). Every clone of
	// the stream shares the bodies, and the strings of each event share
	// its body, so this zeroes them too.
	stream.WipeSecrets(stream.Len())
	return stream.Len(), nil
}
