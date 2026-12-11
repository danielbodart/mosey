package jump

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/transport"
)

// The Server alone, over a lossless in-memory carrier in a synctest
// bubble: the limits and the drops. internal/server's tests run it in a
// Session over netsim.

// carrier is one end of a lossless in-memory connection that carries
// CHANNEL and DATAGRAM frames, as *transport.Conn does.
type carrier struct {
	streams, dgrams         chan []byte
	peerStreams, peerDgrams chan []byte
	done                    chan struct{}
	once                    sync.Once
}

func carrierPair() (client, server *carrier) {
	cs, cd := make(chan []byte, 256), make(chan []byte, 256)
	ss, sd := make(chan []byte, 256), make(chan []byte, 256)
	done := make(chan struct{})
	client = &carrier{streams: cs, dgrams: cd, peerStreams: ss, peerDgrams: sd, done: done}
	server = &carrier{streams: ss, dgrams: sd, peerStreams: cs, peerDgrams: cd, done: done}
	return client, server
}

func (c *carrier) close() { c.once.Do(func() { close(c.done) }) }

func (c *carrier) put(q chan []byte, b []byte) error {
	select {
	case <-c.done:
		return net.ErrClosed
	case q <- b:
		return nil
	default:
		return transport.ErrBlocked
	}
}

func (c *carrier) take(ctx context.Context, q chan []byte) ([]byte, error) {
	select {
	case b := <-q:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, net.ErrClosed
	}
}

func (c *carrier) SendChannel(b []byte) error { return c.put(c.peerStreams, bytes.Clone(b)) }
func (c *carrier) RecvChannel(ctx context.Context) ([]byte, error) {
	return c.take(ctx, c.streams)
}
func (c *carrier) MaxPayload() int { return transport.MaxPayload }

func (c *carrier) SendDatagram(flow uint16, p []byte) error {
	return c.put(c.peerDgrams, append([]byte{byte(flow), byte(flow >> 8)}, p...))
}
func (c *carrier) RecvDatagram(ctx context.Context) (uint16, []byte, error) {
	b, err := c.take(ctx, c.dgrams)
	if err != nil {
		return 0, nil, err
	}
	return uint16(b[0]) | uint16(b[1])<<8, b[2:], nil
}

// sock is a flow's socket whose reads a test scripts.
type sock struct {
	reads   chan any // []byte or error
	written chan []byte
	closed  chan struct{}
	once    sync.Once
}

func newSock() *sock {
	return &sock{reads: make(chan any, 16), written: make(chan []byte, 16), closed: make(chan struct{})}
}

func (s *sock) Read(p []byte) (int, error) {
	select {
	case r := <-s.reads:
		if err, ok := r.(error); ok {
			return 0, err
		}
		return copy(p, r.([]byte)), nil
	case <-s.closed:
		return 0, os.ErrClosed
	}
}

func (s *sock) Write(p []byte) (int, error) {
	select {
	case s.written <- bytes.Clone(p):
	default:
	}
	return len(p), nil
}

func (s *sock) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *sock) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

var reached = netip.MustParseAddr("10.0.0.2")

// rig is a Server on one end of a carrier and a client mux on the other.
type rig struct {
	sv     *Server
	client *carrier
	mux    *channel.Mux
	mu     sync.Mutex
	socks  []*sock
	stop   func()
}

