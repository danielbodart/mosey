package channel

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// FuzzParseFrame: whatever ParseFrame accepts, Marshal writes back with
// the same fields, and a tail of any bytes after them changes nothing
// (agent.md §5.1, versioning.md §7 item 4). acceptType is the type of the
// stream an ACCEPT names, as the side that opened it knows it, so the
// address of a direct-tcp or direct-udp ACCEPT is read (jump.md §4.3).
//
// Each body also goes to a server mux and a client mux that hold streams
// of every kind: it changes no stream but the one it names, and a body
// that is refused (a bad host, port or address among them, jump.md §4.2,
// §4.3), or a second live direct-udp flow with the same low 16 bits
// (§4.5), changes nothing but a reset of that one stream (agent.md §5.7).
func FuzzParseFrame(f *testing.F) {
	ip4 := netip.MustParseAddr("192.0.2.7")
	ip6 := netip.MustParseAddr("2001:db8::7")
	for _, fr := range []Frame{
		{Stream: 1, Op: OpOpen, Type: 1, Window: RecvBuffer},
		{Stream: 1, Op: OpAccept, Window: RecvBuffer},
		{Stream: 3, Op: OpData, Offset: 7, Data: []byte("hello"), Fin: true},
		{Stream: 3, Op: OpData, Offset: 0, Data: bytes.Repeat([]byte{0xAA}, MaxData)},
		{Stream: 5, Op: OpAck, Offset: 99, Window: 12, Fin: true},
		{Stream: 7, Op: OpReset, Reason: ReasonGone},
		{Stream: 7, Op: OpReset, Reason: ReasonUnreachable},
		{Stream: 6, Op: OpOpen, Type: TypeDirectTCP, Window: RecvBuffer, Host: "b.example.", Port: 22},
		{Stream: 6, Op: OpOpen, Type: TypeDirectUDP, Window: RecvBuffer, Host: "2001:db8::1", Port: 60001},
		{Stream: 2 + 1<<16, Op: OpOpen, Type: TypeDirectUDP, Window: RecvBuffer, Host: "10.0.0.2", Port: 60001},
		{Stream: 6, Op: OpOpen, Type: TypeDirectTCP, Window: RecvBuffer, Host: strings.Repeat("a.", 126) + "b", Port: 65535},
	} {
		f.Add(Marshal(fr), uint8(0))
	}
	for _, a := range []netip.Addr{ip4, ip6, netip.AddrFrom16(ip4.As16())} {
		f.Add(Marshal(Frame{Stream: 2, Op: OpAccept, Window: 9, Addr: a}), TypeDirectTCP)
		f.Add(Marshal(Frame{Stream: 4, Op: OpAccept, Window: 9, Addr: a}), TypeDirectUDP)
	}
	// Bad destinations and addresses: each must be refused.
	for _, host := range []string{"", "-a.example", "a..b", ".", "a b", "[::1]", "fe80::1%eth0", strings.Repeat("a", 64)} {
		f.Add(rawOpen(6, TypeDirectTCP, 22, host), uint8(0))
	}
	f.Add(rawOpen(6, TypeDirectUDP, 0, "b.example"), uint8(0))
	f.Add([]byte{2, 0, 0, 0, 2, 0, 0, 1, 0, 5, 1, 2, 3, 4, 5}, TypeDirectTCP)
	f.Add([]byte{2, 0, 0, 0, 2, 0, 0, 1, 0, 0}, TypeDirectTCP)
	f.Add([]byte{1, 0, 0, 0, 0x80, 9, 9}, uint8(0))
	f.Add([]byte{1, 0, 0, 0, 0x7f, 9, 9}, uint8(0))
	f.Add(append(Marshal(Frame{Stream: 7, Op: OpReset, Reason: ReasonGone}), 0xa5), uint8(0))
	f.Fuzz(func(t *testing.T, b []byte, acceptType uint8) {
		opened := func(uint32) uint8 { return acceptType }
		fr, err := ParseFrame(b, opened)
		muxesChangeOnlyTheStreamNamed(t, b)
		if errors.Is(err, ErrIgnored) {
			// Only an op this build does not know, with bit 7 set
			// (versioning.md §3).
			if fixedLen(Op(b[4])) != 0 || b[4]&0x80 == 0 {
				t.Fatalf("ignored % x", b)
			}
			return
		}
		if err != nil {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("a refusal that is not ErrMalformed: %v", err)
			}
			return
		}
		if fr.Op == OpOpen && hasDestination(fr.Type) && (!ValidHost(fr.Host) || fr.Port == 0) {
			t.Fatalf("accepted the destination %q port %d", fr.Host, fr.Port)
		}
		if fr.Op == OpAccept && hasDestination(acceptType) != fr.Addr.IsValid() {
			t.Fatalf("an ACCEPT of type %d read the address %v", acceptType, fr.Addr)
		}
		got := Marshal(fr)
		again, err := ParseFrame(got, opened)
		if err != nil || !frameEqual(again, fr) {
			t.Fatalf("parse then marshal changed the frame:\n in %x\nout %x: %v", b, got, err)
		}
		// The known part is b's: Marshal puts zero padding in place of
		// the tail.
		u := fr.size()
		if !bytes.Equal(got[:u], b[:u]) || len(bytes.Trim(got[u:], "\x00")) != 0 {
			t.Fatalf("the known part changed:\n in %x\nout %x", b, got)
		}
		if len(b) < MaxBody {
			tailed, err := ParseFrame(append(append([]byte{}, b...), 0xa5), opened)
			if err != nil || !frameEqual(tailed, fr) {
				t.Fatalf("a tail changed %x: %v", b, err)
			}
		}
	})
}

