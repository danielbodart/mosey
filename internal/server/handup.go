package server

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/transport"
)

// startHandUp runs proto's own checks on one valid request from the
// command on u (jump.md §12.2). When they say nest, it answers at once,
// on the reader's goroutine. Otherwise it starts handUp on a goroutine of
// its own. So at most MaxHandups goroutines run hand-ups in the session,
// however many requests a connection sends, and §12.2 step 3 stays the
// only hand-up limit (ui.md §5.1).
func (s *Session) startHandUp(u *uiOwner, req handup.Request, handups *sync.WaitGroup) {
	origin := u.from.kind
	reason, mux := s.admitHandup()
	if reason != "" {
		s.Log.Info("a hand-up request nests", "origin", origin, "destination", req.Destination, "reason", reason)
		s.answerUI(u, func() ([]byte, error) { return handup.MarshalNest(reason) })
		return
	}
	handups.Add(1)
	go func() {
		defer handups.Done()
		defer s.releaseHandup()
		if !s.handUp(u, req, origin, mux) {
			// A hand-up that ended with no answer closes its connection:
			// so the command nests, reason socket (jump.md §12.1). The
			// lines before it still go out first.
			u.out.finish()
		}
	}()
}

// handUp serves one admitted request from the command on u: it asks the
// attached client on a handup stream of mux, relays the client's answers
// to the command as lines, and keeps the hand-up through a reconnect,
// until the command has its last line, goes, or the session ends
// (jump.md §12.3). It says whether the command got an answer: one that
// did not must see its connection close, so that it nests, reason socket
// (§12.1).
func (s *Session) handUp(u *uiOwner, req handup.Request, origin ipc.Origin, mux *channel.Mux) bool {
	id, err := handup.NewID()
	var ask handup.Message
	if err == nil {
		// ipc.Origin and handup.Origin have the same values, jump.md
		// §13's kinds; a test checks the two agree.
		ask, err = handup.RequestMessage(id, handup.Asked{Request: req, Origin: handup.Origin(origin)})
	}
	if err != nil {
		// Closing with no answer: the command nests, reason socket.
		s.Log.Info("a hand-up request", "err", err)
		return false
	}
	s.Log.Info("asking the client to hand up", "origin", origin, "destination", req.Destination)
	// The command sends nothing after its request: its side ending, which
	// ends proto's read of the connection, is the command going (Ctrl+C
	// on A), which withdraws the hand-up.
	cmdGone := u.gone
	h := &pendingHandup{s: s, cmd: u, cmdGone: cmdGone}
	for {
		switch h.relay(mux, ask) {
		case relayLost:
			// The connection went with the stream: wait for the next
			// client (jump.md §12.3). A REQUEST that never went out asked
			// no one, so the next client gets it as it is; one that went
			// out may have started B, so the next client is asked to
			// rejoin, and only the one that holds B answers held.
			if ask.Type == handup.MsgRequest && h.sent {
				ask = handup.Message{Type: handup.MsgRejoin, ID: id}
			}
			if mux = s.nextStreams(mux, cmdGone); mux == nil {
				return true
			}
			s.Log.Info("asking a client that attached again about a hand-up", "type", ask.Type)
		case relayFull:
			// The client's connection holds MaxStreams already, such as
			// agent streams. A client that was never asked is busy, and the
			// command nests (§12.2). A REJOIN goes to a client that may
			// hold B, and B's exit status must still reach the command
			// [G21 (1)]: ask again when a stream may be free, or on the
			// next attach.
			if ask.Type == handup.MsgRequest {
				s.Log.Info("a hand-up request nests", "origin", origin, "destination", req.Destination, "reason", handup.ReasonBusy)
				h.answer(func() ([]byte, error) { return handup.MarshalNest(handup.ReasonBusy) })
				return true
			}
			if mux = s.retryStreams(cmdGone); mux == nil {
				return true
			}
		case relayBroken:
			// The client broke §13 or refused the stream on a connection
			// that is still there: the hand-up is over. A command that
			// was told started is told gone; one that was not is closed
			// with no answer, and nests, reason socket (§12.1).
			if h.told {
				h.answer(handup.MarshalGone)
			}
			return h.told
		default:
			return true
		}
	}
}

