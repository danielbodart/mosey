package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/wire"
)

// The hellos of jump.md §4.1: a terminal server with the forward role, a
// jump server, and the offers of a client on each kind of connection.
var (
	forwarding     = []handshake.ChannelType{handshake.ChannelDirectTCP, handshake.ChannelDirectUDP}
	terminalServer = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent,
		handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelHandup}
	terminalOffer = Offer{Channels: terminalServer}
	jumpOffer     = Offer{Channels: forwarding}
)

// recvDatagram waits for a datagram, failing after a long virtual while.
func recvDatagram(t *testing.T, c *Conn) (uint16, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	flow, p, err := c.RecvDatagram(ctx)
	if err != nil {
		t.Fatalf("RecvDatagram: %v", err)
	}
	return flow, p
}

// noDatagram says that no datagram is queued.
func noDatagram(t *testing.T, c *Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if flow, p, err := c.RecvDatagram(ctx); err == nil {
		t.Fatalf("a datagram was delivered: flow %d, %q", flow, p)
	}
}

// sealFrame seals one frame as c's peer would, past SendDatagram's own
// checks, so a test can play a peer that sends what it should not.
func sealFrame(c *Conn, kind Kind, body []byte) {
	c.e.lock()
	c.sendFrame(kind, body)
	c.e.unlock()
}

// A connection that negotiated direct-udp carries DATAGRAM frames both
// ways, the flow id and the payload untouched, an empty payload and one of
// MaxDatagramBody included (transport.md §4.5).
func TestDatagramsTravelOnAConnectionThatNegotiatedDirectUDP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, forwarding)
		client, server, _ := s.connectWith(clientAddr.String(), jumpOffer)
		if !slices.Equal(client.Channels(), forwarding) || !slices.Equal(server.Channels(), forwarding) {
			t.Fatalf("channels: client %v, server %v", client.Channels(), server.Channels())
		}
		for _, payload := range [][]byte{[]byte("a packet of B"), nil, bytes.Repeat([]byte{0xa5}, MaxDatagramBody)} {
			for _, dir := range []struct{ from, to *Conn }{{client, server}, {server, client}} {
				if err := dir.from.SendDatagram(0xbeef, payload); err != nil {
					t.Fatal(err)
				}
				flow, got := recvDatagram(t, dir.to)
				if flow != 0xbeef || !bytes.Equal(got, payload) {
					t.Errorf("got flow %#x and %d bytes, want 0xbeef and %d", flow, len(got), len(payload))
				}
			}
		}
		if err := client.SendDatagram(1, make([]byte, MaxDatagramBody+1)); err == nil {
			t.Error("a datagram over MaxDatagramBody was sent")
		}
	})
}

// A DATAGRAM frame is queued only on a connection that negotiated
// direct-udp; on any other it is dropped and counted, even from the
// genuine peer, and a body too short for a flow id is ignored
// (transport.md §4.5).
func TestADatagramFrameIsDroppedUnlessDirectUDPWasNegotiated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetup(t, 10*time.Millisecond)
		client, server, _ := s.connectOffering(clientAddr.String(), []handshake.ChannelType{handshake.ChannelAgent})
		if server.Carries(handshake.ChannelDirectUDP) {
			t.Fatal("a server without the forward role negotiated direct-udp")
		}
		if err := server.SendDatagram(1, []byte("x")); !errors.Is(err, ErrNoDatagrams) {
			t.Errorf("SendDatagram without direct-udp: %v", err)
		}
		sealFrame(server, KindDatagram, []byte{1, 0, 'x'})
		exchange(t, client, server, "after")
		noDatagram(t, client)
		if got := client.Stats().DatagramRefused; got != 1 {
			t.Errorf("DatagramRefused = %d, want 1", got)
		}

		// With direct-udp, a body of 0 or 1 bytes has no flow id.
		s = newSetupServing(t, 10*time.Millisecond, terminalServer)
		client, server, _ = s.connectWith(clientAddr.String(), terminalOffer)
		sealFrame(server, KindDatagram, nil)
		sealFrame(server, KindDatagram, []byte{7})
		exchange(t, client, server, "after")
		noDatagram(t, client)
		if st := client.Stats(); st.DatagramRefused != 0 || st.DatagramQueueFull != 0 {
			t.Errorf("short bodies were counted as %+v", st)
		}
	})
}

