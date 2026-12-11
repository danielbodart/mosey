package channel

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
)

var (
	toB     = Request{Type: TypeDirectTCP, Host: "b.example", Port: 22}
	flowToB = Request{Type: TypeDirectUDP, Host: "b.example", Port: 60001}
	bAddr   = netip.MustParseAddr("2001:db8::b")
)

// forwarder is an Accept like proto's: it takes direct-tcp and direct-udp,
// says the destination was reached on bAddr, and serves a TCP stream with
// echo. Each request it sees goes to seen.
func forwarder(seen chan<- Request) Accept {
	return func(ctx context.Context, r Request) (Accepted, error) {
		seen <- r
		if !hasDestination(r.Type) {
			return Accepted{}, ErrRefused
		}
		yes, _ := echo(ctx, r)
		if r.Type == TypeDirectUDP {
			yes.Serve = func(*Stream) {}
		}
		yes.Reached = bAddr
		return yes, nil
	}
}

// The channel types with a destination are handshake's direct-tcp and
// direct-udp: channel keeps its own copy so as not to import handshake.
func TestTheDestinationTypesAreHandshakes(t *testing.T) {
	if TypeDirectTCP != uint8(handshake.ChannelDirectTCP) || TypeDirectUDP != uint8(handshake.ChannelDirectUDP) {
		t.Fatalf("direct-tcp %d and direct-udp %d, handshake says %d and %d",
			TypeDirectTCP, TypeDirectUDP, handshake.ChannelDirectTCP, handshake.ChannelDirectUDP)
	}
}

// A host is a DNS name, an IPv4 literal or a bare IPv6 literal with no
// zone, and nothing else (jump.md §4.2).
func TestOnlyANameOrAnIPLiteralIsAHost(t *testing.T) {
	long := strings.Repeat("abc.", 63) + "a" // 253 bytes
	for host, ok := range map[string]bool{
		"b": true, "b.example": true, "b.example.": true, "my_host-1.lan": true,
		"192.0.2.1": true, "2001:db8::1": true, "::ffff:192.0.2.1": true,
		long: true, long + ".": false, long[2:] + ".": true, long + "a": false,
		"": false, ".": false, "..": false, "a..b": false, "-a": false, "a-": false, "a.-b": false,
		"[::1]": false, "fe80::1%eth0": false, "a b": false, "a/b": false, "é.example": false,
		"1:2": false, string(make([]byte, 64)): false,
	} {
		if got := ValidHost(host); got != ok {
			t.Errorf("ValidHost(%q) = %v, want %v", host, got, ok)
		}
	}
	label := string(bytes.Repeat([]byte("a"), 63))
	if !ValidHost(label+".b") || ValidHost(label+"a.b") {
		t.Error("the 63-byte label limit is wrong")
	}
}

// A direct-tcp stream the client opens reaches the server's owner with
// its destination, comes back with the address the destination was
// reached on, and then carries bytes both ways over a lossy path (jump.md
// §4.2–§4.4).
func TestAClientOpenedStreamCarriesItsDestinationAndTheAddressBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLink(5, 20*time.Millisecond)
		l.loss, l.dup, l.jitter = 0.2, 0.05, 20*time.Millisecond
		seen := make(chan Request, 8)
		p := newPairs(l, forwarder(seen), nil)
		defer p.stop()
		s, err := p.client.Open(context.Background(), toB)
		if err != nil {
			t.Fatal(err)
		}
		// The owner is told the stream's id too, so that a flow can be
		// ready before the ACCEPT (jump.md §4.5).
		want := toB
		want.Stream = s.ID()
		if got := <-seen; got != want {
			t.Errorf("the owner saw %+v, want %+v", got, want)
		}
		if s.ID()%2 != 0 || s.Reached() != bAddr || s.Host() != toB.Host || s.Port() != toB.Port {
			t.Errorf("stream %d reached %v for %s:%d", s.ID(), s.Reached(), s.Host(), s.Port())
		}
		data := random(9, 50<<10)
		go func() { s.Write(data); s.CloseWrite() }()
		got, err := io.ReadAll(s)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("read %d of %d bytes: %v", len(got), len(data), err)
		}
	})
}

// An ACCEPT that is lost is sent again, with its address, when the OPEN
// is: an ACK alone cannot open a stream whose ACCEPT carries an address
// (jump.md §4.3).
func TestALostAcceptIsSentAgainWithItsAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLink(1, 10*time.Millisecond)
		dropped := 0
		l.tap = func(from int, body []byte) [][]byte {
			if from == 0 && Op(body[4]) == OpAccept && dropped == 0 {
				dropped++
				return nil
			}
			return [][]byte{body}
		}
		p := newPairs(l, forwarder(make(chan Request, 8)), nil)
		defer p.stop()
		s, err := p.client.Open(context.Background(), toB)
		if err != nil || dropped != 1 || s.Reached() != bAddr {
			t.Fatalf("open: %v, %d dropped, reached %v", err, dropped, s.Reached())
		}
	})
}

