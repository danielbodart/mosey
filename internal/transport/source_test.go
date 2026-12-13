package transport

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"
)

// The server answers from the address the client sent to (server.md §2.2,
// transport.md §7.3): its socket is bound to the wildcard, and a reply
// from another of the host's addresses would not pass the client's NAT.

// serverSources records, under the network's lock, the source of every
// packet the server sends to the client from now on.
func serverSources(n *memNet) *[]memPacket {
	var got []memPacket
	n.setTap(func(p memPacket) []memPacket {
		if p.to == clientAddr {
			got = append(got, p)
		}
		return []memPacket{p}
	})
	return &got
}

func TestEveryServerPacketLeavesFromTheAddressTheClientDialled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMultiSetup(t, 10*time.Millisecond)
		s.dial = serverAddr2
		got := serverSources(s.net)
		client, server, _ := s.connect(clientAddr.String())
		for i := range 5 {
			exchange(t, client, server, string(rune('a'+i)))
		}
		sent := read(s.net, got)
		if len(sent) == 0 {
			t.Fatal("the server sent the client nothing")
		}
		for _, p := range sent {
			if p.from != serverAddr2 {
				t.Fatalf("a %d-byte packet (type %#x) left from %v, not %v, which the client dialled", len(p.data), p.data[0], p.from, serverAddr2)
			}
		}
	})
}

func TestPacketsThatComeToAnotherServerAddressAreChallengedThereBeforeRepliesMove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMultiSetup(t, 10*time.Millisecond)
		client, server, _ := s.connect(clientAddr.String())
		exchange(t, client, server, "before")

		// The route to the server changes on its side: the client's
		// packets now reach its other address.
		var challenges, toClient []memPacket
		s.net.setTap(func(p memPacket) []memPacket {
			switch {
			case p.from == clientAddr && p.to == serverAddr:
				p.to = serverAddr2
			case p.to == clientAddr:
				toClient = append(toClient, p)
				if len(p.data) == pathFrameSize && p.from == serverAddr2 {
					challenges = append(challenges, p)
				}
			}
			return []memPacket{p}
		})
		exchange(t, client, server, "rerouted")
		time.Sleep(time.Second)

		if n := len(read(s.net, &challenges)); n == 0 {
			t.Fatal("the server never challenged the new path from the address it came to")
		}
		server.e.lock()
		peer := server.peer
		server.e.unlock()
		if peer != (path{remote: clientAddr, local: serverAddr2.Addr()}) {
			t.Fatalf("the server's path is %v", peer)
		}
		if got := peerChanges(server); len(got) != 0 {
			t.Errorf("the client's address did not change, but the server said %+v", got)
		}
		s.net.locked(func() { toClient = nil })
		exchange(t, client, server, "after")
		for _, p := range read(s.net, &toClient) {
			if p.from != serverAddr2 {
				t.Fatalf("after the move a packet left from %v", p.from)
			}
		}
	})
}

func TestAForgedOrReplayedPacketToAnotherServerAddressMovesNoReplySource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMultiSetup(t, 10*time.Millisecond)
		client, server, _ := s.connect(clientAddr.String())
		var captured []byte
		s.net.setTap(func(p memPacket) []memPacket {
			if p.to == serverAddr && captured == nil {
				captured = bytes.Clone(p.data)
				return nil
			}
			return []memPacket{p}
		})
		client.Send([]byte("the genuine keystrokes"))
		time.Sleep(time.Second)
		s.net.setTap(nil)
		captured = read(s.net, &captured)
		elsewhere := path{remote: clientAddr, local: serverAddr2.Addr()}

		before := snapshotConn(server)
		for at := range captured {
			bad := bytes.Clone(captured)
			bad[at] ^= 0x01
			s.l.e.lock()
			s.l.handle(bad, elsewhere)
			s.l.e.unlock()
			if after := snapshotConn(server); after != before {
				t.Fatalf("a forgery (byte %d) to %v changed the connection: %+v → %+v", at, serverAddr2, before, after)
			}
		}

		s.l.e.lock()
		s.l.handle(captured, path{remote: clientAddr, local: serverAddr.Addr()})
		s.l.e.unlock()
		if got := string(recv(t, server)); got != "the genuine keystrokes" {
			t.Fatalf("got %q", got)
		}
		landed := snapshotConn(server)
		// The same packet again, to the other address: authentic, but not
		// the newest, so it moves nothing.
		s.l.e.lock()
		s.l.handle(captured, elsewhere)
		s.l.e.unlock()
		if after := snapshotConn(server); after.peer != landed.peer || after.cand != landed.cand {
			t.Errorf("a replay to %v moved the path: %+v → %+v", serverAddr2, landed, after)
		}
	})
}

// A packet that came with no destination, on a socket that reports them,
// is not a move to another server address: the path keeps its own.
func TestAPacketWithNoDestinationKeepsThePathsServerAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newMultiSetup(t, 10*time.Millisecond)
		client, server, _ := s.connect(clientAddr.String())
		var captured []byte
		s.net.setTap(func(p memPacket) []memPacket {
			if p.to == serverAddr && captured == nil {
				captured = bytes.Clone(p.data)
				return nil
			}
			return []memPacket{p}
		})
		client.Send([]byte("no destination"))
		time.Sleep(time.Second)
		s.net.setTap(nil)
		captured = read(s.net, &captured)
		before := snapshotConn(server)
		s.l.e.lock()
		s.l.handle(captured, path{remote: clientAddr})
		s.l.e.unlock()
		if got := string(recv(t, server)); got != "no destination" {
			t.Fatalf("got %q", got)
		}
		if after := snapshotConn(server); after.peer != before.peer || after.cand != "" {
			t.Errorf("the path moved: %+v -> %+v", before, after)
		}
	})
}
