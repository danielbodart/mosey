package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
)

// The UI channel's frames (G20 (2), transport.md §4.2, §4.4, ui.md §3.2).

// The UI channel is SSP's Datagrams for the UI's own endpoint.
var _ ssp.Datagrams = UIDatagrams{}

// A UIDatagrams that Conn.UI did not make has no connection: it returns
// an error, not a nil-pointer panic.
func TestAZeroUIDatagramsReturnsAnErrorAndDoesNotPanic(t *testing.T) {
	var d UIDatagrams
	if err := d.Send([]byte("x")); !errors.Is(err, errNoUIConn) {
		t.Errorf("Send = %v, want errNoUIConn", err)
	}
	if _, err := d.Recv(context.Background()); !errors.Is(err, errNoUIConn) {
		t.Errorf("Recv = %v, want errNoUIConn", err)
	}
}

var (
	uiOffer  = []handshake.ChannelType{handshake.ChannelUI}
	uiServer = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent, handshake.ChannelUI}
)

// recvUI waits for a UI payload, failing after a long virtual while.
func recvUI(t *testing.T, c *Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := c.RecvUI(ctx)
	if err != nil {
		t.Fatalf("RecvUI: %v", err)
	}
	return p
}

// noUI says that no UI payload is queued.
func noUI(t *testing.T, c *Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if p, err := c.RecvUI(ctx); err == nil {
		t.Fatalf("a UI payload was delivered: %q", p)
	}
}

// noTerminal says that no terminal payload is queued.
func noTerminal(t *testing.T, c *Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if p, err := c.Recv(ctx); err == nil {
		t.Fatalf("a terminal payload was delivered: %q", p)
	}
}

// exchangeUI sends a UI payload each way, through UI(), and checks it
// arrives.
func exchangeUI(t *testing.T, client, server *Conn, what string) {
	t.Helper()
	for _, dir := range []struct {
		from, to *Conn
		tag      string
	}{{client, server, "c:"}, {server, client, "s:"}} {
		if err := dir.from.UI().Send([]byte(dir.tag + what)); err != nil {
			t.Fatalf("UI Send: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		got, err := dir.to.UI().Recv(ctx)
		cancel()
		if err != nil || string(got) != dir.tag+what {
			t.Fatalf("UI Recv: %q, %v; want %q", got, err, dir.tag+what)
		}
	}
}

// A client that offers ui and a server that has it agree on it, and UI
// payloads travel both ways untouched, an empty one and one of MaxPayload
// included. They reach only RecvUI, and terminal payloads reach only
// Recv: the UI is its own SSP instance (ui.md §3.2).
func TestUIFramesTravelBothWaysAndStayApartFromTheTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, uiServer)
		client, server, _ := s.connectOffering(clientAddr.String(), uiOffer)
		want := []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelUI}
		if !slices.Equal(client.Channels(), want) || !slices.Equal(server.Channels(), want) {
			t.Fatalf("channels: client %v, server %v; want %v", client.Channels(), server.Channels(), want)
		}
		for _, payload := range [][]byte{[]byte("a UI datagram"), nil, bytes.Repeat([]byte{0x5a}, MaxPayload)} {
			for _, dir := range []struct{ from, to *Conn }{{client, server}, {server, client}} {
				if err := dir.from.SendUI(payload); err != nil {
					t.Fatal(err)
				}
				if got := recvUI(t, dir.to); !bytes.Equal(got, payload) {
					t.Errorf("got %d bytes, want %d", len(got), len(payload))
				}
				noTerminal(t, dir.to)
			}
		}
		if err := client.Send([]byte("a key")); err != nil {
			t.Fatal(err)
		}
		if got := string(recv(t, server)); got != "a key" {
			t.Errorf("Recv got %q", got)
		}
		noUI(t, server)
		if st := client.Stats(); st.UIRefused != 0 || st.UIQueueFull != 0 {
			t.Errorf("client stats %+v", st)
		}
	})
}