func newRig(t *testing.T) *rig {
	c, s := carrierPair()
	r := &rig{client: c}
	r.sv = &Server{Datagrams: s, Dial: func(ctx context.Context, req channel.Request) (Dialed, error) {
		k := newSock()
		r.mu.Lock()
		r.socks = append(r.socks, k)
		r.mu.Unlock()
		return Dialed{Conn: k, Reached: reached}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	smux := channel.NewMux(s, channel.Config{Role: channel.Server, Accept: r.sv.Accept})
	r.mux = channel.NewMux(c, channel.Config{Role: channel.Client})
	var wg sync.WaitGroup
	wg.Go(func() { smux.Run(ctx) })
	wg.Go(func() { r.mux.Run(ctx) })
	wg.Go(func() { r.sv.Run(ctx) })
	r.stop = func() {
		c.close()
		cancel()
		wg.Wait()
	}
	return r
}

func (r *rig) sock(i int) *sock {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.socks[i]
}

func (r *rig) openFlow(t *testing.T) (*channel.Stream, error) {
	t.Helper()
	return r.mux.Open(context.Background(), channel.Request{Type: channel.TypeDirectUDP, Host: "b", Port: 60001})
}

func TestAFlowBeyondMaxFlowsIsRefusedWithLimitUntilOneCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		var flows []*channel.Stream
		for range MaxFlows {
			s, err := r.openFlow(t)
			if err != nil {
				t.Fatal(err)
			}
			flows = append(flows, s)
		}
		_, err := r.openFlow(t)
		var re *channel.ResetError
		if !errors.As(err, &re) || re.Reason != channel.ReasonLimit {
			t.Fatalf("flow %d: %v, want a RESET limit", MaxFlows+1, err)
		}
		// A stream that is not a flow is not counted.
		tcp, err := r.mux.Open(context.Background(), channel.Request{Type: channel.TypeDirectTCP, Host: "b", Port: 22})
		if err != nil {
			t.Fatalf("a direct-tcp stream beside %d flows: %v", MaxFlows, err)
		}
		tcp.Close()
		// A FIN ends a flow, and frees its place.
		flows[0].CloseWrite()
		io.Copy(io.Discard, flows[0])
		synctest.Wait()
		if !r.sock(0).isClosed() {
			t.Error("the ended flow's socket is open")
		}
		if _, err := r.openFlow(t); err != nil {
			t.Errorf("a flow after one ended: %v", err)
		}
	})
}

func TestADatagramTooLargeForAFrameIsDroppedAndCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		s, err := r.openFlow(t)
		if err != nil {
			t.Fatal(err)
		}
		k := r.sock(0)
		k.reads <- make([]byte, transport.MaxDatagramBody+1)
		k.reads <- make([]byte, transport.MaxDatagramBody)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		flow, p, err := r.client.RecvDatagram(ctx)
		if err != nil || flow != uint16(s.ID()) || len(p) != transport.MaxDatagramBody {
			t.Fatalf("got flow %d, %d bytes, %v; want only the datagram that fits", flow, len(p), err)
		}
		if got := r.sv.Stats().TooLarge; got != 1 {
			t.Errorf("TooLarge is %d, want 1", got)
		}
	})
}

func TestAPortUnreachableDoesNotEndAFlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		s, err := r.openFlow(t)
		if err != nil {
			t.Fatal(err)
		}
		k := r.sock(0)
		k.reads <- os.NewSyscallError("read", syscall.ECONNREFUSED)
		k.reads <- []byte("later")
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, p, err := r.client.RecvDatagram(ctx); err != nil || string(p) != "later" {
			t.Fatalf("after a port unreachable: %q, %v", p, err)
		}
		// And the client's datagrams still reach the socket.
		r.client.SendDatagram(uint16(s.ID()), []byte("to B"))
		if got := <-k.written; string(got) != "to B" {
			t.Errorf("the socket got %q", got)
		}
	})
}

func TestAFailedSocketResetsItsFlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		s, err := r.openFlow(t)
		if err != nil {
			t.Fatal(err)
		}
		r.sock(0).reads <- errors.New("the socket broke")
		_, err = s.Read(make([]byte, 1))
		var re *channel.ResetError
		if !errors.As(err, &re) || re.Reason != channel.ReasonAborted {
			t.Errorf("the flow's stream ended with %v, want a RESET aborted", err)
		}
		synctest.Wait()
		if !r.sock(0).isClosed() {
			t.Error("the failed flow's socket is open")
		}
	})
}

