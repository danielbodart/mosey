package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/terminal"
)

// The stack (jump.md §14.3): one terminal client has a stack of sessions
// [G21 (1)]. The bottom is the session the client started; a hand-up
// pushes B on top of it, and when B ends it is popped and the session
// under it comes back.
//
// Each session runs as it would alone, Session.Run with its own loop,
// renderer and grid, against a stackView: a terminal.Terminal that gets
// the keys only while its session is the top, and a Painter gate whose
// writes reach the real terminal only then. The sessions under the top
// stay attached and keep drawing, into nothing, so their screens and
// their renderers' counters stay new (a bell rung below the top is not
// rung later); on pop, the new top's renderer is reset and draws its
// screen in full, with its own remote mark (screen.md §8.8).

// stackSession is one session the stack runs: a Session in mosey
// (sessionOnStack), a fake in the tests. run runs it until it ends, on v,
// and gives back what Session.Run would.
type stackSession interface {
	run(ctx context.Context, v *stackView) error
}

// sessionOnStack runs a Session as one session of a stack.
type sessionOnStack struct{ s *Session }

func (o sessionOnStack) run(ctx context.Context, v *stackView) error {
	o.s.Terminal, o.s.view = v, v
	return o.s.Run(ctx)
}

// handupStream is the part of a handup stream (a *channel.Stream) that the
// client writes its ANSWER and EXIT to (jump.md §13).
type handupStream interface {
	io.Writer
	// CloseWrite is the FIN after the client's last message.
	CloseWrite() error
}

// stackHandup is the hand-up that pushed a session: its id, and the
// stream its EXIT goes on, which a REJOIN replaces (jump.md §12.3).
type stackHandup struct {
	id handup.ID
	// mu orders the writes on the stream: a REJOIN's held goes before
	// the EXIT of a session that ends at the same time. Taken after
	// stack.mu, never before it.
	mu sync.Mutex
	// stream is guarded by stack.mu.
	stream handupStream
}

// endedHandup is a hand-up whose session ended: what a REJOIN of its id
// is answered with (jump.md §12.3).
type endedHandup struct {
	id     handup.ID
	status uint8
}

// errStackDone is a push after the stack emptied: the client is exiting.
var errStackDone = errors.New("the client's stack is empty")

// stack is one terminal client's sessions (jump.md §14.3).
type stack struct {
	term terminal.Terminal
	log  *slog.Logger

	ends chan stackEnd
	// want asks the reader for one read of the terminal. What it reads
	// goes into rest, under mu, for whichever view is the top when it
	// takes it.
	want chan struct{}

	mu sync.Mutex
	// ctx is run's, for the sessions it starts; nil before run.
	ctx context.Context
	// views is the stack, bottom first.
	views []*stackView
	// changed is closed, and replaced, when the top changes, a read
	// arrives or the terminal ends: a waiting view looks again.
	changed chan struct{}
	// rest is what the terminal gave that no view has taken yet. Only the
	// top takes from it, under mu, so a key goes to the session that is
	// the top at that moment and to no other (§14.3): there is no
	// hand-over in flight that a push or a pop could race.
	rest []byte
	// termErr is how the terminal's input ended: every view reads it
	// (closing the window detaches every session, §14.3).
	termErr error
	// ended is the hand-ups whose session ended, oldest first, at most
	// handup.MaxHandups.
	ended []endedHandup
	raw   bool
	seq   uint64
	done  bool
}

// stackEnd is one session's end.
type stackEnd struct {
	v   *stackView
	err error
}

func newStack(term terminal.Terminal, log *slog.Logger) *stack {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &stack{
		term:    term,
		log:     log,
		ends:    make(chan stackEnd),
		want:    make(chan struct{}, 1),
		changed: make(chan struct{}),
	}
}