// A connection with jumped seals no data packet over wire.MaxHandshake:
// the largest Send, SendChannel, SendChaff and SendDatagram it allows, the
// handshake and a rekey all fit in a jump host's DATAGRAM frame
// (transport.md §4.5, jump.md §7.3, §8).
func TestAJumpedConnectionNeverSendsAPacketOver1200Bytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, terminalServer)
		// The tap runs on the sender's goroutine, so largest is shared.
		var mu sync.Mutex
		largest := 0
		s.net.setTap(func(p memPacket) []memPacket {
			mu.Lock()
			largest = max(largest, len(p.data))
			mu.Unlock()
			return []memPacket{p}
		})
		client, server, _ := s.connectWith(clientAddr.String(), Offer{Channels: terminalServer, Jumped: true})
		for _, c := range []*Conn{client, server} {
			if !c.Jumped() || c.MaxPayload() != JumpedMaxPayload {
				t.Fatalf("jumped %v, MaxPayload %d", c.Jumped(), c.MaxPayload())
			}
		}
		for _, dir := range []struct{ from, to *Conn }{{client, server}, {server, client}} {
			big := make([]byte, JumpedMaxPayload)
			for name, send := range map[string]func([]byte) error{"Send": dir.from.Send, "SendChannel": dir.from.SendChannel} {
				if err := send(big); err != nil {
					t.Fatalf("%s of JumpedMaxPayload: %v", name, err)
				}
				if err := send(append(big, 0)); err == nil {
					t.Errorf("%s of JumpedMaxPayload+1 was sent", name)
				}
			}
			if err := dir.from.SendChaff(FrameOverhead + JumpedMaxPayload); err != nil {
				t.Fatal(err)
			}
			if err := dir.from.SendChaff(FrameOverhead + JumpedMaxPayload + 1); err == nil {
				t.Error("chaff over JumpedMaxPayload was sent")
			}
			if err := dir.from.SendDatagram(1, make([]byte, JumpedMaxPayload-flowIDSize)); err != nil {
				t.Fatal(err)
			}
			if err := dir.from.SendDatagram(1, make([]byte, JumpedMaxPayload-flowIDSize+1)); err == nil {
				t.Error("a datagram frame over JumpedMaxPayload was sent")
			}
			recv(t, dir.to)
			recvChannel(t, dir.to)
			recvDatagram(t, dir.to)
		}
		// A rekey: REKEY_RESP is the largest control frame.
		time.Sleep(RekeyAfter)
		exchange(t, client, server, "after the rekey")
		time.Sleep(time.Second)
		mu.Lock()
		defer mu.Unlock()
		if largest != wire.MaxHandshake {
			t.Errorf("the largest packet was %d bytes, want exactly %d (msg1 and full frames)", largest, wire.MaxHandshake)
		}
	})
}

// A connection without jumped keeps the full payload.
func TestADirectConnectionKeepsTheFullPayload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, terminalServer)
		client, server, _ := s.connectWith(clientAddr.String(), terminalOffer)
		for _, c := range []*Conn{client, server} {
			if c.Jumped() || c.MaxPayload() != MaxPayload {
				t.Errorf("jumped %v, MaxPayload %d", c.Jumped(), c.MaxPayload())
			}
		}
	})
}

