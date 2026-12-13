//go:build linux || darwin

package transport

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
)

// No synctest here: real sockets do not block durably. Nothing asserts a
// time; each deadline is only there so a hang fails.

// wildcardSocket is a UDP socket bound as the spawner binds a session's
// (server.md §2.2): the wildcard, dual-stack where the host has IPv6, with
// ReportDestinations on.
func wildcardSocket(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{})
	if err != nil {
		t.Skipf("no UDP: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	raw, err := c.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	ipv6 := c.LocalAddr().(*net.UDPAddr).IP.To4() == nil
	var serr error
	if err := raw.Control(func(fd uintptr) { serr = ReportDestinations(int(fd), ipv6) }); err != nil {
		t.Fatal(err)
	}
	if serr != nil {
		t.Fatalf("ReportDestinations: %v", serr)
	}
	return c
}

// local reports whether a is an address of this host, by binding it.
func local(a netip.Addr) bool {
	c, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, 0)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// otherAddress is an IPv4 address of this host besides 127.0.0.1: 127.0.0.2
// on Linux, where all of 127/8 is local, or else the first other IPv4
// address an interface has (macOS has only 127.0.0.1 on lo0).
func otherAddress(t *testing.T) netip.Addr {
	t.Helper()
	if a := netip.MustParseAddr("127.0.0.2"); local(a) {
		return a
	}
	addrs, _ := net.InterfaceAddrs()
	for _, ia := range addrs {
		if n, ok := ia.(*net.IPNet); ok {
			if a, ok := netip.AddrFromSlice(n.IP); ok && a.Unmap().Is4() && !a.IsLoopback() && local(a.Unmap()) {
				return a.Unmap()
			}
		}
	}
	t.Skip("this host has one IPv4 address")
	return netip.Addr{}
}

// ping sends from a fresh client socket to the server's port at to, reads
// it on the server's socket, answers from the address src (the one it came
// to, if src is the zero Addr), and returns where it was sent to and where
// the answer came from.
func ping(t *testing.T, srv *socket, port uint16, to, src netip.Addr) (path, netip.AddrPort) {
	t.Helper()
	cl, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if _, err := cl.WriteToUDPAddrPort([]byte("ping"), netip.AddrPortFrom(to, port)); err != nil {
		t.Skipf("cannot send to %v: %v", to, err)
	}
	buf := make([]byte, 64)
	_, from, err := srv.read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if !src.IsValid() {
		src = from.local
	}
	if err := srv.write([]byte("pong"), from.remote, src); err != nil {
		t.Fatal(err)
	}
	cl.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, answer, err := cl.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatal(err)
	}
	return from, unmap(answer)
}

func TestAReplyLeavesFromTheAddressTheDatagramCameTo(t *testing.T) {
	c := wildcardSocket(t)
	srv := newSocket(c)
	port := uint16(c.LocalAddr().(*net.UDPAddr).Port)
	addrs := []netip.Addr{netip.MustParseAddr("127.0.0.1"), otherAddress(t)}
	if v6 := netip.MustParseAddr("::1"); c.LocalAddr().(*net.UDPAddr).IP.To4() == nil && local(v6) {
		addrs = append(addrs, v6)
	}
	for _, a := range addrs {
		from, answer := ping(t, srv, port, a, netip.Addr{})
		if from.local != a {
			t.Errorf("a datagram to %v was read as sent to %v", a, from.local)
		}
		if answer != netip.AddrPortFrom(a, port) {
			t.Errorf("a datagram to %v was answered from %v", a, answer)
		}
	}
}

// The kernel would answer a datagram to 127.0.0.1 from 127.0.0.1 by
// itself; that the answer can leave from another address shows the source
// is the one asked for, on Linux and on macOS alike.
func TestAReplyLeavesFromTheAddressItIsAskedToWhicheverItCameTo(t *testing.T) {
	c := wildcardSocket(t)
	srv := newSocket(c)
	port := uint16(c.LocalAddr().(*net.UDPAddr).Port)
	other := otherAddress(t)
	if _, answer := ping(t, srv, port, netip.MustParseAddr("127.0.0.1"), other); answer != netip.AddrPortFrom(other, port) {
		t.Errorf("asked to answer from %v, the socket answered from %v", other, answer)
	}
}

