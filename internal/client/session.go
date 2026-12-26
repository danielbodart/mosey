package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userinput"
)

// Session is the client after the bootstrap: what Run does once it has a
// credential, and what the end-to-end tests run on netsim.
// Painter draws the screens of a session. render.Renderer is the one for
// a terminal; a GUI client brings its own, so that both draw the same
// screen.Grid from the same session code.
type Painter interface {
	// Render draws g, the newest screen with prediction and any status
	// line over it. g is the caller's: a painter that keeps it past the
	// call keeps a Clone.
	Render(g *screen.Grid) error
	// Invalidate says the next Render must draw everything, not only
	// what changed.
	Invalidate()
	// Enter is called once before the first Render, and Leave once after
	// the last.
	Enter() error
	Leave() error
	// Resize tells it the size it draws at, in cells.
	Resize(cols, rows int)
}

// RemoteMarker is a Painter that shows the client's own remote fact
// (screen.md §8.8). The renderer marks the local terminal with it, and
// moseygui colours its title bar (docs/plans/gui-and-platforms.md §3.1).
type RemoteMarker interface {
	// SetRemote is called once, before the first Render. host is
	// Session.Remote: "" for a session on this machine.
	SetRemote(host string)
}

// markRemote gives p the remote fact, if p shows it.
func markRemote(p Painter, host string) {
	if m, ok := p.(RemoteMarker); ok {
		m.SetRemote(host)
	}
}

// Noticer is a Painter that draws the white bar itself (moseygui): the
// client then gives it R3's notice rather than draw the notice over the
// screen, so the window can put its own notices beside it, such as a
// refused layout file (docs/spec/ui.md §11), and neither covers the
// other.
type Noticer interface {
	// Notice is called each time R3's notice changes: its text, or ""
	// when there is nothing to say. The text is printable ASCII.
	Notice(text string)
}

// JumpMarker is a Painter that shows the jump host the client reached
// the session through, before the session's own host: moseygui's bar
// shows the chain "A › B" (jump.md §7.6, §14.3), and Ctrl+Shift+N opens
// a new window through the same chain (§14.4). The client made both hops
// itself, so both are measured facts [G20 (4)]; nothing the far side
// prints can set them.
type JumpMarker interface {
	// SetJump is called once, before the first Render, with
	// Session.Jump: the zero Jump for a session with no jump host.
	SetJump(j Jump)
}

// Jump is the chain that the client reached a session through: the jump
// host A and the destination B (jump.md §7.6, §14.4).
type Jump struct {
	// Mark is A as the user typed it, for the bar (§7.6): the hop of -J
	// or ProxyJump in normal form, or the destination of the session
	// that handed up. "" is no jump host.
	Mark string
	// Hop is A for a new process (§14.4): A's host as typed, so that
	// A's Host blocks match as before, with the user and the port that
	// the client resolved for A, so that a -l or -p for A, or user@ and
	// :port in its text, still apply. Its Host is "" when A's config
	// did not resolve.
	Hop sshconfig.Hop
	// Options are B's own ssh options as words, for after "--": -F, -l,
	// -p, -i and -o as two words each, then -A or -a, without -J, -o
	// ProxyJump and -o ProxyCommand (sshconfig.OwnArgs). After a hand-up
	// they are only -F, as B's SSH has (§14.1). -F applies to the hop
	// too, as in OpenSSH (ssh.md §3.10).
	Options []string
	// Destination is B as the user typed it, or as the hand-up's request
	// named it (§12.1).
	Destination string
}

// markJump gives p the jump host, if p shows it.
func markJump(p Painter, j Jump) {
	if m, ok := p.(JumpMarker); ok {
		m.SetJump(j)
	}
}

// Layered is a Painter with a surface of its own, a window, that keeps
// one layer for each session of the client's stack (jump.md §14.3): each
// session keeps its own grid, scrollback, search, title and marks, and
// the window shows the top's. The terminal client has no such painter:
// its sessions share the one terminal, through the stack's gate.
type Layered interface {
	Painter
	// Layer is a new layer of the same window, for a session that a
	// hand-up puts on top. It shows nothing until Show.
	Layer() Layered
	// Show makes this layer the one the window shows: its session is
	// the top of the stack now. The window draws the layer's screen in
	// full. The stack calls it under its lock, as it calls every draw, so
	// a draw and a Show never cross.
	Show()
}