// An owner's refusal reaches the opener with its reason: the four of
// jump.md §4.3, limit for ErrLimit, and refused for a type the server does
// not serve.
func TestTheOwnersReasonReachesTheOpener(t *testing.T) {
	for _, c := range []struct {
		err  error
		want Reason
	}{
		{&ResetError{Reason: ReasonNoHost}, ReasonNoHost},
		{&ResetError{Reason: ReasonForbidden}, ReasonForbidden},
		{&ResetError{Reason: ReasonConnectRefused}, ReasonConnectRefused},
		{&ResetError{Reason: ReasonUnreachable}, ReasonUnreachable},
		{ErrLimit, ReasonLimit},
		{ErrRefused, ReasonRefused},
		{errors.New("no forward role"), ReasonUnavailable},
	} {
		t.Run(c.want.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPairs(newLink(1, 10*time.Millisecond), func(context.Context, Request) (Accepted, error) {
					return Accepted{}, c.err
				}, nil)
				defer p.stop()
				_, err := p.client.Open(context.Background(), toB)
				var re *ResetError
				if !errors.As(err, &re) || re.Reason != c.want || !re.Remote {
					t.Fatalf("Open: %v, want a remote reset, %v", err, c.want)
				}
				if p.client.Live() != 0 || p.server.Live() != 0 {
					t.Error("a refused stream is still live")
				}
			})
		})
	}
}

// An owner that says yes to a direct-tcp stream without the address it
// reached cannot be ACCEPTed: the stream is reset as unavailable.
func TestAnAcceptWithoutAnAddressIsUnavailable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPairs(newLink(1, 10*time.Millisecond), echo, nil)
		defer p.stop()
		_, err := p.client.Open(context.Background(), toB)
		var re *ResetError
		if !errors.As(err, &re) || re.Reason != ReasonUnavailable {
			t.Fatalf("Open: %v", err)
		}
	})
}

// The client never opens an id whose low 16 bits are those of a stream it
// still has, because a direct-udp flow is named by those bits (jump.md
// §4.5): it skips that id.
func TestTheClientSkipsAnIdWhoseLow16BitsAreLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPairs(newLink(1, 10*time.Millisecond), forwarder(make(chan Request, 8)), nil)
		defer p.stop()
		first, err := p.client.Open(context.Background(), flowToB)
		if err != nil {
			t.Fatal(err)
		}
		p.client.mu.Lock()
		p.client.nextID = first.ID() + 1<<16
		p.client.mu.Unlock()
		second, err := p.client.Open(context.Background(), flowToB)
		if err != nil {
			t.Fatal(err)
		}
		if second.ID() != first.ID()+1<<16+2 {
			t.Fatalf("the second flow is %d after %d", second.ID(), first.ID())
		}
		if p.server.Live() != 2 {
			t.Fatalf("%d live on the server, want 2", p.server.Live())
		}
	})
}

// A second live direct-udp OPEN with the low 16 bits of a live flow is
// RESET protocol, and changes nothing else: the first flow is still there
// (jump.md §4.5). A direct-tcp stream with the same bits is not a flow,
// and is accepted.
func TestASecondFlowWithTheSameLow16BitsIsAProtocolError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRawPeer(Server, forwarder(make(chan Request, 8)))
		defer r.stop()
		r.send(t, Frame{Stream: 2, Op: OpOpen, Type: TypeDirectUDP, Window: RecvBuffer, Host: "b", Port: 1})
		if got := r.replies(t); len(got) != 1 || got[0].Op != OpAccept || got[0].Addr != bAddr {
			t.Fatalf("the first flow: %+v", got)
		}
		r.send(t, Frame{Stream: 2 + 1<<16, Op: OpOpen, Type: TypeDirectUDP, Window: RecvBuffer, Host: "c", Port: 2})
		got := r.replies(t)
		if len(got) != 1 || got[0].Stream != 2+1<<16 || got[0].Op != OpReset || got[0].Reason != ReasonProtocol {
			t.Fatalf("the second flow: %+v", got)
		}
		r.m.mu.Lock()
		first, n := r.m.streams[2], len(r.m.streams)
		r.m.mu.Unlock()
		if n != 1 || first == nil || first.state != stateOpen || r.m.Live() != 1 {
			t.Fatalf("%d streams, the first %+v", n, first)
		}
		r.send(t, Frame{Stream: 2 + 2<<16, Op: OpOpen, Type: TypeDirectTCP, Window: RecvBuffer, Host: "c", Port: 2})
		if got := r.replies(t); len(got) != 1 || got[0].Op != OpAccept {
			t.Fatalf("a TCP stream with the same bits: %+v", got)
		}
	})
}

