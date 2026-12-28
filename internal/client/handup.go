package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/addrwatch"
	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/transport"
)

// The client's side of hand-up (jump.md §14): proto on A asks on a
// handup stream, the client runs the checks of §14.1 in order, connects
// to B through its connection to A as `mosey -J A B` would (§7), with the
// agent binds of §14.2, and pushes B on the stack (§14.3).

// The rate of the answers that are not started (jump.md §14.1 step 1)
// [choice]. A hostile A, or any process on A, learns from the reasons and
// the times which hosts are in the client's config and known_hosts; this
// limits it to MaxQuietAnswers names a QuietWindow on each carrier.
const (
	MaxQuietAnswers = 3
	QuietWindow     = time.Minute
)

// handUps serves the hand-ups that proto asks one session on the stack
// for (jump.md §14). The client offers handup, direct-tcp and direct-udp
// on the session's connection only when it has one.
type handUps struct {
	stack *stack
	// o is the options that made the session: o.SSH is A's, which a
	// hand-up resolves B's config beside and, if A's session ends while B
	// runs, makes a jump connection to (§7.5).
	o Options
	// colors and caps are the terminal's, asked once by Run: a hand-up
	// cannot ask while the session below it reads the terminal.
	colors screen.Colors
	caps   render.Capabilities
	log    *slog.Logger
	// connect is §14.1 step 7, the connect to B through l; nil is
	// connectB. A test gives its own.
	connect func(ctx context.Context, l *handupLink, b Options) (stackSession, error)

	mu sync.Mutex
	// quiet is when each answer other than started went, in the last
	// QuietWindow, oldest first, and inProgress how many requests passed
	// step 1 and are not answered yet (step 1).
	quiet      []time.Time
	inProgress int
	// link is the session's current link that serves hand-ups, and
	// changed is closed, and replaced, when it changes or the session
	// ends (ended).
	link    *handupLink
	changed chan struct{}
	ended   bool
}

func newHandUps(st *stack, o Options, colors screen.Colors, caps render.Capabilities) *handUps {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &handUps{stack: st, o: o, colors: colors, caps: caps, log: log, changed: make(chan struct{})}
}

// forB is the handUps of B's own session, which a hand-up pushes: a
// REQUEST from B nests, since B is through a jump host already (step 3),
// but B can answer it.
func (h *handUps) forB(o Options) *handUps {
	b := newHandUps(h.stack, o, h.colors, h.caps)
	b.connect = h.connect
	return b
}

// handupLink is one link of a session as a hand-up sees it: the
// connection that the REQUEST came on, its streams, and the agent
// forwarding that its login set up.
type handupLink struct {
	h    *handUps
	view *stackView
	conn *transport.Conn
	mux  *channel.Mux
	// fwd is the link's agent forwarding, or nil for none.
	fwd *agent.Forwarder
	// jumped says the link goes through a jump host (step 3).
	jumped bool

	once       sync.Once
	carrier    *jump.Carrier
	carrierErr error
}

// setLink makes l the session's current link, for the next carrier of a
// hand-up whose carrier was the link before (§7.5).
func (h *handUps) setLink(l *handupLink) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.link = l
	close(h.changed)
	h.changed = make(chan struct{})
}

// end says that the session has ended: a hand-up's route then needs a
// jump connection to A (§7.5, §12.3).
func (h *handUps) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.ended {
		h.ended = true
		close(h.changed)
	}
}

// carrierOf is the carrier over l: one for each link, which every
// hand-up on it shares, since only one reader may take the connection's
// DATAGRAM frames (jump.Over).
func (l *handupLink) carrierOf() (*jump.Carrier, error) {
	l.once.Do(func() {
		l.carrier, l.carrierErr = jump.Over(l.conn, l.mux, where(l.h.o.SSH), l.h.log)
	})
	return l.carrier, l.carrierErr
}

