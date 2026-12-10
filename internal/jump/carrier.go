package jump

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/transport"
)

const (
	// JumpKeepalive is how long the client sends nothing on a jump
	// connection before it sends KEEPALIVE(answer requested): a jump
	// connection has no SSP, so it has no heartbeat of its own (jump.md
	// §5.3) [P §2.3, D11: the SSP heartbeat].
	JumpKeepalive = 3 * time.Second
	// SilentAfter is how long the client hears nothing authentic from A
	// before it counts the carrier silent and ends it, so that its flows
	// move to a new one (jump.md §5.3, §7.5) [D: bootstrap.md §9.2's
	// SilentAfter, five of D11's 3 s heartbeats].
	SilentAfter = 15 * time.Second
	// flowQueue is how many of a flow's datagrams wait for its reader;
	// more are dropped, as a full socket buffer drops them (jump.md §4.5)
	// [choice: as the transport's datagramQueue, sized for 1200-byte
	// bodies].
	flowQueue = 64
)

// jumpChannels is a jump hello's channel types: no terminal, no agent
// (jump.md §5.1, §5.2).
var jumpChannels = []handshake.ChannelType{handshake.ChannelDirectTCP, handshake.ChannelDirectUDP}

// ErrSilent is why a carrier ended when nothing authentic came from A for
// SilentAfter (jump.md §5.3).
var ErrSilent = errors.New("jump: nothing heard from the jump host")

// Carrier is the client's connection to A that carries B's traffic
// (jump.md §2, §5): for -J, a jump connection. It opens direct-tcp streams
// for B's SSH and direct-udp flows for B's UDP, and hands each DATAGRAM
// frame from A to its flow. It sends a keepalive when it has sent nothing
// for JumpKeepalive, and ends itself when A has been silent for
// SilentAfter; a flow on it then waits for a Move to another carrier.
type Carrier struct {
	conn *transport.Conn
	mux  *channel.Mux
	log  *slog.Logger
	// name is A as the user typed it, for the words of a refusal (jump.md
	// §4.3, §9).
	name string
	// shared says that the connection and its mux are their owner's: a
	// carrier made by Over. It neither ends nor closes them.
	shared bool

	mu       sync.Mutex
	flows    map[uint16]*Flow
	lastSent time.Time
	err      error

	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
	ran    sync.WaitGroup
}