// show makes p the shown layer, if p is one.
func show(p Painter) {
	if l, ok := p.(Layered); ok {
		l.Show()
	}
}

// layerOf is a new layer of p's window for a session that a hand-up puts
// on top, or nil, which draws on the terminal, for the terminal client.
func layerOf(p Painter) Painter {
	if l, ok := p.(Layered); ok {
		return l.Layer()
	}
	return nil
}

type Session struct {
	// Conn is the UDP socket, which the transport then owns: a
	// *net.UDPConn in production, a *netsim.Conn in tests.
	Conn       net.PacketConn
	Server     netip.AddrPort
	Credential handshake.Credential
	// Key is the client's one-shot key from the bootstrap. Run wipes it
	// once the handshake is over, whether it succeeded or not.
	Key      *handshake.OneShotKey
	Terminal terminal.Terminal
	Log      *slog.Logger
	// Capabilities is what the local terminal can draw (render.FromEnv),
	// the locale's UTF-8 among it: without it the renderer writes no byte
	// at or above 0x80 (screen.md §8.3). KittyKeys in it also says how
	// keys reach the program (G17): the terminal sends kitty codes itself,
	// or the client translates its xterm bytes.
	Capabilities render.Capabilities
	// Painter, if set, draws the session's screens in place of the
	// renderer on Terminal: a window's painter, for a GUI client (spike
	// S8). Terminal still gives the size, its changes and the keys, and
	// nothing is written to it. Nil draws on Terminal with render.
	Painter Painter
	// Agent, if set, forwards the user's agent: the client offers the
	// agent channel and serves the ones the server opens (agent.md §3).
	// Nil is no agent: the channel is not offered, so none can be opened.
	Agent *agent.Forwarder
	// Predict is when predictive local echo is drawn (D12,
	// prediction.md §11.1); the zero value is predict.Adaptive.
	Predict predict.Mode
	// Name is the session's (D8 R2), for the messages it ends with.
	Name string
	// Destination is the host as the user typed it, localhost for this
	// machine (bootstrap.md §2.2), for the messages; "" names the server by its
	// address.
	Destination string
	// Remote is the host the local terminal is marked remote with
	// (screen.md §8.8): DESTINATION as the user typed it, or "" for
	// `mosey localhost`, a session on this machine. It is the client's own
	// fact; nothing the far side prints can set it.
	Remote string
	// Jump is the chain the session is reached through (route.a and
	// Destination), or the zero Jump for none (jump.md §7.6, §14.3,
	// §14.4). It is the client's own fact too.
	Jump Jump
	// Reconnect, if set, is R3 (bootstrap.md §9.2.2): after
	// ReconnectAfter of silence the session calls it, in the background,
	// for a fresh bootstrap that resumes this same session naming holder,
	// the credential its transport was made with, and dials what it
	// returns. It must never ask the user anything. Its errors
	// ErrSessionGone and *TakenOverError end the session; any other is
	// tried again after the backoff. Nil is no reconnect.
	Reconnect func(ctx context.Context, holder [8]byte) (*Reattach, error)
	// CloseIfIdle, if set, is called when the client detaches cleanly on
	// ctx cancellation or terminal EOF (local -close-if-idle), with the
	// session id and the current link's credential id.
	CloseIfIdle func(sid [16]byte, cred [8]byte)
	// Jumped says that Conn is a flow through a jump host (jump.md
	// §7.3): the client offers the feature jumped, and a server that
	// does not answer with it fails the handshake, because its packets
	// would not fit through the jump host.
	Jumped bool
	// AddressChanged, if set, reports that one of this machine's
	// addresses changed (addrwatch.Watch). Each report makes the current
	// transport send at once, so the server starts to validate the new
	// path without waiting for SSP's next datagram (D21, transport.md
	// §7.4). Nil, or closed, is no watcher.
	AddressChanged <-chan struct{}
	// Surfaces, if set, shows the UI state: the hello offers the channel
	// type ui, and when the server answers with it the session runs the
	// UI's own SSP endpoint beside the terminal's, on the connection's one
	// chaff grid (ui.md §3.8). A client offers ui only with a renderer
	// [G20 (10)], so nil, the terminal client's, offers no ui (ui.md §9).
	Surfaces SurfacePainter

	// handUps, if set, serves the hand-ups that proto asks this session
	// for (jump.md §14): the session is on a stack, so its connection
	// offers handup, and direct-tcp and direct-udp, on which the client
	// reaches B through this host.
	handUps *handUps

	// view, if set, is this session's place on a client's stack
	// (jump.md §14.3, sessionOnStack): Terminal is the view, and the
	// painter draws through its gate, so only the top reaches the
	// terminal.
	view *stackView
}

