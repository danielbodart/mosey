package jump

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/wire"
)

// The client's side of a jump host (jump.md §5, §7) on netsim in a
// synctest bubble (D18): a client, A and B, and a fourth host on A's
// network that a hostile B might point a flow at. The client reaches only
// A; A reaches B and the fourth host. A runs what proto runs for a jump
// session (internal/server's JumpSession): a transport listener that
// offers only direct-tcp and direct-udp, a channel mux, and a Server whose
// Dial stands in for the forward role.

var (
	clientIP = netip.MustParseAddr("192.0.2.1")
	aAddr    = netip.MustParseAddrPort("198.51.100.1:60001")
	aIP      = aAddr.Addr()
	bIP      = netip.MustParseAddr("10.1.0.2")
	bAddr    = netip.AddrPortFrom(bIP, 60002)
	otherIP  = netip.MustParseAddr("10.1.0.3")
	// names is A's resolver: the names a direct-tcp OPEN may carry.
	names = map[string]netip.Addr{"b.internal": bIP, "other.internal": otherIP}
)

// world is the four hosts, A's jump session and B's terminal server.
type world struct {
	t                    *testing.T
	n                    *netsim.Network
	client, a, b, other  *netsim.Host
	toA, fromA           *netsim.Link
	credsA, credsB       *handshake.Credentials
	bListener            *transport.Listener
	cancel               context.CancelFunc
	wg                   sync.WaitGroup
	mu                   sync.Mutex
	requests             []channel.Request
	aConns               []*transport.Conn
	largestAB, nextLocal int
	// nextFlowPort is the port of A's next flow socket. Each is new, as
	// the kernel's ephemeral ports mostly are, so that B can tell a moved
	// flow from the old one.
	nextFlowPort uint16
	// tcpRefusal, when set, is A's answer to every direct-tcp OPEN.
	tcpRefusal error
	// flowSocks are A's flow sockets, in the order the flows opened.
	flowSocks []*netsim.Conn
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, n: netsim.New(11), credsA: handshake.NewCredentials(nil), credsB: handshake.NewCredentials(nil), nextLocal: 40000}
	w.client, w.a, w.b, w.other = w.n.NewHost("client"), w.n.NewHost("a"), w.n.NewHost("b"), w.n.NewHost("other")
	p := netsim.LinkParams{Delay: 15 * time.Millisecond}
	w.toA, w.fromA = w.n.Connect(w.client, w.a, p), w.n.Connect(w.a, w.client, p)
	ab, ba := w.n.Connect(w.a, w.b, p), w.n.Connect(w.b, w.a, p)
	w.n.Connect(w.a, w.other, p)
	w.n.Connect(w.other, w.a, p)
	w.n.Trace = func(ev netsim.TraceEvent) {
		if ev.Link == ab.Name() || ev.Link == ba.Name() {
			w.mu.Lock()
			w.largestAB = max(w.largestAB, ev.Size)
			w.mu.Unlock()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel

	l := transport.ListenOffering(mustGet(w.a.Listen(aAddr))(t), w.credsA, jumpChannels, nil)
	w.wg.Go(func() {
		for {
			c, err := l.Accept(ctx)
			if err != nil {
				return
			}
			w.mu.Lock()
			w.aConns = append(w.aConns, c)
			w.mu.Unlock()
			sv := &Server{Datagrams: c, Dial: w.forward}
			m := channel.NewMux(c, channel.Config{Role: channel.Server, Accept: sv.Accept})
			w.wg.Go(func() { sv.Run(ctx) })
			w.wg.Go(func() { m.Run(ctx) })
		}
	})
	w.bListener = transport.Listen(mustGet(w.b.Listen(bAddr))(t), w.credsB, nil)
	t.Cleanup(func() {
		cancel()
		l.Close()
		w.bListener.Close()
		w.n.Close()
		w.wg.Wait()
	})
	return w
}

// mustGet is a test's value, or its failure.
func mustGet[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// forward is A's forward role: it resolves the name with A's resolver,
// and for direct-udp connects a socket on A to the destination. For
// direct-tcp it gives one end of a pipe, which says hello.
func (w *world) forward(ctx context.Context, r channel.Request) (Dialed, error) {
	w.mu.Lock()
	w.requests = append(w.requests, r)
	refusal := w.tcpRefusal
	w.mu.Unlock()
	to, err := netip.ParseAddr(r.Host)
	if err != nil {
		var ok bool
		if to, ok = names[r.Host]; !ok {
			return Dialed{}, &channel.ResetError{Reason: channel.ReasonNoHost}
		}
	}
	if r.Type == channel.TypeDirectTCP {
		if refusal != nil {
			return Dialed{}, refusal
		}
		ours, theirs := net.Pipe()
		w.wg.Go(func() {
			theirs.Write([]byte("SSH-2.0-B\r\n"))
			io.Copy(io.Discard, theirs)
			theirs.Close()
		})
		return Dialed{Conn: ours, Reached: to}, nil
	}
	w.mu.Lock()
	w.nextFlowPort++
	port := 50000 + w.nextFlowPort
	w.mu.Unlock()
	sock, err := w.a.Listen(netip.AddrPortFrom(aIP, port))
	if err != nil {
		return Dialed{}, err
	}
	w.mu.Lock()
	w.flowSocks = append(w.flowSocks, sock)
	w.mu.Unlock()
	return Dialed{Conn: &connected{c: sock, to: netip.AddrPortFrom(to, r.Port)}, Reached: to}, nil
}

// connected is a netsim socket used as a connected UDP socket is: it
// takes datagrams only from its destination (jump.md §4.5).
type connected struct {
	c  *netsim.Conn
	to netip.AddrPort
}

func (k *connected) Read(p []byte) (int, error) {
	for {
		n, from, err := k.c.ReadFromAddrPort(p)
		if err != nil || from == k.to {
			return n, err
		}
	}
}
func (k *connected) Write(p []byte) (int, error) { return k.c.WriteToAddrPort(p, k.to) }
func (k *connected) Close() error                { return k.c.Close() }

// carrier makes a jump connection to A from a new socket on the client,
// as the client's bootstrap of A would after the credential line.
func (w *world) carrier() *Carrier {
	w.t.Helper()
	key := mustGet(handshake.NewOneShotKey())(w.t)
	cred := mustGet(w.credsA.Mint(mustGet(handshake.NewSessionID())(w.t), key.PublicKey(), ""))(w.t)
	w.mu.Lock()
	w.nextLocal++
	local := netip.AddrPortFrom(clientIP, uint16(w.nextLocal))
	w.mu.Unlock()
	pc := mustGet(w.client.Listen(local))(w.t)
	c, err := Connect(context.Background(), pc, aAddr, cred, key, "a", nil)
	if err != nil {
		w.t.Fatalf("connecting to A: %v", err)
	}
	w.t.Cleanup(func() { c.Close() })
	return c
}

// dialB runs B's handshake over the flow, offering jumped, and returns
// both ends of B's connection.
func (w *world) dialB(f *Flow) (client, server *transport.Conn) {
	w.t.Helper()
	key := mustGet(handshake.NewOneShotKey())(w.t)
	cred := mustGet(w.credsB.Mint(mustGet(handshake.NewSessionID())(w.t), key.PublicKey(), ""))(w.t)
	accepted := make(chan *transport.Conn, 1)
	go func() {
		c, err := w.bListener.Accept(context.Background())
		if err == nil {
			accepted <- c
		}
	}()
	c, err := transport.DialWith(context.Background(), f, f.To(), cred, key,
		transport.Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal}, Jumped: true}, nil)
	if err != nil {
		w.t.Fatalf("B's handshake through A: %v", err)
	}
	w.t.Cleanup(func() { c.Close() })
	s := <-accepted
	w.t.Cleanup(func() { s.Close() })
	return c, s
}

