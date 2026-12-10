package ipc

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// forwardPairs are a spawner's Conn to a forward role and the role's
// Conn back, on this platform's pair and on a framed stream pair, so the
// records are tested on darwin's framing on every host.
func forwardPairs(t *testing.T) map[string][2]*Conn {
	t.Helper()
	l, r, err := Pair()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewConn(l, Spawner, ForwardRole)
	if err != nil {
		t.Fatal(err)
	}
	f, err := NewConn(r, ForwardRole, Spawner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); f.Close() })
	fs, ff := streamPairOf(t, Spawner, ForwardRole)
	return map[string][2]*Conn{"native": {s, f}, "framed": {fs, ff}}
}

// sendRecord writes b to c's socket with files as SCM_RIGHTS, framed if c
// is, as a role that breaks the protocol would.
func sendRecord(t *testing.T, c *Conn, b []byte, files ...*os.File) {
	t.Helper()
	if c.framed {
		b = appendFrame(nil, b)
	}
	sendRaw(t, c.File(), b, files...)
}

func TestTheForwardRequestAndAnswerCrossTheRolesSocket(t *testing.T) {
	for name, p := range forwardPairs(t) {
		spawner, role := p[0], p[1]
		req := ForwardRequest{Kind: ForwardUDP, Port: 60001, Host: "b.example"}
		if err := spawner.SendForwardRequest(req); err != nil {
			t.Fatal(name, err)
		}
		got, err := role.RecvForwardRequest()
		if err != nil || got != req {
			t.Fatalf("%s: got %+v, %v", name, got, err)
		}
		a, b, err := Pair()
		if err != nil {
			t.Fatal(err)
		}
		addr := netip.MustParseAddr("192.0.2.1")
		if err := role.SendForwardAnswer(ForwardAnswer{Status: ForwardOK, Addr: addr, Conn: a}); err != nil {
			t.Fatal(name, err)
		}
		a.Close()
		ans, err := spawner.RecvForwardAnswer()
		if err != nil || ans.Status != ForwardOK || ans.Addr != addr || ans.Conn == nil {
			t.Fatalf("%s: got %+v, %v", name, ans, err)
		}
		// The fd that came is the socket that was sent: what goes in one
		// end comes out of the other.
		if _, err := ans.Conn.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 4)
		if n, err := b.Read(buf); err != nil || n != 1 {
			t.Fatalf("%s: read %d, %v", name, n, err)
		}
		ans.Conn.Close()
		b.Close()
	}
}

func TestAForwardAnswerWithTheWrongFDsIsRefusedAndItsFDsClosed(t *testing.T) {
	ok, _ := MarshalForwardAnswer(ForwardAnswer{Status: ForwardOK, Addr: netip.MustParseAddr("192.0.2.1")})
	refused, _ := MarshalForwardAnswer(ForwardAnswer{Status: ForwardRefused})
	a, b, _ := Pair()
	defer a.Close()
	defer b.Close()
	for name, p := range forwardPairs(t) {
		spawner, role := p[0], p[1]
		before := openFDs(t)
		for _, c := range []struct {
			payload []byte
			files   []*os.File
		}{
			{ok, nil},
			{ok, []*os.File{a, b}},
			{refused, []*os.File{a}},
			{[]byte{byte(ForwardLimit)}, nil},
			{[]byte{7}, []*os.File{a}},
		} {
			sendRecord(t, role, c.payload, c.files...)
			if _, err := spawner.RecvForwardAnswer(); !errors.Is(err, ErrMalformed) {
				t.Errorf("%s: %x with %d fds: %v", name, c.payload, len(c.files), err)
			}
			if after := openFDs(t); after != before {
				t.Errorf("%s: %x with %d fds: %d fds open, was %d", name, c.payload, len(c.files), after, before)
			}
		}
	}
}

