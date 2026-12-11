package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
)

// proto's direct-tcp and direct-udp (jump.md §4.3–§4.5), end to end: a
// Session in this process, a client on netsim (D18), both in a synctest
// bubble. The destinations are in memory: a real socket would hold a
// goroutine in the poller, which synctest does not count as blocked, and
// virtual time would stop. forwardsock_unix_test.go tests the real
// sockets proto uses.

var (
	fwdServerAddr = netip.MustParseAddrPort("192.0.2.1:60001")
	fwdClientAddr = netip.MustParseAddrPort("198.51.100.7:40000")
	// fwdReached is the address a destination is reached on, as the
	// forward role would say.
	fwdReached = netip.MustParseAddr("10.1.2.3")
)

// forwardRig is a running Session and a client connection to it, with
// the client's mux.
type forwardRig struct {
	t      *testing.T
	s      *Session
	client *transport.Conn
	mux    *channel.Mux
	stop   func()
	mu     sync.Mutex
	asked  []channel.Request
	// host is the client's netsim host, and connect dials the session
	// from one of its sockets as another client.
	host    *netsim.Host
	connect func(sock net.PacketConn, offer []handshake.ChannelType, accept channel.Accept) (*transport.Conn, *channel.Mux)
}

// requests is what the Session's Forward was asked for.
func (r *forwardRig) requests() []channel.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]channel.Request(nil), r.asked...)
}

// newForwardRig starts a Session whose Forward is dial, and connects a
// client that offers offer, over a path with params each way. Call it in
// a synctest bubble.
func newForwardRig(t *testing.T, params netsim.LinkParams, offer []handshake.ChannelType, dial jump.Dial) *forwardRig {
	t.Helper()
	return newForwardRigAccepting(t, params, offer, dial, nil)
}

// newForwardRigAccepting is newForwardRig whose client mux decides about
// the streams proto opens with accept: a hand-up's (jump.md §13).
func newForwardRigAccepting(t *testing.T, params netsim.LinkParams, offer []handshake.ChannelType, dial jump.Dial, accept channel.Accept) *forwardRig {
	t.Helper()
	n := netsim.New(21)
	ch, sh := n.NewHost("client"), n.NewHost("a")
	n.Connect(ch, sh, params)
	n.Connect(sh, ch, params)
	ssock, err := sh.Listen(fwdServerAddr)
	if err != nil {
		t.Fatal(err)
	}
	csock, err := ch.Listen(fwdClientAddr)
	if err != nil {
		t.Fatal(err)
	}
	creds := handshake.NewCredentials(nil)
	rig := &forwardRig{t: t}
	term := newIdleTerminal()
	rig.s = &Session{
		// The Linux offer, whatever the test's platform: the Session
		// itself does not depend on it.
		Listener: transport.ListenOffering(ssock, creds, []handshake.ChannelType{
			handshake.ChannelTerminal, handshake.ChannelAgent,
			handshake.ChannelDirectTCP, handshake.ChannelDirectUDP,
			handshake.ChannelHandup,
		}, nil),
		Terminal: term,
		Emulator: promptEmu{},
		Host:     "a",
		Forward: func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
			rig.mu.Lock()
			rig.asked = append(rig.asked, r)
			rig.mu.Unlock()
			return dial(ctx, r)
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		rig.s.Run(ctx)
	}()

	var muxes sync.WaitGroup
	var clients []*transport.Conn
	// rig.connect dials the session as one more client, which takes it
	// over (D26).
	rig.connect = func(sock net.PacketConn, offer []handshake.ChannelType, accept channel.Accept) (*transport.Conn, *channel.Mux) {
		t.Helper()
		session, err := handshake.NewSessionID()
		if err != nil {
			t.Fatal(err)
		}
		key, err := handshake.NewOneShotKey()
		if err != nil {
			t.Fatal(err)
		}
		cred, err := creds.Mint(session, key.PublicKey(), "")
		if err != nil {
			t.Fatal(err)
		}
		c, err := transport.DialWith(ctx, sock, fwdServerAddr, cred, key, transport.Offer{Channels: offer}, nil)
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, c)
		m := channel.NewMux(c, channel.Config{Role: channel.Client, Accept: accept})
		muxes.Go(func() { m.Run(ctx) })
		return c, m
	}
	rig.host = ch
	rig.client, rig.mux = rig.connect(csock, offer, accept)
	rig.stop = func() {
		cancel()
		<-ran
		muxes.Wait()
		for _, c := range clients {
			c.Close()
		}
		rig.s.Listener.Close()
		n.Close()
	}
	return rig
}