// rawOpen is an OPEN of a type with a destination, written by hand so
// that it can carry a destination Marshal would refuse.
func rawOpen(id uint32, typ uint8, port uint16, host string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, id)
	b = append(b, byte(OpOpen), typ)
	b = binary.LittleEndian.AppendUint32(b, RecvBuffer)
	b = binary.LittleEndian.AppendUint16(b, port)
	b = append(b, byte(len(host)))
	return append(b, host...)
}

// recorder is a Datagrams that keeps what is sent and never delivers.
type recorder struct {
	sent [][]byte
	max  int
}

func (r *recorder) SendChannel(b []byte) error {
	r.sent = append(r.sent, bytes.Clone(b))
	return nil
}

func (r *recorder) RecvChannel(ctx context.Context) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *recorder) MaxPayload() int { return r.max }

// fixtureMuxes is a server mux and a client mux, not running, that hold
// streams of each kind and state: on the server, flows and a stream to a
// TCP destination the client opened, and an agent stream it opened; on
// the client, the same seen from the other side, one of them still
// opening. The server's carries the jumped payload, 1170 bytes
// (transport.JumpedMaxPayload, jump.md §7.3). Their owners decide nothing
// until release is closed, and then refuse.
func fixtureMuxes(release chan struct{}) []*Mux {
	accept := func(ctx context.Context, _ Request) (Accepted, error) {
		<-release
		return Accepted{}, ErrRefused
	}
	reached := netip.MustParseAddr("192.0.2.9")
	server := NewMux(&recorder{max: 1170}, Config{Role: Server, Accept: accept})
	client := NewMux(&recorder{max: MaxBody}, Config{Role: Client, Accept: accept})
	add := func(m *Mux, id uint32, r Request, st state) *Stream {
		s := m.newStream(id, r, st)
		s.peerLimit = RecvBuffer
		if hasDestination(r.Type) && st == stateOpen {
			s.reached = reached
		}
		if st == stateOpen {
			close(s.opened)
		}
		return s
	}
	udp := Request{Type: TypeDirectUDP, Host: "b.example", Port: 60001}
	tcp := Request{Type: TypeDirectTCP, Host: "b.example", Port: 22}
	add(server, 2, udp, stateOpen)
	add(server, 4, tcp, stateOpen).rbuf = []byte("held")
	add(server, 6, udp, stateAccepting)
	add(server, 1, agentStream, stateOpen)
	add(client, 2, udp, stateOpen)
	add(client, 4, tcp, stateOpen)
	s := add(client, 6, tcp, stateOpening)
	s.openBy, s.rtoAt = time.Now().Add(OpenTimeout), time.Now().Add(InitialRTO)
	add(client, 1, agentStream, stateOpen)
	return []*Mux{server, client}
}

// streamState is what a stream's peer can change, for comparing.
func streamState(s *Stream) string {
	return fmt.Sprintf("state %d type %d %s:%d reached %v una %d nxt %d max %d limit %d next %d fin %v@%d rbuf %q sbuf %d fins %v %v %v eof %v",
		s.state, s.typ, s.host, s.port, s.reached, s.sUna, s.sNxt, s.sMax, s.peerLimit, s.rNext, s.rFin, s.rFinAt, s.rbuf, len(s.sbuf), s.finQueued, s.finSent, s.finAcked, s.eofRead)
}

func muxState(m *Mux) map[uint32]string {
	out := map[uint32]string{}
	for id, s := range m.streams {
		out[id] = streamState(s)
	}
	return out
}