// Reattach is what one R3 try's bootstrap gives: a new socket and
// credential for the same session, a fresh one-shot key, and the agent
// forwarding that login set up, or nil.
type Reattach struct {
	Conn       net.PacketConn
	Server     netip.AddrPort
	Credential handshake.Credential
	Key        *handshake.OneShotKey
	Agent      *agent.Forwarder
}

// R3's timing (bootstrap.md §9.2.2, PLAN O13).
const (
	// ReconnectAfter is how long the client hears nothing authentic before
	// it starts resuming its own session over SSH [D: five of D11's 3 s
	// heartbeats; the server's SilentAfter is the same].
	ReconnectAfter = 15 * time.Second
	// ReconnectTry bounds one try, its bootstrap and its handshake [D:
	// twice the credential TTL, the longest a healthy try can need].
	ReconnectTry = 60 * time.Second
	// reconnectFirst and reconnectMax are the backoff between failed
	// tries: 2 s, doubling, at most 60 s [D: a try is one SSH login; 60 s
	// keeps a day-long outage to about 1440 of them, and a working
	// session at most a minute after the network returns].
	reconnectFirst = 2 * time.Second
	reconnectMax   = 60 * time.Second
)

// reconnectBackoff is the wait after the n-th failed try (from 0).
func reconnectBackoff(n int) time.Duration {
	d := reconnectFirst
	for range n {
		if d >= reconnectMax/2 {
			return reconnectMax
		}
		d *= 2
	}
	return d
}

// transport.Conn must be an ssp.Chaffer: NewEndpoint only chaffs over
// Datagrams that are, and would otherwise quietly send no cover traffic,
// switching D11's hiding of keystroke timing off (ssp.md §9.1.4).
var _ ssp.Chaffer = (*transport.Conn)(nil)

// Run handshakes, then runs SSP and draws until the server ends the session
// (its shell exited; Run returns nil), ctx is done or the terminal's input
// ends (*DetachedError: the session runs on for a resume), the session
// fails, or another client takes it over (*TakenOverError). Unless the
// server ended it, Run tells the server this client is going before it
// returns.
//
// The terminal goes raw only once the handshake is done, and is restored
// on every way out.
func (s *Session) Run(ctx context.Context) error {
	log := s.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if err := ctx.Err(); err != nil {
		// Told to go (SIGHUP, SIGTERM) before the handshake: starting one
		// now could leave the server holding a client that will never
		// speak, and only an END, which needs the handshake's keys, would
		// free it before SilentAfter.
		return err
	}
	if s.handUps != nil {
		// A hand-up's route through this session waits for the next
		// connection, until the session ends (jump.md §7.5).
		defer s.handUps.end()
	}
	conn, err := dial(ctx, log, s.Conn, s.Server, s.Destination, &s.Credential, s.Key, s.offer(s.Agent != nil))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	first := s.newLink(ctx, conn, s.Agent, log)

	if err := s.Terminal.Raw(); err != nil {
		// Most often the window closed while the session was coming up.
		// Leave as any detach does: -close-if-idle's check, then END, so
		// the server neither keeps the session as attached until
		// SilentAfter nor keeps an idle shell nobody will come back to.
		if s.CloseIfIdle != nil {
			s.CloseIfIdle(s.Credential.SessionID, first.holder)
		}
		first.end(transport.EndDetached)
		first.retire()
		return fail(err, "putting the terminal in raw mode: %v", err)
	}
	defer s.Terminal.Restore()

	paint := s.Painter
	if paint == nil {
		paint = render.New(s.Terminal, s.Capabilities)
	}
	marked := false
	if s.view != nil {
		if _, layered := paint.(Layered); layered {
			// A window's layer takes its marks before the gate shows it,
			// so no frame draws a hand-up's B with an empty bar: the bar
			// is the measured chain [G20 (4)], and a hidden layer keeps
			// the marks in its own view (jump.md §14.3). No other
			// session has this layer yet, so the gate's lock is not
			// needed.
			markRemote(paint, s.Remote)
			markJump(paint, s.Jump)
			marked = true
		}
		paint = s.view.gate(paint)
	}
	if !marked {
		markRemote(paint, s.Remote)
		markJump(paint, s.Jump)
	}
	if cols, rows, err := s.Terminal.Size(); err == nil {
		// The renderer clips to the local size (screen.md §8.3); after
		// this, the loop tells it of every change.
		paint.Resize(cols, rows)
	}
	l := &loop[*userinput.Stream, *screen.Grid]{
		paint:          paint,
		term:           s.Terminal,
		log:            log,
		reconnectAfter: ReconnectAfter,
		backoff:        reconnectBackoff,
		// A window (Painter) encodes kitty codes itself, as a terminal
		// with kitty keys does once the renderer sets the flags (G17).
		keys:        &gridKeys{local: s.Painter != nil || s.Capabilities.KittyKeys},
		addrChanged: s.AddressChanged,
	}
	l.adopt(first)
	if s.Reconnect != nil {
		l.reconnect = s.reconnect(log)
		l.status = statusLine
		// s.Painter, not paint: the view's gate wraps it.
		if n, ok := s.Painter.(Noticer); ok {
			l.notify = n.Notice
		}
	}
	err = l.run(ctx)
	if errors.Is(err, errSessionEnded) {
		l.retire()
		return nil
	}
	if err == nil && s.CloseIfIdle != nil {
		s.CloseIfIdle(s.Credential.SessionID, l.holder)
	}
	// This client is going away, or failed: tell the server, which keeps
	// the session for a resume (bootstrap.md §9.3). A revoked connection
	// is already closed, and End does nothing.
	l.end(transport.EndDetached)
	l.retire()
	var taken *TakenOverError
	if errors.As(err, &taken) {
		taken.Name = s.Name
	}
	if errors.Is(err, ErrSessionGone) {
		return &GoneError{Name: s.Name}
	}
	if err == nil {
		return &DetachedError{Name: s.Name}
	}
	return err
}