func TestAForwardRequestWithAnFDIsRefused(t *testing.T) {
	req, _ := MarshalForwardRequest(ForwardRequest{Kind: ForwardTCP, Port: 22, Host: "b"})
	a, b, _ := Pair()
	defer a.Close()
	defer b.Close()
	for name, p := range forwardPairs(t) {
		spawner, role := p[0], p[1]
		if !role.framed {
			// The role reads with read(2), and the kernel drops the fd: it
			// never sees one (server.md §3.1).
			continue
		}
		sendRecord(t, spawner, req, a)
		if _, err := role.RecvForwardRequest(); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A ForwardConn carries its fd only with status 0 (server.md §3.3).
func TestAForwardConnCarriesAnFDOnlyWhenConnected(t *testing.T) {
	l, r, err := Pair()
	if err != nil {
		t.Fatal(err)
	}
	spawner, _ := NewConn(l, Spawner, Proto)
	proto, _ := NewConn(r, Proto, Spawner)
	defer spawner.Close()
	defer proto.Close()
	a, b, _ := Pair()
	defer b.Close()
	if err := spawner.Send(ForwardConn{ID: 1, Status: ForwardNoHost, Conn: a}); err == nil {
		t.Error("a ForwardConn with status 1 and a file was sent")
	}
	if err := spawner.Send(ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("127.0.0.1")}); err == nil {
		t.Error("a ForwardConn with status 0 and no file was sent")
	}
	if err := spawner.Send(ForwardConn{ID: 2, Status: ForwardOK, Addr: netip.MustParseAddr("127.0.0.1"), Conn: a}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	m, err := proto.Recv()
	if c, ok := m.(ForwardConn); err != nil || !ok || c.ID != 2 || c.Conn == nil {
		t.Fatalf("got %#v, %v", m, err)
	} else {
		c.Conn.Close()
	}
	if err := spawner.Send(ForwardConn{ID: 3, Status: ForwardLimit}); err != nil {
		t.Fatal(err)
	}
	if m, err := proto.Recv(); err != nil || m.(ForwardConn).Conn != nil {
		t.Fatalf("got %#v, %v", m, err)
	}
	// Status 0 that comes without its fd is refused.
	b0, _ := Marshal(ForwardConn{ID: 4, Status: ForwardOK, Addr: netip.MustParseAddr("127.0.0.1")})
	if spawner.framed {
		b0 = appendFrame(nil, b0)
	}
	if err := unix.Sendmsg(int(fdOf(spawner.File())), b0, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := proto.Recv(); !errors.Is(err, ErrMalformed) {
		t.Errorf("status 0 with no fd: %v", err)
	}
}

// FuzzForwardRecords: a refused request or answer is ErrMalformed, and
// parsing changes nothing; an accepted one marshals back to the same
// bytes.
func FuzzForwardRecords(f *testing.F) {
	for _, r := range []ForwardRequest{
		{ForwardTCP, 22, "b"}, {ForwardUDP, 65535, longHost()}, {ForwardTCP, 1, "2001:db8::1"},
	} {
		b, _ := MarshalForwardRequest(r)
		f.Add(b)
	}
	for _, a := range []ForwardAnswer{
		{Status: ForwardOK, Addr: netip.MustParseAddr("192.0.2.1")},
		{Status: ForwardOK, Addr: netip.MustParseAddr("2001:db8::1")},
		{Status: ForwardUnavailable},
	} {
		b, _ := MarshalForwardAnswer(a)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		orig := bytes.Clone(b)
		if r, err := ParseForwardRequest(b); err != nil {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("refusal not ErrMalformed: %v", err)
			}
		} else if again, err := MarshalForwardRequest(r); err != nil || !bytes.Equal(again, b) {
			t.Fatalf("request %x re-marshals to %x, %v", b, again, err)
		}
		if a, err := ParseForwardAnswer(b); err != nil {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("refusal not ErrMalformed: %v", err)
			}
		} else if again, err := MarshalForwardAnswer(a); err != nil || !bytes.Equal(again, b) {
			t.Fatalf("answer %x re-marshals to %x, %v", b, again, err)
		}
		if !bytes.Equal(b, orig) {
			t.Fatalf("parsing changed its input")
		}
	})
}