// An OPEN with a bad host or port is malformed: the opener gets RESET
// protocol at once, rather than waiting OpenTimeout, and nothing is made
// (jump.md §4.2). The client refuses a direct-tcp OPEN from the server,
// whatever its destination, because only the client opens one (§4.1).
func TestABadDestinationIsResetAndMakesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seen := make(chan Request, 8)
		server := newRawPeer(Server, forwarder(seen))
		defer server.stop()
		for _, body := range [][]byte{
			rawOpen(2, TypeDirectTCP, 22, "-b"),
			rawOpen(4, TypeDirectTCP, 0, "b"),
			rawOpen(6, TypeDirectUDP, 22, "fe80::1%eth0"),
			rawOpen(8, TypeDirectTCP, 22, "")[:12],
		} {
			if err := server.end.SendChannel(body); err != nil {
				t.Fatal(err)
			}
			got := server.replies(t)
			if len(got) != 1 || got[0].Op != OpReset || got[0].Reason != ReasonProtocol {
				t.Fatalf("% x: replies %+v", body, got)
			}
		}
		if len(seen) != 0 || server.m.Live() != 0 || len(server.m.streams) != 0 {
			t.Fatal("a bad destination made a stream")
		}

		client := newRawPeer(Client, forwarder(seen))
		defer client.stop()
		for _, body := range [][]byte{
			rawOpen(1, TypeDirectTCP, 22, "b"),
			rawOpen(3, TypeDirectUDP, 0, "-b"),
		} {
			if err := client.end.SendChannel(body); err != nil {
				t.Fatal(err)
			}
			got := client.replies(t)
			if len(got) != 1 || got[0].Op != OpReset || got[0].Reason != ReasonRefused {
				t.Fatalf("% x: replies %+v", body, got)
			}
		}
		if len(seen) != 0 || client.m.Live() != 0 {
			t.Fatal("the client took a stream the server may not open")
		}
	})
}

// An ACCEPT of a direct-tcp stream with no address, or one of a length
// other than 4 or 16, is malformed: the stream is reset, and Open fails.
func TestAnAcceptWithABadAddressResetsTheStream(t *testing.T) {
	for _, tail := range [][]byte{{}, {5, 1, 2, 3, 4, 5}, {4, 1, 2}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRawPeer(Client, nil)
			defer r.stop()
			opened := make(chan error, 1)
			go func() { _, err := r.m.Open(context.Background(), toB); opened <- err }()
			got := r.replies(t)
			if len(got) != 1 || got[0].Op != OpOpen || got[0].Host != toB.Host || got[0].Port != toB.Port {
				t.Fatalf("sent %+v", got)
			}
			accept := append(Marshal(Frame{Stream: got[0].Stream, Op: OpAccept, Window: RecvBuffer})[:9:9], tail...)
			if err := r.end.SendChannel(accept); err != nil {
				t.Fatal(err)
			}
			var re *ResetError
			if err := <-opened; !errors.As(err, &re) || re.Reason != ReasonProtocol || re.Remote {
				t.Fatalf("% x: Open %v", accept, err)
			}
			if r.m.Live() != 0 {
				t.Fatal("the stream is still live")
			}
		})
	}
}

// A direct-udp stream carries no bytes: a local Write fails, and DATA from
// the peer is a protocol error. Its FIN closes the flow (jump.md §4.5).
func TestAFlowStreamCarriesNoBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		streams := make(chan *Stream, 2)
		p := newPairs(newLink(1, 10*time.Millisecond), func(ctx context.Context, r Request) (Accepted, error) {
			return Accepted{Serve: func(s *Stream) { streams <- s }, Reached: bAddr}, nil
		}, nil)
		defer p.stop()
		s, err := p.client.Open(context.Background(), flowToB)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write([]byte("x")); !errors.Is(err, ErrNoBytes) {
			t.Fatalf("Write: %v", err)
		}
		far := <-streams
		s.CloseWrite()
		if _, err := io.ReadAll(far); err != nil {
			t.Fatalf("the far side read %v, want the FIN", err)
		}

		r := newRawPeer(Server, func(context.Context, Request) (Accepted, error) {
			return Accepted{Serve: func(*Stream) {}, Reached: bAddr}, nil
		})
		defer r.stop()
		r.send(t, Frame{Stream: 2, Op: OpOpen, Type: TypeDirectUDP, Window: RecvBuffer, Host: "b", Port: 1})
		r.replies(t)
		r.send(t, Frame{Stream: 2, Op: OpData, Data: []byte("x")})
		got := r.replies(t)
		if len(got) != 1 || got[0].Op != OpReset || got[0].Reason != ReasonProtocol || r.m.Live() != 0 {
			t.Fatalf("replies %+v", got)
		}
	})
}