// everyType is a client's offer of the terminal and both direct types.
var everyType = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelDirectTCP, handshake.ChannelDirectUDP}

// lossy is a path that loses one packet in twenty each way, with seeded
// loss: the streams must still deliver every byte.
var lossy = netsim.LinkParams{Delay: 20 * time.Millisecond, Loss: 0.05}

// clean is a path with no loss, for tests that count datagrams.
var clean = netsim.LinkParams{Delay: 20 * time.Millisecond}

// idleTerminal is a shell that prints nothing, until it is closed.
type idleTerminal struct {
	closed chan struct{}
	once   sync.Once
}

func newIdleTerminal() *idleTerminal { return &idleTerminal{closed: make(chan struct{})} }

func (t *idleTerminal) Read([]byte) (int, error) {
	<-t.closed
	return 0, os.ErrClosed
}
func (t *idleTerminal) Write(p []byte) (int, error) { return len(p), nil }
func (t *idleTerminal) Resize(int, int) error       { return nil }
func (t *idleTerminal) EchoOff() (bool, error)      { return false, nil }
func (t *idleTerminal) Close() error {
	t.once.Do(func() { close(t.closed) })
	return nil
}

// memTCP is one end of an in-memory TCP connection, with a half-close.
type memTCP struct {
	r *io.PipeReader
	w *io.PipeWriter
}

// memTCPPair is a connection's two ends: proto's socket and the
// destination's.
func memTCPPair() (proto, dest memTCP) {
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	return memTCP{r: r1, w: w2}, memTCP{r: r2, w: w1}
}

func (c memTCP) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c memTCP) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c memTCP) CloseWrite() error           { return c.w.Close() }
func (c memTCP) Close() error {
	c.r.Close()
	return c.w.Close()
}

// memUDP is proto's end of an in-memory connected UDP socket whose
// destination echoes each datagram back.
type memUDP struct {
	toDest, toProto chan []byte
	done            chan struct{}
	once            sync.Once
	mu              sync.Mutex
	// heard is every datagram the destination received.
	heard [][]byte
}

func newUDPEcho() *memUDP {
	u := &memUDP{toDest: make(chan []byte, 16), toProto: make(chan []byte, 16), done: make(chan struct{})}
	go func() {
		for {
			select {
			case p := <-u.toDest:
				u.mu.Lock()
				u.heard = append(u.heard, p)
				u.mu.Unlock()
				select {
				case u.toProto <- p:
				default:
				}
			case <-u.done:
				return
			}
		}
	}()
	return u
}

func (u *memUDP) Read(p []byte) (int, error) {
	select {
	case d := <-u.toProto:
		return copy(p, d), nil
	case <-u.done:
		return 0, os.ErrClosed
	}
}

func (u *memUDP) Write(p []byte) (int, error) {
	select {
	case <-u.done:
		return 0, os.ErrClosed
	default:
	}
	select {
	case u.toDest <- bytes.Clone(p):
	default: // a full buffer drops it
	}
	return len(p), nil
}

func (u *memUDP) Close() error {
	u.once.Do(func() { close(u.done) })
	return nil
}

func (u *memUDP) closedYet() bool {
	select {
	case <-u.done:
		return true
	default:
		return false
	}
}

func (u *memUDP) heardCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.heard)
}

// open opens a stream of typ to host:port, failing the test on an error.
func (r *forwardRig) open(typ uint8, host string, port uint16) *channel.Stream {
	r.t.Helper()
	s, err := r.mux.Open(context.Background(), channel.Request{Type: typ, Host: host, Port: port})
	if err != nil {
		r.t.Fatalf("opening a stream of type %d: %v", typ, err)
	}
	return s
}