// admitHandup runs jump.md §12.2's checks in order and, when they pass,
// counts one more pending hand-up and gives the mux to ask on. It gives
// the reason to nest otherwise.
func (s *Session) admitHandup() (string, *channel.Mux) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.conn == nil:
		return handup.ReasonNoClient, nil
	case !handsUp(s.conn) || s.streams == nil:
		return handup.ReasonOldClient, nil
	case s.handups >= handup.MaxHandups:
		return handup.ReasonBusy, nil
	}
	s.handups++
	return "", s.streams
}

func (s *Session) releaseHandup() {
	s.mu.Lock()
	s.handups--
	s.mu.Unlock()
}

// handsUp says whether c negotiated what a hand-up needs: handup, on which
// proto asks, and direct-tcp and direct-udp, on which the client reaches
// B through this host (jump.md §12.2 step 2).
func handsUp(c *transport.Conn) bool {
	return c.Carries(handshake.ChannelHandup) && c.Carries(handshake.ChannelDirectTCP) && c.Carries(handshake.ChannelDirectUDP)
}

// nextStreams waits for a client that can hand up to attach on a
// connection other than old's, and gives its mux; or nil when the command
// goes or the session ends first.
func (s *Session) nextStreams(old *channel.Mux, cmdGone <-chan struct{}) *channel.Mux {
	for {
		s.mu.Lock()
		m, c, wake := s.streams, s.conn, s.attachWake
		s.mu.Unlock()
		if m != nil && m != old && c != nil && handsUp(c) {
			return m
		}
		select {
		case <-wake:
		case <-cmdGone:
			return nil
		case <-s.done:
			return nil
		}
	}
}

// retryStreams waits until a stream may be free on the attached
// connection, for at most channel.Linger, or until a client attaches; then
// it gives the mux to ask on, as nextStreams does. It gives nil when the
// command goes or the session ends first.
func (s *Session) retryStreams(cmdGone <-chan struct{}) *channel.Mux {
	s.mu.Lock()
	wake := s.attachWake
	s.mu.Unlock()
	select {
	case <-wake:
	case <-time.After(channel.Linger):
	case <-cmdGone:
		return nil
	case <-s.done:
		return nil
	}
	return s.nextStreams(nil, cmdGone)
}

// pendingHandup is one hand-up that proto relays: the command's
// connection, whether a first message went out on a stream, and whether
// the command was told started.
type pendingHandup struct {
	s       *Session
	cmd     io.Writer
	cmdGone <-chan struct{}
	sent    bool
	told    bool
}

// relayOutcome is how one handup stream ended.
type relayOutcome int

const (
	// relayDone: the command has its last line, or went, or the session
	// ended.
	relayDone relayOutcome = iota
	// relayLost: the connection under the stream went.
	relayLost
	// relayBroken: the stream ended on a connection that is still there.
	relayBroken
	// relayFull: the stream was not opened, because MaxStreams are live on
	// one side of the connection; nothing went out on it.
	relayFull
)

// handupResult is one message read from a handup stream, or why none was.
type handupResult struct {
	m   handup.Message
	err error
}