// newLink is everything the loop runs over conn: the agent's channels if
// it carries them, the SSP endpoint, the input stream it sends, and
// prediction, each from scratch (ssp.md §1.3).
func (s *Session) newLink(ctx context.Context, conn *transport.Conn, fwd *agent.Forwarder, log *slog.Logger) link[*userinput.Stream, *screen.Grid] {
	lctx, stop := context.WithCancel(ctx)
	agentOK := fwd != nil && conn.Carries(handshake.ChannelAgent)
	if fwd != nil && !agentOK {
		log.Warn("the server does not forward an agent")
	}
	// The server opens the agent's channels and the handup streams
	// (agent.md §3, jump.md §13); the client opens direct-tcp and
	// direct-udp on the same mux, for a hand-up's B (§7).
	handsUp := s.handUps != nil && conn.Carries(handshake.ChannelHandup)
	if agentOK || handsUp {
		var hl *handupLink
		accept := func(ctx context.Context, r channel.Request) (channel.Accepted, error) {
			switch {
			case agentOK && r.Type == uint8(handshake.ChannelAgent):
				return fwd.Accept(ctx, r)
			case hl != nil && r.Type == uint8(handshake.ChannelHandup):
				return hl.accept(ctx, r)
			}
			return channel.Accepted{}, channel.ErrRefused
		}
		mux := channel.NewMux(conn, channel.Config{Role: channel.Client, Accept: accept, Log: log})
		if handsUp {
			linkFwd := fwd
			if !agentOK {
				linkFwd = nil
			}
			hl = &handupLink{h: s.handUps, view: s.view, conn: conn, mux: mux, fwd: linkFwd, jumped: s.Jumped || conn.Jumped()}
			s.handUps.setLink(hl)
		}
		go mux.Run(lctx)
	}
	// One stream: the loop appends to it and hands it to Set, and the
	// endpoint starts from the same empty version 0 (ssp.md §10.1).
	input := userinput.NewStream()
	// The owners' bounds, not copies (architecture.md §4): the largest
	// payload the transport carries, and the largest screen diff the
	// server can make at the D23 clamp (screen.md §5.12).
	//
	// The link is local when the server's address is loopback: then no
	// datagram leaves this machine, and SSP drops D11's network timing and
	// the chaff (ssp.md §6.2.1). The address is the client's own: a
	// loopback one is used only when the destination itself is loopback
	// (bootstrap.md §7.2), so a far host cannot make a remote session local.
	// Through a jump host it is never local, and the payload is smaller
	// (jump.md §7.3, ssp.md §3): both come from the connection.
	//
	// The connection's SSP channels share one chaff grid (ssp.md §9.1.4,
	// ui.md §3.3), so each tick sends one datagram, the terminal's first.
	local := !conn.Jumped() && conn.Peer().Addr().Unmap().IsLoopback()
	grid := ssp.NewGrid(conn, ssp.Client, local)
	ep := ssp.NewEndpoint(conn, ssp.Config{
		Role:           ssp.Client,
		MaxPayload:     conn.MaxPayload(),
		FrameOverhead:  transport.FrameOverhead,
		MaxRemoteBytes: screen.MaxDiff,
		Local:          local,
		Grid:           grid,
	}, input.Clone(), screen.FromServer())
	var endpoints syncer[*userinput.Stream, *screen.Grid] = ep
	var drew func(*screen.Grid)
	if conn.Carries(handshake.ChannelUI) {
		// The UI's endpoint (ui.md §3.8): its own SSP instance over the
		// connection's UI frames, beside the terminal's. Prediction, the
		// renderer and the white bar stay on the terminal's endpoint. The
		// connection carries ui only if the hello offered it, so
		// s.Surfaces is set (§3.4). As with the input stream, the client
		// keeps the event stream it appends to, and the endpoint starts
		// from a clone of the same empty version 0.
		events := a2ui.NewEvents()
		ui := ssp.NewEndpoint(conn.UI(), ssp.Config{
			Role:           ssp.Client,
			MaxPayload:     conn.MaxPayload(),
			FrameOverhead:  transport.FrameOverhead,
			MaxRemoteBytes: a2ui.MaxUIDiff,
			Local:          local,
			Grid:           grid,
			Channel:        ssp.UI,
			// The events can hold an obscured value (ui.md §5.6).
			Secret: true,
		}, events.Clone(), a2ui.NewSurfaces())
		first := newFirstScreen()
		drew = first.drew
		endpoints = withUI[*userinput.Stream, *screen.Grid]{
			syncer: ep,
			ui:     &uiChannel{ep: ui, events: events, paint: s.Surfaces, screen: first.ready, log: log},
		}
	}
	engine := predict.New(predict.Config{Mode: s.Predict})
	began := time.Now()
	return link[*userinput.Stream, *screen.Grid]{
		sync:    endpoints,
		input:   input,
		events:  conn.Events(),
		paused:  func() bool { return pendingInput(ep, input) >= userinput.MaxPendingInput },
		predict: engine,
		rtt:     func() time.Duration { return ep.Stats().SRTT },
		heard: func() time.Time {
			if h := ep.Stats().LastHeard; h.After(began) {
				return h
			}
			return began
		},
		holder: conn.CredentialID(),
		retire: func() {
			stop()
			conn.Close()
			log.Info("prediction", "mode", s.Predict, "stats", fmt.Sprintf("%+v", engine.Stats()))
		},
		end:   func(r transport.EndReason) { conn.End(r) },
		moved: conn.LocalAddressChanged,
		drew:  drew,
	}
}

