package transport

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/hostname"
)

// FuzzReceive feeds the server's receive path whatever the fuzzer makes,
// from the client's own address, on a live connection. The invariants
// (transport.md §5, §11): a datagram the server refuses changes neither the
// window, the keys, the epoch, the peer, the amplification counters nor any
// rekey or path state; and the only datagrams it accepts are genuine ones
// the client sealed, each once.
//
// It runs outside synctest (a fuzz worker lives for minutes), on a memNet
// with no delay, so the setup is a real, quick handshake.
//
// There are three connections, on listeners of their own, and every input
// goes to each. A genuine END closes the connection it reaches (after
// which everything sent to it is an unknown index, refused), so the END
// seeds are sealed for the second, and the first stays open for the rest
// of the corpus. The first negotiated only the terminal and the third
// direct-udp and ui too, so a DATAGRAM frame (transport.md §4.5) is
// queued only on the third, and only with a whole flow id: on the first it
// is dropped and counted, and a short body is ignored, each with no other
// change. Likewise a UI frame (transport.md §4.4, ui.md §3.2), of any
// length, is queued only on the third, and dropped and counted on the
// first.
func FuzzReceive(f *testing.F) {
	type side struct {
		s      *setup
		server *Conn
		from   netip.AddrPort
	}
	// sealed is what the client sealed into a genuine packet.
	type sealed struct {
		side int
		kind Kind
		n    int
	}
	type frame struct {
		kind Kind
		body []byte
	}
	datagrams := []frame{
		{KindDatagram, []byte{1, 0, 'B'}},
		{KindDatagram, []byte{2, 0}},
		{KindDatagram, []byte{3}},
		{KindDatagram, nil},
		{KindUI, []byte("a UI datagram")},
		{KindUI, nil},
	}
	sides := make([]side, 3)
	genuine := map[string]sealed{}
	for i, frames := range [][]frame{append([]frame{
		{KindTerminal, []byte("keystrokes")},
		{KindTerminal, nil},
		{KindKeepalive, keepaliveAnswer},
		{KindKeepalive, keepaliveNone},
		{KindPathChallenge, []byte("12345678")},
		{KindPathResponse, []byte("87654321")},
		{KindRekeyInit1, make([]byte, handshake.RekeyPartSize)},
		{KindRekeyInit2, make([]byte, handshake.RekeyPartSize)},
		{KindRekeyResp, make([]byte, handshake.RekeyRespSize)},
		{KindChaff, []byte("cover")},
		{Kind(0xee), []byte("a later slice")},
	}, datagrams...), {
		// In this order as seeds, so all three are accepted: the END of
		// the wrong length is ignored, and the genuine one closes it.
		{KindEnd, []byte{byte(EndDetached), 0}},
		{KindTerminal, []byte("before the END")},
		{KindEnd, []byte{byte(EndShellExited)}},
	}, append([]frame{
		{KindChannel, []byte("a stream frame")},
	}, datagrams...)} {
		var client, server *Conn
		var s *setup
		if i == 2 {
			third := []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelUI}
			s = newSetupServing(f, 0, third)
			client, server, _ = s.connectWith(clientAddr.String(), Offer{Channels: third})
		} else {
			s = newSetup(f, 0)
			client, server, _ = s.connect(clientAddr.String())
		}
		sides[i] = side{s: s, server: server, from: clientAddr}
		client.e.lock()
		for _, fr := range frames {
			pkt := must(client.cur.seal(fr.kind, fr.body))
			genuine[string(pkt)] = sealed{side: i, kind: fr.kind, n: len(fr.body)}
			f.Add(pkt)
		}
		client.e.unlock()
	}
	f.Add([]byte{TypeData})
	f.Add([]byte{TypeMsg1, handshake.WireVersion})

	used := map[string]bool{}
	f.Fuzz(func(t *testing.T, pkt []byte) {
		accepted := 0
		for i, sd := range sides {
			sd.s.l.e.lock()
			before := snapshotLocked(sd.server)
			dropped := totalDrops(sd.s.l.e.drops.count)
			queued, refusedDatagrams := len(sd.server.dgramq), sd.server.stats.DatagramRefused
			queuedUI, refusedUI := len(sd.server.uiq), sd.server.stats.UIRefused
			sd.s.l.handle(pkt, path{remote: sd.from})
			refused := totalDrops(sd.s.l.e.drops.count) > dropped
			after := snapshotLocked(sd.server)
			queuedNow, refusedNow := len(sd.server.dgramq), sd.server.stats.DatagramRefused
			queuedUINow, refusedUINow := len(sd.server.uiq), sd.server.stats.UIRefused
			sd.s.l.e.unlock()
			if refused {
				if after != before || queuedNow != queued || refusedNow != refusedDatagrams ||
					queuedUINow != queuedUI || refusedUINow != refusedUI {
					t.Fatalf("a refused datagram changed the connection: %+v → %+v", before, after)
				}
				continue
			}
			accepted++
			// Only a genuine DATAGRAM with a flow id, on the connection
			// that negotiated direct-udp, reaches RecvDatagram; on one
			// without it, it is counted and nothing else.
			g := genuine[string(pkt)]
			isDatagram := g.side == i && g.kind == KindDatagram
			wantQueued := isDatagram && i == 2 && g.n >= flowIDSize
			wantRefused := isDatagram && i != 2
			if (queuedNow == queued+1) != wantQueued || (refusedNow == refusedDatagrams+1) != wantRefused {
				t.Fatalf("side %d: a %v frame of %d bytes queued %d datagrams and refused %d",
					i, g.kind, g.n, queuedNow-queued, refusedNow-refusedDatagrams)
			}
			if queuedNow == queued+1 {
				// Keep the queue from filling over a long campaign.
				<-sd.server.dgramq
			}
			// Only a genuine UI frame, on the connection that negotiated
			// ui, reaches RecvUI; on one without it, it is counted and
			// nothing else.
			isUI := g.side == i && g.kind == KindUI
			if (queuedUINow == queuedUI+1) != (isUI && i == 2) || (refusedUINow == refusedUI+1) != (isUI && i != 2) {
				t.Fatalf("side %d: a %v frame of %d bytes queued %d UI payloads and refused %d",
					i, g.kind, g.n, queuedUINow-queuedUI, refusedUINow-refusedUI)
			}
			if queuedUINow == queuedUI+1 {
				<-sd.server.uiq
			}
		}
		if accepted == 0 {
			return
		}
		if _, ok := genuine[string(pkt)]; !ok || accepted > 1 {
			t.Fatalf("a datagram the client never sealed was accepted: %x", pkt)
		}
		if used[string(pkt)] {
			t.Fatalf("a genuine datagram was accepted twice: %x", pkt)
		}
		used[string(pkt)] = true
	})
}