// exchange sends one payload each way on B's connection.
func exchange(t *testing.T, client, server *transport.Conn, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, d := range []struct {
		from, to *transport.Conn
		name     string
	}{{client, server, "to B"}, {server, client, "from B"}} {
		msg := []byte(what + " " + d.name)
		// SSP resends; here one resend a second stands in for it.
		got := make(chan []byte, 1)
		go func() {
			p, err := d.to.Recv(ctx)
			if err == nil {
				got <- p
			}
		}()
		for {
			if err := d.from.Send(msg); err != nil && !errors.Is(err, transport.ErrBlocked) {
				t.Fatalf("%s: %v", d.name, err)
			}
			select {
			case p := <-got:
				if string(p) != string(msg) {
					t.Fatalf("%s: got %q", d.name, p)
				}
			case <-time.After(time.Second):
				continue
			case <-ctx.Done():
				t.Fatalf("%s: nothing arrived", d.name)
			}
			break
		}
	}
}

// B's handshake and data go through A on a flow: the handshake ends with
// jumped at both ends, so B's packets are at most 1200 bytes, and no
// packet between A and B is larger (jump.md §7.2, §7.3, §8).
func TestAFlowCarriesBsHandshakeAndData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		f, err := c.OpenFlow(context.Background(), bIP, bAddr.Port(), netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		client, server := w.dialB(f)
		if !client.Jumped() || !server.Jumped() {
			t.Fatalf("jumped: client %v, B %v", client.Jumped(), server.Jumped())
		}
		if client.MaxPayload() != transport.JumpedMaxPayload || server.MaxPayload() != transport.JumpedMaxPayload {
			t.Errorf("MaxPayload: client %d, B %d", client.MaxPayload(), server.MaxPayload())
		}
		exchange(t, client, server, "hello")
		big := make([]byte, transport.JumpedMaxPayload)
		if err := server.Send(big); err != nil {
			t.Fatalf("B's largest payload: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if p, err := client.Recv(ctx); err != nil || len(p) != len(big) {
			t.Fatalf("B's largest payload arrived as %d bytes, %v", len(p), err)
		}
		w.mu.Lock()
		largest := w.largestAB
		w.mu.Unlock()
		if largest == 0 || largest > wire.MaxHandshake {
			t.Errorf("the largest packet between A and B was %d bytes, want 1 to %d", largest, wire.MaxHandshake)
		}
		if got := server.Peer().Addr(); got != aIP {
			t.Errorf("B sees its peer at %v, want A's %v", got, aIP)
		}
	})
}