// nextCarrier is the carrier after old for a hand-up's route (§7.5 step
// 1): the carrier of the link that R3 gives to A's session. It is false
// when A's session has ended, or ctx: the route then makes a jump
// connection to A.
func (h *handUps) nextCarrier(ctx context.Context, old *jump.Carrier) (*jump.Carrier, bool) {
	for {
		h.mu.Lock()
		l, ended, changed := h.link, h.ended, h.changed
		h.mu.Unlock()
		if ended {
			return nil, false
		}
		if l != nil {
			if c, err := l.carrierOf(); err == nil && c != old {
				select {
				case <-c.Done():
				default:
					return c, true
				}
			}
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// accept takes a handup stream that proto opened on l's connection.
func (l *handupLink) accept(ctx context.Context, _ channel.Request) (channel.Accepted, error) {
	return channel.Accepted{Serve: func(st *channel.Stream) { l.h.serve(st, l) }}, nil
}

// serve is one handup stream (jump.md §13): a REJOIN, which the stack
// answers (§12.3), or a REQUEST, which the checks of §14.1 answer.
// Anything else breaks §13, and the stream is reset, protocol.
//
// The mux serves each stream in its own goroutine, so hand-ups run at the
// same time: step 1 reserves its place in the count before the others
// look (reserve), and the stack checks step 2 again when it pushes.
func (h *handUps) serve(st *channel.Stream, l *handupLink) {
	m, err := handup.ReadMessage(st)
	if err != nil {
		h.log.Info("a hand-up stream", "err", err)
		if errors.Is(err, handup.ErrProtocol) {
			st.Reset(channel.ReasonProtocol)
		} else {
			st.Close()
		}
		return
	}
	switch m.Type {
	case handup.MsgRejoin:
		hu, err := h.stack.rejoin(m.ID, st)
		if err != nil {
			h.log.Info("answering a hand-up's rejoin", "err", err)
		}
		if hu != nil {
			// The connect is still in progress: the command can still go
			// on this stream.
			h.watchReset(st, l, hu)
		}
		return
	case handup.MsgRequest:
	default:
		h.log.Info("a hand-up stream began with a message the server does not send", "type", m.Type)
		st.Reset(channel.ReasonProtocol)
		return
	}
	asked, err := handup.ParseRequest(m.Elements)
	if err != nil && !errors.Is(err, handup.ErrNotUnderstood) {
		h.log.Info("a hand-up request", "err", err)
		st.Reset(channel.ReasonProtocol)
		return
	}
	// ctx bounds the connect to B. Once B is on the stack, ctx stays: B is
	// a session of its own, and the bootstrap's SSH, which ctx also
	// bounds, is reaped in the background as for any session.
	ctx, cancel := context.WithCancel(h.stack.context())
	hu := h.stack.begin(m.ID, st, cancel)
	h.watchReset(st, l, hu)
	b, reason, why := h.check(ctx, l, asked, err)
	if reason != 0 {
		cancel()
		h.log.Debug("a hand-up nests", "origin", asked.Origin, "destination", asked.Destination, "reason", reason.Name(), "why", why)
		h.nest(hu, reason)
		return
	}
	h.log.Info("handing up", "origin", asked.Origin, "destination", asked.Destination)
	connect := h.connect
	if connect == nil {
		connect = h.connectB
	}
	sess, err := connect(ctx, l, b)
	if err != nil {
		cancel()
		// The connect, a refusal by the agent included (step 7). The
		// error is for the log alone: the command on A prints nothing
		// for a fallback (§15).
		h.log.Info("a hand-up nests: the connect to the destination failed", "destination", asked.Destination, "err", err)
		h.nest(hu, handup.ReasonConnectFailedCode)
		return
	}
	err = h.stack.push(l.view, sess, hu)
	if err == nil {
		h.release(false)
		return
	}
	cancel()
	if c, ok := sess.(interface{ close() }); ok {
		c.close()
	}
	if errors.Is(err, errNotTop) {
		// Another hand-up put a session on top while this one connected
		// (step 2).
		h.log.Info("a hand-up nests: the session is no longer the top", "destination", asked.Destination)
		h.nest(hu, handup.ReasonNotTopCode)
		return
	}
	// The client is exiting: B is not run.
	h.log.Info("a hand-up nests: the client is exiting", "destination", asked.Destination)
	h.nest(hu, handup.ReasonConnectFailedCode)
}

// watchReset reads st, on which proto sends nothing after its first
// message, and ends hu's connect when proto resets st while l's
// connection stays: the command on A has gone (jump.md §12.3). When the
// connection goes, the stream fails with channel.ErrClosed, and the
// connect goes on: proto keeps the hand-up and sends a REJOIN on the next
// connection.
func (h *handUps) watchReset(st *channel.Stream, l *handupLink, hu *stackHandup) {
	go func() {
		_, err := io.Copy(io.Discard, st)
		var re *channel.ResetError
		if !errors.As(err, &re) || !re.Remote {
			return
		}
		select {
		case <-l.mux.Done():
			return
		default:
		}
		if h.stack.abort(hu, st) {
			h.log.Info("the command on the jump host went: ending the hand-up's connect")
		}
	}()
}

// check runs jump.md §14.1 steps 1 to 6 in order, and gives B's options
// for the connect, or the reason to nest, with why for the log. parseErr
// is ParseRequest's: a request this build does not understand nests,
// unsupported, after the rate.
func (h *handUps) check(ctx context.Context, l *handupLink, asked handup.Asked, parseErr error) (Options, handup.Reason, string) {
	// 1. Rate: a busy answer from this step does not count. A request
	// that passes holds its place in the count until it is answered.
	if !h.reserve(time.Now()) {
		return Options{}, handup.ReasonBusyCode, "too many answers that were not started in the last minute"
	}
	if parseErr != nil {
		return Options{}, handup.ReasonUnsupportedCode, parseErr.Error()
	}
	// 2. Top: only the session that the user sees can put one on top of
	// it (G20 (1)).
	if !h.stack.isTop(l.view) {
		return Options{}, handup.ReasonNotTopCode, "the session is not the top of the stack"
	}
	// 3. Chain: one jump host only (§8, §16 decision 1).
	if l.jumped {
		return Options{}, handup.ReasonChainCode, "the session is through a jump host already"
	}
	// 4. Agent: hand-up gives A no power that `ssh -A` has not given it
	// already [G21 (5) as amended]. A session on this machine skips the
	// check (bootstrap.md §2.2): its shell already holds this user's own
	// agent and keys, so B from it adds no power [D: Dan, 2026-12-28].
	if !h.local() && (l.fwd == nil || l.fwd.Unbound || l.fwd.Bind.IsZero() || !l.conn.Carries(handshake.ChannelAgent)) {
		return Options{}, handup.ReasonNoAgentCode, "the session does not forward the agent"
	}
	// 5. Config: the client's own, as for `mosey -J A destination`.
	b := h.optionsFor(asked)
	if err := b.SSH.Check(); err != nil {
		return Options{}, handup.ReasonConnectFailedCode, err.Error()
	}
	cfg, err := b.SSH.Resolve(ctx)
	if err != nil {
		return Options{}, handup.ReasonConnectFailedCode, fmt.Sprintf("the config refuses the destination: %v", err)
	}
	// 6. Host key: an unknown host nests with no question [G21 (7)].
	k, ok := b.SSH.Transport.(hostKeyKnower)
	if !ok {
		return Options{}, handup.ReasonUnsupportedCode, "this SSH cannot say whether it knows a host key"
	}
	switch known, err := k.KnowsHostKey(cfg); {
	case err != nil:
		return Options{}, handup.ReasonConnectFailedCode, fmt.Sprintf("reading known_hosts: %v", err)
	case !known:
		return Options{}, handup.ReasonUnknownHostKeyCode, "known_hosts lists no host key for the destination"
	}
	return b, 0, ""
}

// local says whether the session is on this machine (bootstrap.md §2.2):
// a hand-up from it is `mosey B` typed here, so the client connects to B
// directly, not through A, as the start screen does (jump.md §14.1)
// [D: Dan, 2026-12-28].
func (h *handUps) local() bool { return h.o.SSH.Local() }

// hostKeyKnower is a Transport that says, before it connects, whether it
// knows a host's key: mosey's own SSH (sshclient.Transport).
type hostKeyKnower interface {
	KnowsHostKey(c sshconfig.Resolved) (bool, error)
}

// forwardedThrougher is a Transport whose logins can be forwarded signs
// (jump.md §14.2): mosey's own SSH.
type forwardedThrougher interface {
	ForwardedThrough(a agent.Bind, dial func(ctx context.Context) (net.Conn, error)) bootstrap.Transport
}

// optionsFor is what the client connects to B with for asked: its own
// options, with B's SSH resolved as for `mosey -J A destination` (§14.1
// step 5, ssh.md §3.10). Of the command line's ssh options only -F
// applies: the others were given for A. Nothing from A changes how the
// client authenticates or what it runs locally (§12.1). The screen is
// up, so nothing is asked and nothing goes to stderr.
func (h *handUps) optionsFor(asked handup.Asked) Options {
	a := h.o.SSH
	b := h.o
	// A is a -J on the command line: B's own ProxyJump and ProxyCommand
	// do not apply, and localhost is A's (bootstrap.md §2.2). From a
	// session on this machine, B is `mosey B` typed here: B's own config
	// applies in full, a ProxyJump included, and localhost is this
	// machine (§14.1).
	opts := bootstrap.SSHOptions{Args: sshconfig.Request{Args: a.Options.Args}.ForHop(sshconfig.Hop{}).Args, Jump: !h.local()}
	b.SSH = bootstrap.SSH{
		Destination: asked.Destination,
		Options:     opts,
		Self:        a.Self,
		Server:      a.Server,
		Protocol:    probeProtocol,
		Environ:     a.Environ,
		Transport:   a.Transport,
	}
	b.Attach, b.Name = bootstrap.AttachAuto, ""
	switch {
	case asked.Session != "":
		b.Attach, b.Name = bootstrap.AttachName, asked.Session
	case asked.New:
		b.Attach = bootstrap.AttachNew
	}
	b.Dir, b.DirImplicit, b.Type, b.Command = asked.Dir, false, asked.Type, asked.Command
	b.Stderr = &logLines{log: h.log}
	b.Ask = nil
	// B draws on a layer of its own in a window, and on the terminal
	// for the terminal client (§14.3).
	b.Painter = layerOf(h.o.Painter)
	// The painter of surfaces is the bottom session's: B offers no ui
	// until a frontend gives a layer its own (ui.md §9).
	b.Surfaces = nil
	b.CloseIfIdle = nil
	return b
}

// reserve is step 1: it says whether a request may go on to step 2, and
// if so holds its place in the count until release. The count and the
// place are taken under one lock, so requests that arrive together
// cannot all pass: at most MaxQuietAnswers answers other than started go
// in each QuietWindow, the ones still in progress included.
func (h *handUps) reserve(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.quiet) > 0 && now.Sub(h.quiet[0]) >= QuietWindow {
		h.quiet = h.quiet[1:]
	}
	if len(h.quiet)+h.inProgress >= MaxQuietAnswers {
		return false
	}
	h.inProgress++
	return true
}

// release gives back a place that reserve held, when its answer goes: an
// answer other than started then counts for the rate.
func (h *handUps) release(quiet bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inProgress--
	if quiet {
		h.quiet = append(h.quiet, time.Now())
	}
}

// nest answers hu nest with reason, and FIN (jump.md §13), or unknown if
// a REJOIN took its place on a new connection: §13 has no nest after a
// REJOIN. Every answer other than started counts for the rate, but busy,
// which only the rate itself gives and which held no place.
func (h *handUps) nest(hu *stackHandup, reason handup.Reason) {
	if reason != handup.ReasonBusyCode {
		h.release(true)
	}
	if err := h.stack.settle(hu, reason); err != nil {
		h.log.Info("answering a hand-up nest", "err", err)
	}
}

// handedUp is B's session on the stack, and its route through A: the
// route keeps a carrier for B while B runs (§7.5), and is closed when B
// ends.
type handedUp struct {
	s *Session
	// route is nil when the client reaches B directly, from a session on
	// this machine (§14.1), and B's config names no jump host. watch
	// then says to watch this machine's addresses for B.
	route *route
	watch bool
}

func (b *handedUp) run(ctx context.Context, v *stackView) error {
	if b.route != nil {
		b.route.keep(ctx)
		defer b.route.close()
	} else if b.watch {
		// Direct to B: a roam is told to B at once, as for the session
		// that the client started (D21, transport.md §7.4).
		wctx, unwatch := context.WithCancel(ctx)
		defer unwatch()
		if changes, err := addrwatch.Watch(wctx, b.s.Log); err == nil {
			b.s.AddressChanged = changes
		}
	}
	return sessionOnStack{b.s}.run(ctx, v)
}

// close is a B that the stack did not run.
func (b *handedUp) close() {
	b.s.Key.Wipe()
	b.s.Conn.Close()
	if b.route != nil {
		b.route.close()
	}
}

// connectB is §14.1 step 7: the bootstrap of B through l's connection to
// A, as `mosey -J A B` (§7), with a login that the agent sees as a
// forwarded sign through A (§14.2). The Session it gives has not dialled.
func (h *handUps) connectB(ctx context.Context, l *handupLink, b Options) (stackSession, error) {
	if h.local() {
		return h.connectDirect(ctx, b)
	}
	c, err := l.carrierOf()
	if err != nil {
		return nil, fmt.Errorf("the connection to A carries no forwarding: %w", err)
	}
	ft, ok := b.SSH.Transport.(forwardedThrougher)
	if !ok {
		return nil, errors.New("this SSH cannot log in through a forwarded agent")
	}
	j, ok := ft.ForwardedThrough(l.fwd.Bind, l.fwd.Dial).(bootstrap.Jumper)
	if !ok {
		return nil, errors.New("this SSH cannot go through a jump host")
	}
	r := &route{a: h.o.SSH, o: h.o, log: h.log, carrier: c, moved: make(chan struct{}, 1), next: h.nextCarrier}
	b.SSH.Transport = j.Through(r.dialTCP)
	s, err := connect(ctx, b, r, h.colors, h.caps)
	if err != nil {
		r.close()
		return nil, err
	}
	s.AddressChanged = r.moved
	s.handUps = h.forB(b)
	return &handedUp{s: s, route: r}, nil
}

// connectDirect is §14.1 step 7 from a session on this machine: B as
// `mosey B` typed here would reach it, with this client's own agent and
// keys and B's own config, a jump host in it included (§3). A is this
// machine, so a route through A would add a hop and no fact
// [D: Dan, 2026-12-28]. The Session it gives has not dialled.
func (h *handUps) connectDirect(ctx context.Context, b Options) (stackSession, error) {
	ssh, r, err := throughJump(ctx, b, b.SSH)
	if err != nil {
		return nil, err
	}
	b.SSH = ssh
	s, err := connect(ctx, b, r, h.colors, h.caps)
	if err != nil {
		if r != nil {
			r.close()
		}
		return nil, err
	}
	if r != nil {
		s.AddressChanged = r.moved
	}
	s.handUps = h.forB(b)
	return &handedUp{s: s, route: r, watch: r == nil}, nil
}