// muxesChangeOnlyTheStreamNamed gives b to each fixture mux and checks
// agent.md §5.7: no stream but the one b names changes, and when b is
// refused (it does not parse, or it is a direct-udp OPEN whose low 16 bits
// are a live flow's), that one is unchanged or reset, nothing is made, and
// all that is sent is a RESET of it.
func muxesChangeOnlyTheStreamNamed(t *testing.T, b []byte) {
	release := make(chan struct{})
	defer close(release)
	for _, m := range fixtureMuxes(release) {
		m.mu.Lock()
		before := muxState(m)
		live := m.live
		f, err := ParseFrame(b, m.openedType)
		duplicateFlow := err == nil && f.Op == OpOpen && f.Type == TypeDirectUDP && m.streams[f.Stream] == nil &&
			m.peerOpens(f.Stream) && m.liveFlow(uint16(f.Stream)) != nil
		m.mu.Unlock()

		m.receive(b)

		m.mu.Lock()
		after := muxState(m)
		liveAfter := m.live
		sent := m.d.(*recorder).sent
		m.mu.Unlock()
		var id uint32
		named := len(b) >= 4
		if named {
			id = binary.LittleEndian.Uint32(b)
		}
		for other, st := range before {
			if named && other == id {
				continue
			}
			if after[other] != st {
				t.Fatalf("role %d: % x changed stream %d, which it does not name:\n%s\n%s", m.cfg.Role, b, other, st, after[other])
			}
		}
		for other := range after {
			if _, ok := before[other]; !ok && (!named || other != id) {
				t.Fatalf("role %d: % x made stream %d, which it does not name", m.cfg.Role, b, other)
			}
		}
		refused := errors.Is(err, ErrMalformed) || duplicateFlow
		if errors.Is(err, ErrIgnored) && (len(sent) != 0 || len(after) != len(before) || liveAfter != live) {
			t.Fatalf("role %d: an ignorable frame % x changed something", m.cfg.Role, b)
		}
		if !refused {
			continue
		}
		if was, ok := before[id]; ok {
			if now, still := after[id]; still && now != was {
				t.Fatalf("role %d: a refused % x changed stream %d:\n%s\n%s", m.cfg.Role, b, id, was, now)
			}
		} else if _, made := after[id]; made {
			t.Fatalf("role %d: a refused % x made stream %d", m.cfg.Role, b, id)
		}
		for _, body := range sent {
			r, err := ParseFrame(body, nil)
			if err != nil || r.Op != OpReset || r.Stream != id {
				t.Fatalf("role %d: a refused % x was answered with % x", m.cfg.Role, b, body)
			}
		}
		if duplicateFlow && (len(sent) != 1 || sent[0][5] != byte(ReasonProtocol) || len(after) != len(before)) {
			t.Fatalf("role %d: a second flow % x was not reset as a protocol error alone", m.cfg.Role, b)
		}
	}
}

// FuzzMux: a peer that sends anything at all, after opening one stream,
// never panics the mux, never makes a stream hold more than its buffers,
// never leaves more than MaxStreams live, and a frame that does not parse
// changes nothing but the stream it names (agent.md §5.7).
func FuzzMux(f *testing.F) {
	f.Add(Marshal(Frame{Stream: 1, Op: OpData, Data: []byte("abc"), Fin: true}), Marshal(Frame{Stream: 1, Op: OpAck, Offset: 0, Window: 10}))
	f.Add(Marshal(Frame{Stream: 3, Op: OpOpen, Type: 1, Window: 5}), []byte{1, 0, 0, 0, 9})
	f.Add(Marshal(Frame{Stream: 1, Op: OpReset, Reason: ReasonAborted}), Marshal(Frame{Stream: 1, Op: OpData, Offset: 1 << 40, Data: []byte("x")}))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		synctest.Test(t, func(t *testing.T) {
			streams := make(chan *Stream, MaxStreams+1)
			r := newRawPeer(Client, serving(func(s *Stream) { streams <- s }))
			defer r.stop()
			r.send(t, Frame{Stream: 1, Op: OpOpen, Type: typeAgent, Window: RecvBuffer})
			s := <-streams
			go s.Write(bytes.Repeat([]byte("w"), 3*MaxData))
			for _, body := range [][]byte{a, b, a} {
				if err := r.end.SendChannel(body); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Millisecond)
			}
			time.Sleep(10 * time.Second)
			synctest.Wait()
			r.m.mu.Lock()
			defer r.m.mu.Unlock()
			if r.m.live > MaxStreams || r.m.live < 0 {
				t.Fatalf("%d live streams", r.m.live)
			}
			for _, s := range r.m.streams {
				if len(s.rbuf) > RecvBuffer || len(s.sbuf) > SendBuffer {
					t.Fatalf("stream %d holds %d received and %d to send", s.id, len(s.rbuf), len(s.sbuf))
				}
				if s.sUna > s.sNxt || s.sNxt > s.end() || s.sNxt > s.sMax {
					t.Fatalf("stream %d: una %d nxt %d end %d max %d", s.id, s.sUna, s.sNxt, s.end(), s.sMax)
				}
			}
		})
	})
}

func frameEqual(a, b Frame) bool {
	return a.Stream == b.Stream && a.Op == b.Op && a.Type == b.Type && a.Window == b.Window &&
		a.Fin == b.Fin && a.Offset == b.Offset && a.Reason == b.Reason && bytes.Equal(a.Data, b.Data) &&
		a.Host == b.Host && a.Port == b.Port && a.Addr == b.Addr
}