// Through a jump host the connection carries less (jump.md §7.3): every
// frame fits the connection's MaxPayload, and DATA carries MaxPayload − 16.
func TestAJumpedConnectionsFramesFitItsPayload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const jumped = 1170 // transport.JumpedMaxPayload
		l := newLink(1, 10*time.Millisecond)
		l.maxPayload = jumped
		largest, largestData := 0, 0
		l.tap = func(_ int, body []byte) [][]byte {
			largest = max(largest, len(body))
			if f, err := ParseFrame(body, nil); err == nil && f.Op == OpData {
				largestData = max(largestData, len(f.Data))
			}
			return [][]byte{body}
		}
		p := newPair(l, echo)
		defer p.stop()
		data := random(4, 20<<10)
		if got := roundTrip(t, p.server, data); !bytes.Equal(got, data) {
			t.Fatal("the bytes did not come back")
		}
		if largest != jumped || largestData != jumped-16 {
			t.Fatalf("the largest body was %d and the most data %d", largest, largestData)
		}
	})
}

// Open refuses, before it sends anything, a destination an OPEN may not
// carry, and a direct-tcp stream from the server, which never opens one.
func TestOpenRefusesABadDestinationAndAServersDirectStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPair(newLink(1, 10*time.Millisecond), nil)
		defer p.stop()
		for _, c := range []struct {
			m *Mux
			r Request
		}{
			{p.client, Request{Type: TypeDirectTCP, Host: "-b", Port: 22}},
			{p.client, Request{Type: TypeDirectUDP, Host: "b", Port: 0}},
			{p.client, Request{Type: typeAgent, Host: "b", Port: 22}},
			{p.server, toB},
		} {
			if _, err := c.m.Open(context.Background(), c.r); err == nil {
				t.Errorf("opened %+v", c.r)
			}
		}
		if p.link.end[0].sent+p.link.end[1].sent != 0 || p.client.Live()+p.server.Live() != 0 {
			t.Error("a refused Open sent or kept something")
		}
	})
}

// releasing is an Accept that says yes to a direct-tcp stream once
// release is closed, as proto's forwarder does after its connect. Its
// Serve stands for the owner's socket: it sends what its first Read
// returns to released, which is how the owner learns to close the socket.
func releasing(release <-chan struct{}, reached netip.Addr, released chan<- error) Accept {
	return func(context.Context, Request) (Accepted, error) {
		<-release
		return Accepted{Reached: reached, Serve: func(s *Stream) {
			_, err := s.Read(make([]byte, 1))
			released <- err
		}}, nil
	}
}

// A stream reset while its owner decides is never ACCEPTed, but an owner
// that then says yes still gets the stream, already failed, so it can
// release the socket it connected (jump.md §4.3).
func TestAnOwnerWhoseYesIsTooLateStillGetsTheStreamToCleanUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		released := make(chan error, 1)
		p := newPairs(newLink(1, 10*time.Millisecond), releasing(release, bAddr, released), nil)
		defer p.stop()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(time.Second)
			cancel()
		}()
		if _, err := p.client.Open(ctx, toB); !errors.Is(err, context.Canceled) {
			t.Fatalf("Open: %v", err)
		}
		synctest.Wait() // the client's RESET reaches the server
		close(release)
		var re *ResetError
		if err := <-released; !errors.As(err, &re) || re.Reason != ReasonAborted {
			t.Fatalf("the owner's stream read %v, want the opener's abort", err)
		}
	})
}

// An owner that says yes without the address it reached gets the stream,
// already reset, so it can release what it holds (jump.md §4.3).
func TestAnOwnerWithNoAddressStillGetsTheStreamToCleanUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		close(release)
		released := make(chan error, 1)
		p := newPairs(newLink(1, 10*time.Millisecond), releasing(release, netip.Addr{}, released), nil)
		defer p.stop()
		if _, err := p.client.Open(context.Background(), toB); err == nil {
			t.Fatal("Open succeeded with no address")
		}
		var re *ResetError
		if err := <-released; !errors.As(err, &re) || re.Reason != ReasonUnavailable {
			t.Fatalf("the owner's stream read %v, want unavailable", err)
		}
	})
}