func TestAStreamReachesItsDestinationAndTheAcceptCarriesTheAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRig(t, lossy, everyType, func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
			proto, dest := memTCPPair()
			go func() {
				// An SSH server's greeting, then an echo of what comes.
				dest.Write([]byte("SSH-2.0-B\r\n"))
				io.Copy(dest, dest)
				dest.Close()
			}()
			return jump.Dialed{Conn: proto, Reached: fwdReached}, nil
		})
		defer rig.stop()

		s := rig.open(channel.TypeDirectTCP, "b.example", 22)
		if s.Reached() != fwdReached {
			t.Errorf("the ACCEPT says %v, not %v", s.Reached(), fwdReached)
		}
		if got := rig.requests(); len(got) != 1 || got[0] != (channel.Request{Type: channel.TypeDirectTCP, Host: "b.example", Port: 22, Stream: s.ID()}) {
			t.Errorf("Forward was asked for %+v", got)
		}
		want := "SSH-2.0-B\r\n" + "hello, B"
		if _, err := s.Write([]byte("hello, B")); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(want))
		if _, err := io.ReadFull(s, got); err != nil {
			t.Fatalf("reading from B: %v", err)
		}
		if string(got) != want {
			t.Errorf("read %q, want %q", got, want)
		}
		s.Close()
	})
}

func TestAHalfCloseFromTheClientStillDeliversTheDestinationsBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		heard := make(chan string, 1)
		rig := newForwardRig(t, lossy, everyType, func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
			proto, dest := memTCPPair()
			go func() {
				// An HTTP/1.0 server, or `nc -N`: it reads the whole
				// request, to its EOF, and only then answers and closes.
				req, _ := io.ReadAll(dest)
				heard <- string(req)
				dest.Write(bytes.Repeat([]byte("answer "), 20000))
				dest.CloseWrite()
			}()
			return jump.Dialed{Conn: proto, Reached: fwdReached}, nil
		})
		defer rig.stop()

		s := rig.open(channel.TypeDirectTCP, "b.example", 80)
		if _, err := s.Write([]byte("GET / HTTP/1.0\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		if err := s.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if got := <-heard; got != "GET / HTTP/1.0\r\n\r\n" {
			t.Errorf("the destination heard %q", got)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatalf("reading the answer after the half-close: %v", err)
		}
		if want := bytes.Repeat([]byte("answer "), 20000); !bytes.Equal(got, want) {
			t.Errorf("read %d bytes of the answer, want %d", len(got), len(want))
		}
		s.Close()
	})
}

// flowRig is a rig whose direct-udp streams reach a UDP echo.
func flowRig(t *testing.T, params netsim.LinkParams) (*forwardRig, *memUDP) {
	echo := newUDPEcho()
	rig := newForwardRig(t, params, everyType, func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
		if r.Type != channel.TypeDirectUDP {
			return jump.Dialed{}, channel.ErrRefused
		}
		return jump.Dialed{Conn: echo, Reached: fwdReached}, nil
	})
	stop := rig.stop
	rig.stop = func() {
		stop()
		echo.Close()
	}
	return rig, echo
}

// recvDatagram waits a virtual while for the client's next datagram.
func recvDatagram(c *transport.Conn) (uint16, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	return c.RecvDatagram(ctx)
}

func TestAFlowCarriesDatagramsToAUDPDestinationAndBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig, _ := flowRig(t, lossy)
		defer rig.stop()

		s := rig.open(channel.TypeDirectUDP, "b.example", 60001)
		if s.Reached() != fwdReached {
			t.Errorf("the ACCEPT says %v, not %v", s.Reached(), fwdReached)
		}
		flow := uint16(s.ID())
		// B's packets: an empty one, and the largest a DATAGRAM frame
		// carries. Each is sent until its echo comes: the path loses.
		for _, p := range [][]byte{{}, bytes.Repeat([]byte{0xb0}, transport.MaxDatagramBody)} {
			for try := 0; ; try++ {
				if try == 20 {
					t.Fatalf("no echo of %d bytes", len(p))
				}
				if err := rig.client.SendDatagram(flow, p); err != nil {
					t.Fatal(err)
				}
				id, got, err := recvDatagram(rig.client)
				if err != nil {
					continue
				}
				if id != flow || !bytes.Equal(got, p) {
					t.Fatalf("flow %d echoed %d bytes, want flow %d and %d bytes", id, len(got), flow, len(p))
				}
				break
			}
		}
		s.Close()
	})
}