// When the carrier goes, the flow waits; on a new carrier it opens a new
// flow to the same destination, and B sees a roam: a new source address,
// which it validates, with the same keys and no new handshake (jump.md
// §7.5, D21).
func TestBRoamsWhenTheCarrierIsReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		first := w.carrier()
		f, err := first.OpenFlow(context.Background(), bIP, bAddr.Port(), netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		client, server := w.dialB(f)
		exchange(t, client, server, "before")
		was := server.Peer()

		// A's session for the first carrier ends.
		w.mu.Lock()
		aConn := w.aConns[0]
		w.mu.Unlock()
		aConn.End(transport.EndShellExited)
		<-first.Done()
		<-f.Lost()
		// Meanwhile B's datagrams find no carrier, and are lost.
		if _, err := f.WriteToAddrPort([]byte("into the void"), netip.AddrPort{}); err != nil {
			t.Errorf("a write with no carrier: %v, want a quiet drop", err)
		}

		second := w.carrier()
		if err := f.Move(context.Background(), second); err != nil {
			t.Fatalf("moving the flow: %v", err)
		}
		client.LocalAddressChanged()
		// B validates the new path with a PATH_CHALLENGE, which the
		// client answers through the new flow (D21).
		var roam transport.PeerChanged
		timeout := time.After(5 * time.Second)
		for roam.To == (netip.AddrPort{}) {
			select {
			case ev := <-server.Events():
				roam, _ = ev.(transport.PeerChanged)
			case <-timeout:
				t.Fatal("B saw no PeerChanged")
			}
		}
		if roam.From != was || roam.To == was || roam.To.Addr() != aIP || server.Peer() != roam.To {
			t.Errorf("B's peer went from %v to %v (now %v), want a new port on A", roam.From, roam.To, server.Peer())
		}
		exchange(t, client, server, "after")
		if got := w.credsB.Live(); got != 0 {
			t.Errorf("B has %d credentials waiting: a new handshake was started", got)
		}
	})
}