// run runs bottom, and every session pushed on top of it, until the stack
// is empty. Its error is the end of the session that ended last
// (jump.md §14.3, bootstrap.md §10); on a detach, which ends every
// session at once, it is the bottom's, the session the user started.
func (s *stack) run(ctx context.Context, bottom stackSession) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.restore()
	s.mu.Lock()
	s.ctx = ctx
	s.start(bottom, nil)
	s.mu.Unlock()
	go s.read(ctx)
	go s.fanResize(ctx)

	var last, detached error
	var detachedSeq uint64
	for {
		e := <-s.ends
		if isDetach(e.err) {
			if detached == nil || e.v.seq < detachedSeq {
				detached, detachedSeq = e.err, e.v.seq
			}
		} else {
			last = e.err
		}
		if s.remove(e) {
			if detached != nil {
				return detached
			}
			return last
		}
	}
}

// isDetach is a session that ended because the client is going away, not
// because the session ended: it sends no EXIT, as B goes on (§14.3).
func isDetach(err error) bool {
	var d *DetachedError
	return errors.As(err, &d) || errors.Is(err, context.Canceled)
}

// start makes a view for sess, puts it on top, and runs sess. The caller
// holds s.mu.
func (s *stack) start(sess stackSession, h *stackHandup) {
	s.seq++
	v := &stackView{s: s, seq: s.seq, handup: h, resized: make(chan struct{}, 1), done: make(chan struct{})}
	if top := s.top(); top != nil {
		s.cover(top)
	}
	s.views = append(s.views, v)
	v.visible.Store(true)
	s.topChanged()
	ctx := s.ctx
	go func() {
		err := sess.run(ctx, v)
		// The session has ended: it takes no more keys from now, before
		// run's loop pops it, so the keys typed in between wait for the
		// session under it and are not lost (§14.3).
		s.mu.Lock()
		close(v.done)
		s.mu.Unlock()
		s.ends <- stackEnd{v, err}
	}()
}

// top is the session that gets the keys, or nil. The caller holds s.mu.
func (s *stack) top() *stackView {
	if len(s.views) == 0 {
		return nil
	}
	return s.views[len(s.views)-1]
}

// isTop says whether v is the top: only the top can hand up (§14.1,
// step 2).
func (s *stack) isTop(v *stackView) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.top() == v
}

// topChanged wakes every view that waits for its turn. The caller holds
// s.mu.
func (s *stack) topChanged() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// cover hides v under a new top: its renderer leaves the terminal as a
// client that exits does, so the new top starts from a plain one. The
// caller holds s.mu.
func (s *stack) cover(v *stackView) {
	if v.entered && v.inner != nil {
		if err := v.inner.Leave(); err != nil {
			s.log.Debug("leaving the terminal under a new top", "err", err)
		}
	}
	v.visible.Store(false)
}

// reveal makes v the top again: its renderer forgets what it drew while
// hidden, with a Leave that writes nothing, then sets the terminal up
// again, and its loop is told to draw its screen in full, as after a
// resize. The caller holds s.mu.
func (s *stack) reveal(v *stackView) {
	if v.entered && v.inner != nil {
		if err := v.inner.Leave(); err != nil {
			s.log.Debug("resetting the renderer of the new top", "err", err)
		}
		v.visible.Store(true)
		if err := v.inner.Enter(); err != nil {
			s.log.Debug("setting the terminal up for the new top", "err", err)
		}
		v.inner.Invalidate()
	}
	v.visible.Store(true)
	poke(v.resized)
}

// remove takes an ended session off the stack, brings the one under it
// back if it was the top, and gives its hand-up's status to A. It says
// whether the stack is now empty.
func (s *stack) remove(e stackEnd) bool {
	v := e.v
	s.mu.Lock()
	i := 0
	for i < len(s.views) && s.views[i] != v {
		i++
	}
	wasTop := i == len(s.views)-1
	if i < len(s.views) {
		s.views = append(s.views[:i], s.views[i+1:]...)
	}
	v.visible.Store(false)
	if wasTop {
		if top := s.top(); top != nil {
			s.reveal(top)
		}
		s.topChanged()
	}
	empty := len(s.views) == 0
	s.done = empty
	h := v.handup
	var stream handupStream
	var status uint8
	sendExit := h != nil && !isDetach(e.err)
	if sendExit {
		// Kept whether or not the EXIT below arrives: a write into a
		// stream is not its delivery, and a REJOIN comes only for a
		// hand-up proto still holds (jump.md §12.3).
		status = uint8(ExitStatus(e.err))
		if len(s.ended) == handup.MaxHandups {
			s.ended = s.ended[1:]
		}
		s.ended = append(s.ended, endedHandup{h.id, status})
		stream = h.stream
	}
	s.mu.Unlock()
	if sendExit {
		h.mu.Lock()
		s.exit(stream, status)
		h.mu.Unlock()
	}
	return empty
}