// A client through a jump host refuses a server that does not answer
// jumped, at once and with ErrNotJumped, rather than wait (jump.md §7.3).
func TestAClientThroughAJumpHostRefusesAServerWithoutJumped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := serverHello
		serverHello.Features = nil
		defer func() { serverHello = old }()
		s := newSetup(t, 10*time.Millisecond)
		cred, key := s.mint()
		csock := s.net.listen(clientAddr.String())
		began := time.Now()
		_, err := DialWith(context.Background(), csock, serverAddr, cred, key,
			Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal}, Jumped: true}, nil)
		if !errors.Is(err, handshake.ErrNotJumped) {
			t.Fatalf("got %v", err)
		}
		if waited := time.Since(began); waited > time.Second {
			t.Errorf("Dial took %v to fail", waited)
		}
	})
}

// Datagrams have their own queue: a CHANNEL queue that nobody reads does
// not hold them back, and a full datagram queue does not stop streams
// (transport.md §4.5).
func TestDatagramsDoNotWaitBehindAStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, forwarding)
		client, server, _ := s.connectWith(clientAddr.String(), jumpOffer)

		// delivered lets the network deliver everything in flight, in
		// virtual time, and waits until every goroutine has handled it.
		delivered := func() {
			time.Sleep(time.Second)
			synctest.Wait()
		}

		for i := range recvQueue + 8 {
			if err := client.SendChannel(fmt.Appendf(nil, "stream %d", i)); err != nil {
				t.Fatal(err)
			}
		}
		delivered()
		if got := server.Stats().ChannelQueueFull; got != 8 {
			t.Fatalf("ChannelQueueFull = %d, want 8", got)
		}
		if err := client.SendDatagram(3, []byte("B's packet")); err != nil {
			t.Fatal(err)
		}
		if flow, got := recvDatagram(t, server); flow != 3 || string(got) != "B's packet" {
			t.Errorf("got flow %d, %q", flow, got)
		}
		for range recvQueue {
			recvChannel(t, server)
		}

		for i := range datagramQueue + 5 {
			if err := client.SendDatagram(uint16(i), nil); err != nil {
				t.Fatal(err)
			}
		}
		delivered()
		if got := server.Stats().DatagramQueueFull; got != 5 {
			t.Fatalf("DatagramQueueFull = %d, want 5", got)
		}
		if err := client.SendChannel([]byte("still a stream")); err != nil {
			t.Fatal(err)
		}
		if got := recvChannel(t, server); string(got) != "still a stream" {
			t.Errorf("got %q", got)
		}
	})
}

// A jump connection has no terminal, and still carries CHANNEL frames:
// the gate is the type, not the count of types (transport.md §4.4).
func TestAJumpConnectionCarriesChannelFramesWithoutATerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, forwarding)
		client, server, _ := s.connectWith(clientAddr.String(), jumpOffer)
		if client.Carries(handshake.ChannelTerminal) {
			t.Fatal("a jump connection carries the terminal")
		}
		if err := server.SendChannel([]byte("ACCEPT")); err != nil {
			t.Fatal(err)
		}
		if got := recvChannel(t, client); string(got) != "ACCEPT" {
			t.Errorf("got %q", got)
		}
		if got := client.Stats().ChannelRefused; got != 0 {
			t.Errorf("ChannelRefused = %d", got)
		}
	})
}

// A jump server answers no client that offers the terminal, and a
// terminal server none that offers only forwarding: each sends nothing,
// so the client's Dial runs out of time (transport.md §3.6).
func TestEachServerRefusesTheOtherModesClient(t *testing.T) {
	for _, tc := range []struct {
		name   string
		server []handshake.ChannelType
		offer  Offer
	}{
		{"a jump server", forwarding, terminalOffer},
		{"a terminal server", terminalServer, jumpOffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSetupServing(t, 10*time.Millisecond, tc.server)
				cred, key := s.mint()
				csock := s.net.listen(clientAddr.String())
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if _, err := DialWith(ctx, csock, serverAddr, cred, key, tc.offer, nil); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("got %v", err)
				}
				if got := s.net.received(clientAddr); got != 0 {
					t.Errorf("the server sent the client %d bytes", got)
				}
			})
		})
	}
}