// relay opens a handup stream on mux, sends first, a REQUEST or a REJOIN,
// and relays the client's ANSWER and EXIT to the command (jump.md §12.1,
// §13). The command going resets the stream, aborted (§12.3).
func (h *pendingHandup) relay(mux *channel.Mux, first handup.Message) relayOutcome {
	s := h.s
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-h.cmdGone:
		case <-s.done:
		case <-ctx.Done():
		}
		cancel()
	}()
	st, err := mux.Open(ctx, channel.Request{Type: uint8(handshake.ChannelHandup)})
	var re *channel.ResetError
	switch {
	case ctx.Err() != nil:
		return relayDone
	case errors.Is(err, channel.ErrClosed):
		return relayLost
	case errors.Is(err, channel.ErrLimit), errors.As(err, &re) && re.Reason == channel.ReasonLimit:
		// Our side, or the client's, has MaxStreams live (agent.md §5).
		s.Log.Info("opening a handup stream", "err", err)
		return relayFull
	case err != nil:
		s.Log.Info("opening a handup stream", "err", err)
		return relayBroken
	}
	// Close resets the stream, aborted, unless both sides finished it.
	defer st.Close()
	if err := handup.WriteMessage(st, first); err != nil {
		return h.lostOrBroken(err)
	}
	h.sent = true
	read := make(chan handupResult)
	go func() {
		for {
			m, err := handup.ReadMessage(st)
			select {
			case read <- handupResult{m, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	rejoin := first.Type == handup.MsgRejoin
	answered := false
	for {
		var r handupResult
		select {
		case <-ctx.Done():
			s.Log.Info("the command went: withdrawing its hand-up")
			return relayDone
		case r = <-read:
		}
		if r.err != nil {
			if errors.Is(r.err, handup.ErrProtocol) {
				s.Log.Info("a handup stream", "err", r.err)
				st.Reset(channel.ReasonProtocol)
				return relayBroken
			}
			return h.lostOrBroken(r.err)
		}
		m := r.m
		switch {
		case !answered && m.Type == handup.MsgAnswer:
			answered = true
			switch {
			case m.State == handup.AnswerStarted && !rejoin, m.State == handup.AnswerHeld && rejoin:
				if !h.told {
					h.told = true
					h.answer(handup.MarshalStarted)
				}
				continue
			case m.State == handup.AnswerNest && !rejoin:
				reason := m.Reason.Name()
				s.Log.Info("the client nests a hand-up", "reason", reason)
				h.answer(func() ([]byte, error) { return handup.MarshalNest(reason) })
				h.finish(ctx, st, read)
				return relayDone
			case m.State == handup.AnswerUnknown && rejoin:
				s.Log.Info("the client that attached again does not hold the hand-up")
				h.answer(handup.MarshalGone)
				h.finish(ctx, st, read)
				return relayDone
			}
		case answered && m.Type == handup.MsgExit && h.told:
			h.answer(func() ([]byte, error) { return handup.MarshalExit(m.Status) })
			h.finish(ctx, st, read)
			return relayDone
		}
		// Anything else breaks the order of §13: each side's first
		// message once, then EXIT once after started or held.
		s.Log.Info("a handup stream breaks the order of its messages", "type", m.Type, "state", m.State)
		st.Reset(channel.ReasonProtocol)
		return relayBroken
	}
}

// lostOrBroken is the outcome of a stream that failed with err: lost when
// its connection went, broken otherwise.
func (h *pendingHandup) lostOrBroken(err error) relayOutcome {
	if errors.Is(err, channel.ErrClosed) {
		return relayLost
	}
	h.s.Log.Info("a handup stream ended", "err", err)
	return relayBroken
}

// finish ends a stream whose last message proto has read: its own FIN,
// then the client's, which follows its last message (jump.md §13), for at
// most channel.Linger, and only while the command is there. A stream that
// does not end so is reset on Close, which no longer matters to the
// client: it has said all it will.
func (h *pendingHandup) finish(ctx context.Context, st *channel.Stream, read <-chan handupResult) {
	st.CloseWrite()
	select {
	case <-read:
	case <-ctx.Done():
	case <-time.After(channel.Linger):
	}
}

// answer writes one line to the command.
func (h *pendingHandup) answer(line func() ([]byte, error)) {
	h.s.answerUI(h.cmd, line)
}