// sourceLog is a client's socket that records where every datagram it
// reads came from.
type sourceLog struct {
	*net.UDPConn
	mu   sync.Mutex
	from []netip.AddrPort
}

func (s *sourceLog) ReadFrom(b []byte) (int, net.Addr, error) {
	n, a, err := s.UDPConn.ReadFrom(b)
	if u, ok := a.(*net.UDPAddr); ok && err == nil {
		s.mu.Lock()
		s.from = append(s.from, unmap(u.AddrPort()))
		s.mu.Unlock()
	}
	return n, a, err
}

func TestAServerOnTheWildcardAnswersFromTheAddressTheClientDialled(t *testing.T) {
	ssock := wildcardSocket(t)
	creds := handshake.NewCredentials(nil)
	l := Listen(ssock, creds, nil)
	defer l.Close()
	other := otherAddress(t)
	dialled := netip.AddrPortFrom(other, uint16(ssock.LocalAddr().(*net.UDPAddr).Port))

	key := must(handshake.NewOneShotKey())
	cred := must(creds.Mint(must(handshake.NewSessionID()), key.PublicKey(), ""))
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	csock := &sourceLog{UDPConn: udp}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := Dial(ctx, csock, dialled, cred, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := l.Accept(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"one", "two", "three"} {
		if err := client.Send([]byte(what)); err != nil {
			t.Fatal(err)
		}
		if got, err := server.Recv(ctx); err != nil || string(got) != what {
			t.Fatalf("the server got %q, %v", got, err)
		}
		if err := server.Send([]byte(what)); err != nil {
			t.Fatal(err)
		}
		if got, err := client.Recv(ctx); err != nil || string(got) != what {
			t.Fatalf("the client got %q, %v", got, err)
		}
	}
	csock.mu.Lock()
	defer csock.mu.Unlock()
	for _, from := range csock.from {
		if from != dialled {
			t.Fatalf("the client dialled %v and got a datagram from %v", dialled, from)
		}
	}
}

func TestASendFromItsSourceAllocatesNothing(t *testing.T) {
	c := wildcardSocket(t)
	srv := newSocket(c)
	cl, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	to, src, b := unmap(cl.LocalAddr().(*net.UDPAddr).AddrPort()), netip.MustParseAddr("127.0.0.1"), []byte("x")
	srv.write(b, to, src) // builds the control message once
	if n := testing.AllocsPerRun(100, func() { srv.write(b, to, src) }); n != 0 {
		t.Errorf("a send from its source allocated %v times", n)
	}
}

func TestASendTheKernelRefusesItsSourceGoesFromItsChoiceAndIsLoggedOnce(t *testing.T) {
	c := wildcardSocket(t)
	srv := newSocket(c)
	var log bytes.Buffer
	srv.log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cl, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	to := unmap(cl.LocalAddr().(*net.UDPAddr).AddrPort())
	gone := netip.MustParseAddr("192.0.2.77") // TEST-NET-1: no host has it
	for range 2 {
		if err := srv.write([]byte("still here"), to, gone); err != nil {
			t.Fatal(err)
		}
		cl.SetReadDeadline(time.Now().Add(10 * time.Second))
		buf := make([]byte, 16)
		n, _, err := cl.ReadFromUDPAddrPort(buf)
		if err != nil || string(buf[:n]) != "still here" {
			t.Fatalf("got %q, %v", buf[:n], err)
		}
	}
	if n := strings.Count(log.String(), "would not send from"); n != 1 {
		t.Errorf("the fallback was logged %d times:\n%s", n, log.String())
	}
}