// B's UDP goes to the address that the SSH stream reached, which A's
// ACCEPT carried, and not to the credential line's addr, which B
// supplies: a hostile B cannot point the flow at another host that A
// reaches (jump.md §7.2).
func TestTheFlowGoesToTheAddressThatTheSSHStreamReached(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		decoy := mustGet(w.other.Listen(netip.AddrPortFrom(otherIP, bAddr.Port())))(t)
		c := w.carrier()
		ssh, err := c.DialTCP(context.Background(), "b.internal", 22)
		if err != nil {
			t.Fatal(err)
		}
		defer ssh.Close()
		if ssh.Reached() != bIP {
			t.Fatalf("the SSH stream reached %v, want %v", ssh.Reached(), bIP)
		}
		// The line names the decoy; the flow goes where SSH went.
		f, err := c.OpenFlow(context.Background(), ssh.Reached(), bAddr.Port(), otherIP)
		if err != nil {
			t.Fatal(err)
		}
		if f.To() != bAddr {
			t.Errorf("the flow goes to %v, want %v", f.To(), bAddr)
		}
		client, server := w.dialB(f)
		exchange(t, client, server, "hi")
		w.mu.Lock()
		reqs := append([]channel.Request(nil), w.requests...)
		w.mu.Unlock()
		// The stream ids are the mux's to choose; the destinations are
		// what counts.
		for i := range reqs {
			reqs[i].Stream = 0
		}
		want := []channel.Request{
			{Type: channel.TypeDirectTCP, Host: "b.internal", Port: 22},
			{Type: channel.TypeDirectUDP, Host: bIP.String(), Port: bAddr.Port()},
		}
		if len(reqs) != len(want) || reqs[0] != want[0] || reqs[1] != want[1] {
			t.Errorf("A was asked for %+v, want %+v", reqs, want)
		}
		if n, _ := decoy.RxStats(); n != 0 {
			t.Errorf("the decoy got %d packets", n)
		}
	})
}

// The adapter's deadlines are the stream's, so ConnectTimeout bounds B's
// version exchange as it would on TCP (jump.md §7.1, ssh.md §4.1): a Read
// past the deadline is a net.Error that is a timeout.
func TestTheAdaptersDeadlinesBoundAReadAsOnTCP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		conn, err := c.DialTCP(context.Background(), "b.internal", 22)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		// The far end says its version line and then nothing more.
		line := make([]byte, len("SSH-2.0-B\r\n"))
		if _, err := io.ReadFull(conn, line); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		conn.SetDeadline(start.Add(4 * time.Second))
		_, err = conn.Read(make([]byte, 1))
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() || !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) != 4*time.Second {
			t.Fatalf("after %v: %v, want a timeout at 4s", time.Since(start), err)
		}
		conn.SetDeadline(time.Time{})
		if _, err := conn.Write([]byte("SSH-2.0-mosey\r\n")); err != nil {
			t.Errorf("a write once the deadline is cleared: %v", err)
		}
	})
}

// The adapter's RemoteAddr is [HostName]:Port, with the network jump, so
// x/crypto's known_hosts check can parse it (jump.md §7.1).
func TestTheAdaptersRemoteAddrIsTheDestinationInBrackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		for _, host := range []string{"b.internal", bIP.String()} {
			conn, err := c.DialTCP(context.Background(), host, 2222)
			if err != nil {
				t.Fatal(err)
			}
			a := conn.RemoteAddr()
			h, p, err := net.SplitHostPort(a.String())
			if a.Network() != "jump" || err != nil || h != host || p != "2222" || a.String() != "["+host+"]:2222" {
				t.Errorf("RemoteAddr %s %q: %q %q %v", a.Network(), a, h, p, err)
			}
			conn.Close()
		}
	})
}

// A's refusal of a stream comes back in the client's words for its
// reason (jump.md §4.3, §9).
func TestARefusalIsSaidInTheClientsWords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		if _, err := c.DialTCP(context.Background(), "nowhere.internal", 22); err == nil || err.Error() != "a cannot find nowhere.internal" {
			t.Errorf("an unknown name: %v", err)
		}
		for reason, words := range map[channel.Reason]string{
			channel.ReasonForbidden:      "a may not connect to b.internal:22",
			channel.ReasonConnectRefused: "b.internal:22 refused the connection from a",
			channel.ReasonUnreachable:    "a cannot reach b.internal:22",
		} {
			w.mu.Lock()
			w.tcpRefusal = &channel.ResetError{Reason: reason}
			w.mu.Unlock()
			_, err := c.DialTCP(context.Background(), "b.internal", 22)
			var re *RefusedError
			if !errors.As(err, &re) || re.Reason != reason || err.Error() != words {
				t.Errorf("reason %v: %v, want %q", reason, err, words)
			}
		}
	})
}