func TestWhenTheCarrierEndsEveryFlowsSocketIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		for range 2 {
			if _, err := r.openFlow(t); err != nil {
				t.Fatal(err)
			}
		}
		r.stop()
		for i := range 2 {
			if !r.sock(i).isClosed() {
				t.Errorf("flow %d's socket is open after the carrier ended", i)
			}
		}
	})
}

func TestATypeOtherThanTheTwoDirectTypesIsRefused(t *testing.T) {
	sv := &Server{Dial: func(context.Context, channel.Request) (Dialed, error) {
		t.Fatal("dialled for a type that is not forwarded")
		return Dialed{}, nil
	}}
	if _, err := sv.Accept(context.Background(), channel.Request{Type: 0x01}); !errors.Is(err, channel.ErrRefused) {
		t.Errorf("the agent's type: %v, want refused", err)
	}
	// With no datagrams, direct-udp is refused too.
	if _, err := sv.Accept(context.Background(), channel.Request{Type: channel.TypeDirectUDP, Host: "b", Port: 1}); !errors.Is(err, channel.ErrRefused) {
		t.Errorf("direct-udp with no datagrams: %v, want refused", err)
	}
}

func TestAFailedDialReturnsItsReasonAndFreesTheFlowsPlace(t *testing.T) {
	_, s := carrierPair()
	fail := &channel.ResetError{Reason: channel.ReasonNoHost}
	sv := &Server{Datagrams: s, Dial: func(context.Context, channel.Request) (Dialed, error) { return Dialed{}, fail }}
	for range MaxFlows + 1 {
		_, err := sv.Accept(context.Background(), channel.Request{Type: channel.TypeDirectUDP, Host: "b", Port: 1})
		if err != fail {
			t.Fatalf("Accept: %v, want the dial's own error", err)
		}
	}
}

func TestADatagramForAFlowThatIsNotOpenIsDroppedAndCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		// Before any flow is open.
		r.client.SendDatagram(2, []byte("early"))
		// The server takes it before the OPEN: 2 is the first flow's id.
		synctest.Wait()
		s, err := r.openFlow(t)
		if err != nil {
			t.Fatal(err)
		}
		flow := uint16(s.ID())
		// For a flow id that is not this one.
		r.client.SendDatagram(flow+2, []byte("other"))
		// After the flow ended.
		s.CloseWrite()
		io.Copy(io.Discard, s)
		synctest.Wait()
		r.client.SendDatagram(flow, []byte("late"))
		synctest.Wait()
		select {
		case got := <-r.sock(0).written:
			t.Errorf("the flow's socket got %q", got)
		default:
		}
		if got := r.sv.Stats().NoFlow; got != 3 {
			t.Errorf("NoFlow is %d, want 3", got)
		}
	})
}

// The flow is open from the ACCEPT on (jump.md §4.5), and the mux sends
// the ACCEPT when Accept returns, before Serve runs. So a datagram that
// comes after Accept returns reaches the socket even if Serve has not run
// yet: the test calls Accept alone and never runs Serve. CI once saw the
// client's first datagram dropped as for no flow, because the flow was
// opened only in Serve.
func TestAFlowIsOpenWhenAcceptReturnsBeforeServeRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		defer r.stop()
		const id = 2
		if _, err := r.sv.Accept(t.Context(), channel.Request{Type: channel.TypeDirectUDP, Host: "b", Port: 60001, Stream: id}); err != nil {
			t.Fatal(err)
		}
		r.client.SendDatagram(id, []byte("first"))
		synctest.Wait()
		select {
		case got := <-r.sock(0).written:
			if string(got) != "first" {
				t.Errorf("the flow's socket got %q", got)
			}
		default:
			t.Errorf("the first datagram did not reach the flow's socket; NoFlow is %d", r.sv.Stats().NoFlow)
		}
	})
}