// A UI frame is queued only on a connection that negotiated ui. On any
// other it is dropped and counted, even from the genuine peer: a client
// that did not offer ui, and a server that does not have it (G20 (10),
// transport.md §4.4).
func TestAUIFrameIsDroppedAndCountedUnlessUIWasNegotiated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, c := range []struct {
			name    string
			serving []handshake.ChannelType
			offer   []handshake.ChannelType
		}{
			{"the client did not offer ui", uiServer, nil},
			{"the server does not have ui", serverChannels, uiOffer},
		} {
			s := newSetupServing(t, 10*time.Millisecond, c.serving)
			client, server, _ := s.connectOffering(clientAddr.String(), c.offer)
			if client.Carries(handshake.ChannelUI) || server.Carries(handshake.ChannelUI) {
				t.Fatalf("%s: the connection says it carries ui", c.name)
			}
			for _, dir := range []struct{ from, to *Conn }{{server, client}, {client, server}} {
				// SendUI does not refuse it (it goes under the rules of
				// Send); the receiver is what drops it.
				if err := dir.from.SendUI([]byte("a surface")); err != nil {
					t.Fatal(err)
				}
				exchange(t, client, server, "after")
				noUI(t, dir.to)
				if got := dir.to.Stats().UIRefused; got != 1 {
					t.Errorf("%s: UIRefused = %d, want 1", c.name, got)
				}
			}
		}
	})
}

// The UI queue is its own: a UI channel that nobody reads overflows and
// counts its drops, and the terminal's payloads still all arrive.
// Likewise a full terminal queue does not stop UI payloads (ui.md §3.2).
func TestAFullUIQueueDoesNotStopTheTerminalNorTheReverse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 10*time.Millisecond, uiServer)
		client, server, _ := s.connectOffering(clientAddr.String(), uiOffer)
		for i := range recvQueue + 10 {
			if err := client.SendUI([]byte(fmt.Sprint(i))); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Second)
		if got := server.Stats().UIQueueFull; got != 10 {
			t.Errorf("UIQueueFull = %d, want 10", got)
		}
		exchange(t, client, server, "with the UI queue full")
		if got := server.Stats().QueueFull; got != 0 {
			t.Errorf("QueueFull = %d, want 0", got)
		}
		for range recvQueue {
			recvUI(t, server)
		}

		for i := range recvQueue + 10 {
			if err := client.Send([]byte(fmt.Sprint(i))); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Second)
		if got := server.Stats().QueueFull; got != 10 {
			t.Errorf("QueueFull = %d, want 10", got)
		}
		if err := client.SendUI([]byte("a surface")); err != nil {
			t.Fatal(err)
		}
		if got := string(recvUI(t, server)); got != "a surface" {
			t.Errorf("RecvUI got %q", got)
		}
	})
}

// A UI payload is bounded like a terminal payload: MaxPayload, or
// JumpedMaxPayload through a jump host (ui.md §3.2, transport.md §4.5).
func TestAUIPayloadOverTheConnectionsMaxPayloadIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, jumped := range []bool{false, true} {
			s := newSetupServing(t, 10*time.Millisecond, uiServer)
			client, _, _ := s.connectWith(clientAddr.String(),
				Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelUI}, Jumped: jumped})
			limit := client.MaxPayload()
			if want := map[bool]int{false: MaxPayload, true: JumpedMaxPayload}[jumped]; limit != want {
				t.Fatalf("jumped %v: MaxPayload %d, want %d", jumped, limit, want)
			}
			if err := client.SendUI(make([]byte, limit)); err != nil {
				t.Errorf("jumped %v: a UI payload of %d: %v", jumped, limit, err)
			}
			if err := client.SendUI(make([]byte, limit+1)); err == nil {
				t.Errorf("jumped %v: a UI payload of %d was sent", jumped, limit+1)
			}
		}
	})
}

// The UI shares the connection's keys and path: after a rekey and after
// a roam, UI payloads still travel both ways, with no keys or socket of
// their own (ui.md §3.2).
func TestTheUIChannelFollowsTheConnectionThroughARekeyAndARoam(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSetupServing(t, 20*time.Millisecond, uiServer)
		client, server, csock := s.connectOffering(clientAddr.String(), uiOffer)
		exchangeUI(t, client, server, "before")
		_, epoch0, _ := roots(client)
		time.Sleep(RekeyAfter + 5*time.Second)
		exchangeUI(t, client, server, "starting the rekey")
		time.Sleep(5 * time.Second)
		if _, epoch, _ := roots(client); epoch == epoch0 {
			t.Fatal("no rekey happened")
		}
		exchangeUI(t, client, server, "after the rekey")

		moved := netip.MustParseAddrPort("198.51.100.99:41000")
		csock.rebind(moved.String())
		client.LocalAddressChanged()
		time.Sleep(200 * time.Millisecond)
		if server.Peer() != moved {
			t.Fatalf("the server still sends to %v", server.Peer())
		}
		exchangeUI(t, client, server, "after the roam")
	})
}