// Connect runs the handshake with A's jump session at addr, over pc, with a
// jump hello: direct-tcp and direct-udp, no terminal and no agent (jump.md
// §5.1, §5.2). The carrier then owns pc. name is A as the user typed it.
// A hello from A without both types fails with handshake.ErrNoForwarding
// (jump.md §9).
func Connect(ctx context.Context, pc net.PacketConn, addr netip.AddrPort, cred handshake.Credential, key *handshake.OneShotKey, name string, log *slog.Logger) (*Carrier, error) {
	conn, err := transport.DialWith(ctx, pc, addr, cred, key, transport.Offer{Channels: jumpChannels}, log)
	if err != nil {
		return nil, err
	}
	c, err := NewCarrier(conn, name, log)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

// NewCarrier runs a carrier over conn, a jump connection to A that Connect or
// the caller made, and owns it from here.
func NewCarrier(conn *transport.Conn, name string, log *slog.Logger) (*Carrier, error) {
	if !conn.Carries(handshake.ChannelDirectTCP) || !conn.Carries(handshake.ChannelDirectUDP) {
		return nil, handshake.ErrNoForwarding
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Carrier{conn: conn, log: log, name: name, flows: map[uint16]*Flow{},
		lastSent: time.Now(), cancel: cancel, done: make(chan struct{})}
	// The server never opens a stream on a jump connection: it would be
	// direct-tcp or direct-udp, which only the client opens (jump.md
	// §4.1). A nil Accept refuses every one.
	c.mux = channel.NewMux(sending{conn, c}, channel.Config{Role: channel.Client, Log: log})
	c.ran.Add(3)
	go func() {
		defer c.ran.Done()
		c.end(c.mux.Run(ctx))
	}()
	go func() {
		defer c.ran.Done()
		c.end(c.receive(ctx))
	}()
	go func() {
		defer c.ran.Done()
		c.end(c.keep(ctx))
	}()
	return c, nil
}

// Over is a carrier over conn, a terminal connection to A whose owner,
// the client's session on A, runs mux: for a hand-up, the carrier is the
// connection that exists (jump.md §2, §10). It sends no keepalive, since
// A's SSP heartbeat already passes every 3 s, and it does not count A
// silent, since the session does that and R3 replaces its connection
// (bootstrap.md §9.2.2). The carrier ends when the mux stops or the
// connection's datagrams end, so its flows wait for a Move, as on a -J
// carrier (§7.5).
//
// Close does nothing to the connection: the session owns it, and every
// hand-up on it shares the one carrier, since only one reader may take
// its DATAGRAM frames.
func Over(conn *transport.Conn, mux *channel.Mux, name string, log *slog.Logger) (*Carrier, error) {
	if !conn.Carries(handshake.ChannelDirectTCP) || !conn.Carries(handshake.ChannelDirectUDP) {
		return nil, handshake.ErrNoForwarding
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Carrier{conn: conn, mux: mux, log: log, name: name, shared: true, flows: map[uint16]*Flow{},
		lastSent: time.Now(), cancel: cancel, done: make(chan struct{})}
	c.ran.Add(2)
	go func() {
		defer c.ran.Done()
		c.end(c.receive(ctx))
	}()
	go func() {
		defer c.ran.Done()
		select {
		case <-ctx.Done():
			c.end(nil)
		case <-mux.Done():
			c.end(channel.ErrClosed)
		}
	}()
	return c, nil
}

// sending is the carrier's connection as its mux sees it: each CHANNEL
// frame sent counts as something sent, for the keepalive.
type sending struct {
	*transport.Conn
	c *Carrier
}

func (s sending) SendChannel(body []byte) error {
	s.c.sent()
	return s.Conn.SendChannel(body)
}

func (c *Carrier) sent() {
	c.mu.Lock()
	c.lastSent = time.Now()
	c.mu.Unlock()
}

// end ends the carrier once, for err: the first of its loops to stop
// says why.
func (c *Carrier) end(err error) {
	c.once.Do(func() {
		if err == nil {
			err = net.ErrClosed
		}
		c.mu.Lock()
		c.err = err
		c.flows = map[uint16]*Flow{}
		c.mu.Unlock()
		c.log.Info("the jump connection ended", "why", err)
		c.cancel()
		// Its mux then stops, and each flow's stream fails, so each flow
		// is lost until it moves. A shared connection is its owner's to
		// end: it has ended already, or its mux has.
		if !c.shared {
			c.conn.Close()
		}
		close(c.done)
	})
}

// receive hands each DATAGRAM frame from A to its flow (jump.md §4.5). A
// frame for a flow that is not open here is dropped.
func (c *Carrier) receive(ctx context.Context) error {
	for {
		id, p, err := c.conn.RecvDatagram(ctx)
		if err != nil {
			return err
		}
		c.mu.Lock()
		f := c.flows[id]
		c.mu.Unlock()
		if f != nil {
			f.deliver(c, p)
		}
	}
}

// keep sends KEEPALIVE(answer requested) once nothing has been sent for
// JumpKeepalive, and ends the carrier once nothing authentic has come
// from A for SilentAfter (jump.md §5.3).
func (c *Carrier) keep(ctx context.Context) error {
	start := time.Now()
	t := time.NewTimer(JumpKeepalive)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := time.Now()
		heard := c.conn.LastHeard()
		if heard.IsZero() {
			// Connect returns only once A has confirmed, so this is a
			// connection the caller made: count from the start.
			heard = start
		}
		if now.Sub(heard) >= SilentAfter {
			c.log.Info("nothing heard from the jump host", "for", now.Sub(heard).Round(time.Millisecond))
			return ErrSilent
		}
		c.mu.Lock()
		if now.Sub(c.lastSent) >= JumpKeepalive {
			c.lastSent = now
			c.mu.Unlock()
			c.conn.Keepalive()
		} else {
			c.mu.Unlock()
		}
		c.mu.Lock()
		next := c.lastSent.Add(JumpKeepalive)
		c.mu.Unlock()
		if silent := heard.Add(SilentAfter); silent.Before(next) {
			next = silent
		}
		t.Reset(max(time.Until(next), time.Millisecond))
	}
}

// Done is closed once the carrier has ended: A ended it, it failed, it
// was silent for SilentAfter, or Close was called. Err then says why.
func (c *Carrier) Done() <-chan struct{} { return c.done }

// Err is why the carrier ended, or nil while it runs.
func (c *Carrier) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close tells A that the jump connection is over, so its jump session
// ends at once rather than after JumpIdle (jump.md §5.3), and ends the
// carrier. It waits for the carrier's loops. On a carrier made by Over it
// does nothing: the connection and the carrier are the session's.
func (c *Carrier) Close() error {
	if c.shared {
		return nil
	}
	select {
	case <-c.done:
	default:
		c.conn.End(transport.EndDetached)
		c.end(net.ErrClosed)
	}
	c.ran.Wait()
	return nil
}

// LocalAddressChanged tells A at once that this client's address changed,
// so A validates the new path (D21, jump.md §5.4). B's connection is not
// told: B sees only A's flow socket (§7.4).
func (c *Carrier) LocalAddressChanged() { c.conn.LocalAddressChanged() }

// RefusedError is A's refusal of a direct-tcp or direct-udp stream, in
// the client's words for each RESET reason (jump.md §4.3, §9).
type RefusedError struct {
	// Jump is A, and Host and Port the destination, as the user named
	// them.
	Jump, Host string
	Port       uint16
	Reason     channel.Reason
}

func (e *RefusedError) Error() string {
	hp := net.JoinHostPort(e.Host, fmt.Sprint(e.Port))
	switch e.Reason {
	case channel.ReasonNoHost:
		return fmt.Sprintf("%s cannot find %s", e.Jump, e.Host)
	case channel.ReasonForbidden:
		return fmt.Sprintf("%s may not connect to %s", e.Jump, hp)
	case channel.ReasonConnectRefused:
		return fmt.Sprintf("%s refused the connection from %s", hp, e.Jump)
	case channel.ReasonUnreachable:
		return fmt.Sprintf("%s cannot reach %s", e.Jump, hp)
	case channel.ReasonLimit:
		return fmt.Sprintf("%s has too many forwards in progress", e.Jump)
	case channel.ReasonUnavailable:
		return fmt.Sprintf("%s could not start its forward role", e.Jump)
	}
	return fmt.Sprintf("%s refused to forward to %s: %v", e.Jump, hp, e.Reason)
}

// open opens a stream of typ to host and port, and says a refusal in the
// client's words.
func (c *Carrier) open(ctx context.Context, typ uint8, host string, port uint16) (*channel.Stream, error) {
	s, err := c.mux.Open(ctx, channel.Request{Type: typ, Host: host, Port: port})
	var re *channel.ResetError
	switch {
	case err == nil:
		return s, nil
	case errors.As(err, &re) && re.Remote:
		return nil, &RefusedError{Jump: c.name, Host: host, Port: port, Reason: re.Reason}
	case errors.Is(err, channel.ErrClosed):
		if cerr := c.Err(); cerr != nil {
			return nil, fmt.Errorf("the connection to %s has ended: %w", c.name, cerr)
		}
	}
	return nil, err
}

// DialTCP opens a direct-tcp stream to host and port, which A connects
// (jump.md §4.4), and returns it as a net.Conn. It returns once A has
// connected: an ACCEPT means "connected" (§4.3). ctx bounds the wait.
func (c *Carrier) DialTCP(ctx context.Context, host string, port uint16) (*Conn, error) {
	s, err := c.open(ctx, channel.TypeDirectTCP, host, port)
	if err != nil {
		return nil, err
	}
	return NewConn(s), nil
}

// OpenFlow opens a direct-udp flow to B (jump.md §4.5, §7.2): to reached,
// the address the SSH stream that carried B's launcher reached, and the
// credential line's port. line is the line's addr, which B supplies: it is
// never used, and is only logged when it is not reached. A hostile B
// could otherwise point the flow at any UDP service that A reaches.
func (c *Carrier) OpenFlow(ctx context.Context, reached netip.Addr, port uint16, line netip.Addr) (*Flow, error) {
	if !reached.IsValid() {
		return nil, errors.New("jump: no address that the SSH stream reached")
	}
	reached = reached.Unmap()
	if line.IsValid() && line.Unmap() != reached {
		c.log.Warn("not sending B's UDP where B said", "said", line, "using", reached)
	}
	f := &Flow{to: netip.AddrPortFrom(reached, port), q: make(chan []byte, flowQueue),
		closed: make(chan struct{}), wake: make(chan struct{}, 1)}
	if err := f.attach(ctx, c); err != nil {
		return nil, err
	}
	return f, nil
}

// add makes f the flow of stream id here, unless the carrier has ended.
func (c *Carrier) add(id uint16, f *Flow) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return false
	}
	c.flows[id] = f
	return true
}

// remove forgets the flow of id, if it is still f.
func (c *Carrier) remove(id uint16, f *Flow) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flows[id] == f {
		delete(c.flows, id)
	}
}

// sendDatagram sends one of a flow's datagrams to A in a DATAGRAM frame.
func (c *Carrier) sendDatagram(id uint16, p []byte) error {
	c.sent()
	return c.conn.SendDatagram(id, p)
}