// A carrier that hears nothing from A for SilentAfter ends itself, so its
// flows can move; one that only waits stays up, because its keepalives
// are answered (jump.md §5.3).
func TestACarrierEndsAfterSilentAfterAndAnIdleOneKeepsItselfAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		before := w.n.Stats()[w.toA.Name()].Delivered
		time.Sleep(time.Minute)
		select {
		case <-c.Done():
			t.Fatalf("an idle carrier ended: %v", c.Err())
		default:
		}
		// One keepalive each JumpKeepalive, and nothing else.
		if sent := w.n.Stats()[w.toA.Name()].Delivered - before; sent < 19 || sent > 21 {
			t.Errorf("an idle minute sent %d packets to A, want about %d", sent, time.Minute/JumpKeepalive)
		}

		w.fromA.SetParams(netsim.LinkParams{Delay: 15 * time.Millisecond, Loss: 1})
		start := time.Now()
		<-c.Done()
		if !errors.Is(c.Err(), ErrSilent) {
			t.Errorf("the silent carrier ended with %v", c.Err())
		}
		if took := time.Since(start); took < SilentAfter-JumpKeepalive || took > SilentAfter {
			t.Errorf("it ended after %v of silence, want up to %v", took, SilentAfter)
		}
	})
}

// flowCount is how many flows the carrier routes datagrams to.
func flowCount(c *Carrier) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.flows)
}

// A carrier forgets a flow once the flow is closed, by the client or by A,
// so it routes datagrams only to live flows (jump.md §4.5).
func TestACarrierForgetsAFlowThatEitherSideClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		c := w.carrier()
		mine, err := c.OpenFlow(context.Background(), bIP, bAddr.Port(), netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		theirs, err := c.OpenFlow(context.Background(), bIP, bAddr.Port(), netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		if n := flowCount(c); n != 2 {
			t.Fatalf("the carrier has %d flows, want 2", n)
		}
		if mine.Closed() {
			t.Error("an open flow says it is closed")
		}
		mine.Close()
		if n := flowCount(c); n != 1 {
			t.Errorf("after the client closed a flow, the carrier has %d flows, want 1", n)
		}
		if !mine.Closed() {
			t.Error("a closed flow says it is open")
		}
		// A's socket for the second flow fails, so A resets the flow.
		w.mu.Lock()
		sock := w.flowSocks[1]
		w.mu.Unlock()
		sock.SetReadDeadline(time.Now())
		<-theirs.Lost()
		if n := flowCount(c); n != 0 {
			t.Errorf("after A closed a flow, the carrier has %d flows, want 0", n)
		}
		theirs.Close()
	})
}

// A carrier over a connection that its owner runs, as a hand-up's is
// over the session's connection to A (jump.md §2, §10): B's flow works on
// it, Close leaves the connection and the mux alone, so other hand-ups
// that share the carrier keep it, and the carrier ends when its owner's
// mux stops, with the flow waiting for a Move.
func TestACarrierOverAnOwnersConnectionNeverEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		key := mustGet(handshake.NewOneShotKey())(t)
		cred := mustGet(w.credsA.Mint(mustGet(handshake.NewSessionID())(t), key.PublicKey(), ""))(t)
		pc := mustGet(w.client.Listen(netip.AddrPortFrom(clientIP, 41000)))(t)
		conn, err := transport.DialWith(context.Background(), pc, aAddr, cred, key, transport.Offer{Channels: jumpChannels}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		m := channel.NewMux(conn, channel.Config{Role: channel.Client})
		go m.Run(ctx)
		c, err := Over(conn, m, "a", nil)
		if err != nil {
			t.Fatal(err)
		}
		f, err := c.OpenFlow(context.Background(), bIP, bAddr.Port(), netip.Addr{})
		if err != nil {
			t.Fatal(err)
		}
		client, server := w.dialB(f)
		exchange(t, client, server, "over the session's connection")

		c.Close()
		synctest.Wait()
		select {
		case <-c.Done():
			t.Fatal("Close ended a shared carrier")
		case <-m.Done():
			t.Fatal("Close stopped the owner's mux")
		default:
		}
		exchange(t, client, server, "after Close")

		stop()
		synctest.Wait()
		select {
		case <-c.Done():
		default:
			t.Fatal("the carrier outlived its owner's mux")
		}
		select {
		case <-f.Lost():
		default:
			t.Error("the flow is not lost with its carrier")
		}
	})
}