func TestDatagramsForAFlowThatIsNotOpenAreDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig, echo := flowRig(t, clean)
		defer rig.stop()

		// Before any flow is open.
		if err := rig.client.SendDatagram(2, []byte("early")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		s := rig.open(channel.TypeDirectUDP, "b.example", 60001)
		flow := uint16(s.ID())
		// For a flow id that is not this one.
		if err := rig.client.SendDatagram(flow+2, []byte("other")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if n := echo.heardCount(); n != 0 {
			t.Fatalf("the destination heard %d datagrams of flows that are not open", n)
		}
		// After the flow is closed, by the client's FIN: the socket is
		// closed, and the flow's datagrams go nowhere.
		s.CloseWrite()
		io.Copy(io.Discard, s)
		time.Sleep(time.Second)
		if !echo.closedYet() {
			t.Fatal("the flow's socket is still open after its stream ended")
		}
		if err := rig.client.SendDatagram(flow, []byte("late")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if n := echo.heardCount(); n != 0 {
			t.Errorf("the destination heard %d datagrams", n)
		}
	})
}

func TestEachForwardStatusResetsTheStreamWithItsReason(t *testing.T) {
	cases := []struct {
		status ipc.ForwardStatus
		want   channel.Reason
	}{
		{ipc.ForwardNoHost, channel.ReasonNoHost},
		{ipc.ForwardForbidden, channel.ReasonForbidden},
		{ipc.ForwardRefused, channel.ReasonConnectRefused},
		{ipc.ForwardUnreachable, channel.ReasonUnreachable},
		{ipc.ForwardLimit, channel.ReasonLimit},
		{ipc.ForwardUnavailable, channel.ReasonUnavailable},
	}
	for _, c := range cases {
		t.Run(c.want.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// The spawner, as proto sees it: each Forward is answered
				// with the status, as server.md §2.14 step 5 says.
				var p *protoForwards
				var sent []ipc.Forward
				p = newProtoForwards(func(m ipc.Forward) error {
					sent = append(sent, m)
					go func() {
						if err := p.deliver(ipc.ForwardConn{ID: m.ID, Status: c.status}); err != nil {
							t.Error(err)
						}
					}()
					return nil
				}, nil)
				rig := newForwardRig(t, clean, everyType, p.dial)
				defer rig.stop()

				for _, typ := range []uint8{channel.TypeDirectTCP, channel.TypeDirectUDP} {
					_, err := rig.mux.Open(context.Background(), channel.Request{Type: typ, Host: "b.example", Port: 22})
					var re *channel.ResetError
					if !errors.As(err, &re) || re.Reason != c.want {
						t.Errorf("type %d: Open failed with %v, want a RESET %v", typ, err, c.want)
					}
				}
				want := []ipc.Forward{
					{ID: 1, Kind: ipc.ForwardTCP, Port: 22, Host: "b.example"},
					{ID: 2, Kind: ipc.ForwardUDP, Port: 22, Host: "b.example"},
				}
				if len(sent) != len(want) || sent[0] != want[0] || sent[1] != want[1] {
					t.Errorf("proto sent %+v, want %+v", sent, want)
				}
			})
		})
	}
}

func TestADirectTypeTheClientDidNotOfferIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRig(t, clean, []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelDirectTCP},
			func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
				return jump.Dialed{}, errors.New("not reached: the type is refused before any Forward")
			})
		defer rig.stop()
		_, err := rig.mux.Open(context.Background(), channel.Request{Type: channel.TypeDirectUDP, Host: "b.example", Port: 60001})
		if !errors.Is(err, channel.ErrRefused) {
			t.Errorf("a direct-udp stream on a connection without it: %v, want refused", err)
		}
		if got := rig.requests(); len(got) != 0 {
			t.Errorf("Forward was asked for %+v", got)
		}
	})
}