func totalDrops(d [reasons]uint64) uint64 {
	var n uint64
	for _, c := range d {
		n += c
	}
	return n
}

// FuzzInitSlot drives the responder's one reassembly slot for REKEY_INIT
// halves (transport.md §6.4) with any sequence of halves, checked against a
// reference written the obvious way: the slot hands over a pair only when
// it holds both halves of one idx_I', those are the latest of each half
// since the slot last started on that idx_I', they join into one INIT, and
// the slot is then empty. Whatever arrives, it holds at most two halves.
func FuzzInitSlot(f *testing.F) {
	f.Add([]byte{0, 1, 1, 1})
	f.Add([]byte{0, 1, 1, 2, 0, 1})
	f.Fuzz(func(t *testing.T, script []byte) {
		var slot initSlot
		type ref struct {
			idx  uint32
			half [2][]byte
		}
		var want ref
		// Each step is two bytes: which half, and a small idx_I' (0 is
		// allowed here: JoinRekeyInit is what refuses it).
		for i := 0; i+1 < len(script); i += 2 {
			which, idx := int(script[i]&1), uint32(script[i+1]%4)
			body := make([]byte, handshake.RekeyPartSize)
			binary.LittleEndian.PutUint32(body, idx)
			body[4], body[5] = byte(i), byte(which) // tell the halves apart

			if idx != want.idx {
				want = ref{idx: idx}
			}
			want.half[which] = body
			complete := want.half[0] != nil && want.half[1] != nil

			parts, ok := slot.add(which, body)
			if ok != complete {
				t.Fatalf("step %d: handed over %v, the reference says %v", i/2, ok, complete)
			}
			if !ok {
				continue
			}
			if !bytes.Equal(parts[0], want.half[0]) || !bytes.Equal(parts[1], want.half[1]) {
				t.Fatalf("step %d: handed over halves that were not the latest", i/2)
			}
			if _, _, err := handshake.JoinRekeyInit(parts); err != nil && idx != 0 {
				t.Fatalf("step %d: the halves do not join: %v", i/2, err)
			}
			if slot.half[0] != nil || slot.half[1] != nil {
				t.Fatalf("step %d: the slot kept halves after handing them over", i/2)
			}
			want = ref{}
		}
	})
}

// FuzzParseRevoked: a REVOKED body the client accepts re-encodes to the
// same bytes, or, when its name part is dropped, to exactly its address
// part, so the parser accepts the grammar of transport.md §8.3 and nothing
// looser; and a name it returns is a valid claim.
func FuzzParseRevoked(f *testing.F) {
	f.Add(revokedBody(time.UnixMilli(1_700_000_000_000), netip.MustParseAddrPort("192.0.2.1:60001"), ""))
	f.Add(revokedBody(time.UnixMilli(1), netip.MustParseAddrPort("[2001:db8::1]:22"), ""))
	f.Add(revokedBody(time.UnixMilli(1), netip.MustParseAddrPort("127.0.0.1:41234"), "desktop"))
	f.Add(revokedBody(time.UnixMilli(1), netip.MustParseAddrPort("[2001:db8::1]:22"), strings.Repeat("h", 63)))
	f.Add(append(revokedBody(time.UnixMilli(1), netip.MustParseAddrPort("192.0.2.1:1"), ""), 3, 'a', '_', 'b'))
	f.Fuzz(func(t *testing.T, b []byte) {
		by, host, at, ok := parseRevoked(b)
		if !ok {
			return
		}
		again := revokedBody(at, by, host)
		if !bytes.HasPrefix(b, again) || len(again) != len(b) && host != "" {
			t.Fatalf("%x parsed as %v, %q at %v, which encodes as %x", b, by, host, at, again)
		}
		if host != "" && (len(host) > 63 || !hostname.Valid(host) || len(b) != len(again)) {
			t.Fatalf("%x gave host %q", b, host)
		}
		if host == "" && len(again) < len(b) {
			// The address part alone is a body too, and means the same.
			if by2, host2, at2, ok := parseRevoked(again); !ok || by2 != by || host2 != "" || !at2.Equal(at) {
				t.Fatalf("%x without its name part read as %v, %q, %v, %v", b, by2, host2, at2, ok)
			}
		}
	})
}