// reconnect is the loop's R3 try (bootstrap.md §9.2.2): Session.Reconnect's
// bootstrap, then, unless the old link has been heard meanwhile, the
// handshake, all within ReconnectTry.
func (s *Session) reconnect(log *slog.Logger) func(context.Context, [8]byte, func() bool) (link[*userinput.Stream, *screen.Grid], error) {
	return func(ctx context.Context, holder [8]byte, ok func() bool) (link[*userinput.Stream, *screen.Grid], error) {
		tctx, cancel := context.WithTimeout(ctx, ReconnectTry)
		defer cancel()
		r, err := s.Reconnect(tctx, holder)
		if err != nil {
			return link[*userinput.Stream, *screen.Grid]{}, err
		}
		if !ok() {
			r.Key.Wipe()
			clear(r.Credential.PSK[:])
			r.Conn.Close()
			return link[*userinput.Stream, *screen.Grid]{}, errAbandoned
		}
		conn, err := dial(tctx, log, r.Conn, r.Server, s.Destination, &r.Credential, r.Key, s.offer(r.Agent != nil))
		if err != nil {
			return link[*userinput.Stream, *screen.Grid]{}, err
		}
		return s.newLink(ctx, conn, r.Agent, log), nil
	}
}

// offer is what the session's hello offers (transport.md §3.6): the
// terminal; the agent channel when the client forwards one; on a stack,
// handup, and direct-tcp and direct-udp, which a hand-up needs (jump.md
// §12.2 step 2, §13); ui with a SurfacePainter (ui.md §3.4, §9); and the
// feature jumped
// through a jump host (§7.3).
func (s *Session) offer(agent bool) transport.Offer {
	o := transport.Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal}, Jumped: s.Jumped}
	if agent {
		o.Channels = append(o.Channels, handshake.ChannelAgent)
	}
	if s.handUps != nil {
		o.Channels = append(o.Channels, handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelHandup)
	}
	if s.Surfaces != nil {
		o.Channels = append(o.Channels, handshake.ChannelUI)
	}
	return o
}