// exit sends EXIT and the FIN (jump.md §13, §14.3). A stream whose
// connection has gone fails, and the status waits for a REJOIN.
func (s *stack) exit(stream handupStream, status uint8) {
	if err := handup.WriteMessage(stream, handup.Message{Type: handup.MsgExit, Status: status}); err != nil {
		s.log.Debug("sending a hand-up's exit status; it waits for a rejoin", "err", err)
		return
	}
	if err := stream.CloseWrite(); err != nil {
		s.log.Debug("ending a hand-up's stream", "err", err)
	}
}

// push puts sess on top for the hand-up id and answers started on stream
// (jump.md §14.1, step 8). The caller has connected sess already. On
// errStackDone the client is exiting: push has written nothing and has
// not run sess, and the caller closes sess.
//
// push decides and starts sess under s.mu, and holds the hand-up's lock
// until ANSWER started is written: so the stack cannot refuse after it
// answered, and a session that ends at once sends its EXIT after the
// ANSWER, not before it.
func (s *stack) push(sess stackSession, id handup.ID, stream handupStream) error {
	h := &stackHandup{id: id, stream: stream}
	s.mu.Lock()
	if s.ctx == nil || s.done {
		s.mu.Unlock()
		return errStackDone
	}
	s.start(sess, h)
	h.mu.Lock()
	s.mu.Unlock()
	defer h.mu.Unlock()
	if err := handup.WriteMessage(stream, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted}); err != nil {
		// The connection to A has gone: B goes on, and its status waits
		// for a REJOIN (§12.3).
		s.log.Debug("answering a hand-up started", "err", err)
	}
	return nil
}

// rejoin answers a REJOIN of id on stream (jump.md §12.3): held, then
// EXIT later, for a session still on the stack; held and EXIT at once
// for one that ended; unknown for any other. An ended hand-up stays kept
// after its answer here too: this write is not delivery either, and if
// the connection goes again proto asks again. Only the oldest-first
// bound of handup.MaxHandups forgets it.
func (s *stack) rejoin(id handup.ID, stream handupStream) error {
	held := handup.Message{Type: handup.MsgAnswer, State: handup.AnswerHeld}
	s.mu.Lock()
	for _, v := range s.views {
		if h := v.handup; h != nil && h.id == id {
			h.stream = stream
			h.mu.Lock()
			s.mu.Unlock()
			defer h.mu.Unlock()
			if err := handup.WriteMessage(stream, held); err != nil {
				return fmt.Errorf("answering a rejoin held: %w", err)
			}
			return nil
		}
	}
	for _, e := range s.ended {
		if e.id == id {
			s.mu.Unlock()
			if err := handup.WriteMessage(stream, held); err != nil {
				return fmt.Errorf("answering a rejoin held: %w", err)
			}
			s.exit(stream, e.status)
			return nil
		}
	}
	s.mu.Unlock()
	if err := handup.WriteMessage(stream, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerUnknown}); err != nil {
		return fmt.Errorf("answering a rejoin unknown: %w", err)
	}
	return stream.CloseWrite()
}

// restore puts the terminal back, once the last session has gone.
func (s *stack) restore() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.raw {
		s.term.Restore()
	}
}