func TestAConnectionWithNoStreamTypeHasNoMux(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRig(t, clean, []handshake.ChannelType{handshake.ChannelTerminal},
			func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
				return jump.Dialed{}, channel.ErrRefused
			})
		defer rig.stop()
		time.Sleep(time.Second)
		rig.s.mu.Lock()
		mux := rig.s.mux
		rig.s.mu.Unlock()
		if mux != nil {
			t.Error("a connection that negotiated only the terminal has the agent's channels")
		}
		// No mux serves an OPEN from it: none is answered, and nothing is
		// dialled.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := rig.mux.Open(ctx, channel.Request{Type: channel.TypeDirectTCP, Host: "b.example", Port: 22}); err == nil {
			t.Error("a direct-tcp stream opened on a connection with no stream type")
		}
		if got := rig.requests(); len(got) != 0 {
			t.Errorf("Forward was asked for %+v", got)
		}
	})
}

func TestAForwardAnswerNoOneAskedForIsAnError(t *testing.T) {
	p := newProtoForwards(func(ipc.Forward) error { return nil }, nil)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := p.deliver(ipc.ForwardConn{ID: 7, Status: ipc.ForwardOK, Addr: fwdReached, Conn: r}); err == nil {
		t.Error("an answer to no Forward was taken")
	}
	// Its socket is closed all the same.
	if _, err := r.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Errorf("the answer's fd is still open: %v", err)
	}
}

func TestAnAnswerAfterTheOpenWentAwayClosesItsSocket(t *testing.T) {
	sent := make(chan ipc.Forward, 1)
	p := newProtoForwards(func(m ipc.Forward) error { sent <- m; return nil }, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.dial(ctx, channel.Request{Type: channel.TypeDirectTCP, Host: "b.example", Port: 22})
		done <- err
	}()
	m := <-sent
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("dial: %v", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := p.deliver(ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardOK, Addr: fwdReached, Conn: r}); err != nil {
		t.Errorf("the late answer: %v", err)
	}
	if _, err := r.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Errorf("the late answer's fd is still open: %v", err)
	}
	// A second answer with that id is one no Forward asked for.
	if err := p.deliver(ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardRefused}); err == nil {
		t.Error("a second answer to one Forward was taken")
	}
}

func TestAConnectedAnswerGivesTheSocketAndTheAddress(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	d, err := forwardResult(ipc.ForwardConn{ID: 1, Status: ipc.ForwardOK, Addr: fwdReached, Conn: r}, ipc.ForwardTCP)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Conn.Close()
	if d.Reached != fwdReached {
		t.Errorf("reached %v, want %v", d.Reached, fwdReached)
	}
	if _, ok := d.Conn.(interface{ CloseWrite() error }); !ok {
		t.Error("a direct-tcp socket cannot half-close")
	}
}

func TestForwardIdsReachTheSpawnerInOrderWhenOpensDialAtOnce(t *testing.T) {
	// The mux runs each OPEN's Accept in its own goroutine, so dials run
	// at once; the spawner ends proto for an id not larger than the last
	// (server.md §3.4).
	const n = 64
	var mu sync.Mutex
	var ids []uint32
	var p *protoForwards
	p = newProtoForwards(func(m ipc.Forward) error {
		// Yield between taking the id and recording it, where another
		// dial could send first if the two were not one step.
		runtime.Gosched()
		mu.Lock()
		ids = append(ids, m.ID)
		mu.Unlock()
		go p.deliver(ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardRefused})
		return nil
	}, nil)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			p.dial(context.Background(), channel.Request{Type: channel.TypeDirectTCP, Host: "b.example", Port: 22})
		})
	}
	wg.Wait()
	if len(ids) != n {
		t.Fatalf("%d Forwards sent, want %d", len(ids), n)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("Forward ids reached the spawner as %v, not in order", ids)
		}
	}
}