// dial runs the handshake (bootstrap.md §7.3) within the credential's
// life: after CredentialTTL the server has forgotten it anyway, with the
// hello's offer.
func dial(ctx context.Context, log *slog.Logger, pc net.PacketConn, server netip.AddrPort, dest string, cred *handshake.Credential, key *handshake.OneShotKey, offer transport.Offer) (*transport.Conn, error) {
	// Nothing needs the key or the PSK once the handshake is over, however
	// it went: a resume makes new ones (D8).
	defer key.Wipe()
	defer clear(cred.PSK[:])
	dctx, cancel := context.WithTimeout(ctx, handshake.CredentialTTL)
	defer cancel()
	log.Info("dialling", "server", server)
	jumped := offer.Jumped
	conn, err := transport.DialWith(dctx, pc, server, *cred, key, offer, log)
	if err == nil {
		log.Info("connected", "server", server)
		return conn, nil
	}
	// With no connection to own it, the socket is still ours to close;
	// closing it twice, if Dial already did, is harmless.
	pc.Close()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	host := dest
	if host == "" {
		host = server.String()
	}
	if errors.Is(err, handshake.ErrNotJumped) {
		// B would send packets that do not fit through A (jump.md §7.3,
		// §9).
		return nil, fail(err, "%s's mosey is older and cannot be reached through a jump host", host)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		if jumped {
			// B's UDP goes through the jump host, so no port of the
			// client's can be the cause.
			return nil, fail(err, "no reply from %s through the jump host", host)
		}
		return nil, fail(err, "no reply from %s over UDP: is UDP port %d open?", server, server.Port())
	}
	var ve *handshake.IncompatibleVersionError
	if errors.As(err, &ve) {
		// D8 V1: one number each side, both named (transport.md §3.6).
		return nil, fail(err, "%s's mosey speaks handshake protocol %d; this mosey speaks %d", host, ve.Remote, ve.Local)
	}
	if errors.Is(err, handshake.ErrHelloRefused) {
		// A critical hello element the server does not know
		// (transport.md §3.6, versioning.md §3).
		return nil, fail(err, "%s's mosey refused this client's hello: it is older and cannot do what was asked", host)
	}
	return nil, fail(err, "connecting to %s over UDP: %v", server, err)
}

// pendingInput is the encoded size of the input the server has not yet
// consumed (ssp.md §10.1): from the lesser of the screen's InputConsumed
// and the length of the stream the server has acknowledged, so a server
// that overstates what it consumed cannot make the next diff any bigger.
func pendingInput(ep *ssp.Endpoint[*userinput.Stream, *screen.Grid], input *userinput.Stream) int {
	g, _ := ep.Remote()
	acked, _ := ep.Acked()
	return pendingSince(input, g.InputConsumed, acked.Len())
}

// pendingSince is pendingInput's arithmetic: the encoded size of input from
// the lesser of consumed and ackedLen.
func pendingSince(input *userinput.Stream, consumed, ackedLen uint64) int {
	return input.EncodedSince(min(consumed, ackedLen))
}

// statusLine is g with text over its top row, in reverse video and padded
// to the row's width: R3's notice (loop.status), drawn as part of the
// screen so the renderer's diff puts the row back when it goes. The text
// is printable ASCII (reconnectNotice), one cell a byte; the whole row is
// replaced, so no wide character is left half covered.
func statusLine(g *screen.Grid, text string) *screen.Grid {
	if g == nil {
		return nil
	}
	cols, rows := g.Size()
	if cols == 0 || rows == 0 {
		return g
	}
	v := g.Clone()
	st := screen.Style{Attrs: screen.Reverse}
	for x := range cols {
		c := screen.Cell{Width: 1, Style: st}
		if x < len(text) {
			c.Text = text[x : x+1]
		}
		v.SetCell(x, 0, c)
	}
	return v
}