// read reads the terminal once per ask, MaxRead bytes at most, and puts
// each read in rest, for whichever view is the top when it takes it.
func (s *stack) read(ctx context.Context) {
	buf := make([]byte, MaxRead)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.want:
		}
		n, err := s.term.Read(buf)
		s.mu.Lock()
		s.rest = append(s.rest, buf[:n]...)
		if err != nil {
			s.termErr = err
		}
		s.topChanged()
		s.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// fanResize tells every session of a size change: the sessions under the
// top get the same size as the top (§14.3).
func (s *stack) fanResize(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.term.Resized():
		}
		s.mu.Lock()
		for _, v := range s.views {
			poke(v.resized)
		}
		s.mu.Unlock()
	}
}

// poke signals c without waiting: one pending signal is enough.
func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// stackView is one session's terminal and painter on the stack.
type stackView struct {
	s       *stack
	seq     uint64
	handup  *stackHandup
	resized chan struct{}
	// done is closed, under s.mu, when the session's run has returned:
	// from then on the view takes no keys.
	done chan struct{}
	// visible says that writes reach the terminal: v is the top. It
	// changes under s.mu, which every painter call holds, so a draw is
	// never split by a push or a pop.
	visible atomic.Bool
	// inner is the session's own painter, and entered whether its loop
	// has called Enter and not Leave. Both are guarded by s.mu.
	inner   Painter
	entered bool
}

var _ terminal.Terminal = (*stackView)(nil)

// Read gives the keys to the top only, and only while its session runs. A
// view under the top waits for its turn; every view reads the terminal's
// end.
func (v *stackView) Read(p []byte) (int, error) {
	s := v.s
	for {
		s.mu.Lock()
		select {
		case <-v.done:
			s.mu.Unlock()
			return 0, io.EOF
		default:
		}
		isTop := s.top() == v
		if isTop && len(s.rest) > 0 {
			n := copy(p, s.rest)
			s.rest = s.rest[n:]
			if len(s.rest) == 0 {
				s.rest = nil
			}
			s.mu.Unlock()
			return n, nil
		}
		if s.termErr != nil {
			err := s.termErr
			s.mu.Unlock()
			return 0, err
		}
		changed := s.changed
		if isTop {
			poke(s.want)
		}
		s.mu.Unlock()
		select {
		case <-changed:
		case <-v.done:
		}
	}
}

// Write reaches the terminal only from the top: a hidden session's
// renderer draws into nothing.
func (v *stackView) Write(p []byte) (int, error) {
	if !v.visible.Load() {
		return len(p), nil
	}
	return v.s.term.Write(p)
}

func (v *stackView) Size() (cols, rows int, err error) { return v.s.term.Size() }
func (v *stackView) Resized() <-chan struct{}          { return v.resized }

// Raw puts the terminal in raw mode for the first session that asks; it
// stays raw until the stack is empty.
func (v *stackView) Raw() error {
	s := v.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.raw {
		return nil
	}
	if err := s.term.Raw(); err != nil {
		return err
	}
	s.raw = true
	return nil
}

// Restore does nothing: the stack restores the terminal when it is empty.
func (v *stackView) Restore() error { return nil }

// gate is the painter a session on the stack draws with: inner, its own,
// through the stack's lock.
func (v *stackView) gate(inner Painter) Painter {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	v.inner = inner
	return stackPaint{v}
}

// stackPaint is a gate: see stackView.gate.
type stackPaint struct{ v *stackView }

func (p stackPaint) Enter() error {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	p.v.entered = true
	return p.v.inner.Enter()
}

func (p stackPaint) Leave() error {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	p.v.entered = false
	return p.v.inner.Leave()
}

func (p stackPaint) Render(g *screen.Grid) error {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	return p.v.inner.Render(g)
}

func (p stackPaint) Invalidate() {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	p.v.inner.Invalidate()
}

func (p stackPaint) Resize(cols, rows int) {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	p.v.inner.Resize(cols, rows)
}

// SetRemote is the session's own remote mark, which its renderer writes
// again each time it becomes the top (§14.3, screen.md §8.8).
func (p stackPaint) SetRemote(host string) {
	p.v.s.mu.Lock()
	defer p.v.s.mu.Unlock()
	markRemote(p.v.inner, host)
}
