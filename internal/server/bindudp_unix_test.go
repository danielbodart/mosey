//go:build linux || darwin

package server

import (
	"net"
	"net/netip"
	"testing"
	"time"
)

// The session's socket listens on every address of the host, so an attach
// that reached it by another route can use it, and the kernel says which
// address each datagram came to, so proto can answer from it (server.md
// §2.2) [D: Dan, 2026-12-13]. No sleeps: each deadline only stops a hang.
func TestTheSessionSocketHearsEveryAddressAndSaysWhichEachDatagramCameTo(t *testing.T) {
	f, port, err := bindUDP(FirstPort, LastPort)
	if err != nil {
		t.Skipf("no UDP: %v", err)
	}
	pc, err := net.FilePacketConn(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	srv := pc.(*net.UDPConn)
	if a := srv.LocalAddr().(*net.UDPAddr); !a.IP.IsUnspecified() {
		t.Fatalf("the socket is bound to %v, not the wildcard", a)
	}

	addrs := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	if other := netip.MustParseAddr("127.0.0.2"); bindable(other) {
		addrs = append(addrs, other) // all of 127/8 is local on Linux
	}
	for _, a := range addrs {
		cl, err := net.ListenUDP("udp", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cl.WriteToUDPAddrPort([]byte("hello"), netip.AddrPortFrom(a, port)); err != nil {
			t.Fatal(err)
		}
		srv.SetReadDeadline(time.Now().Add(10 * time.Second))
		buf, oob := make([]byte, 16), make([]byte, 128)
		n, oobn, _, _, err := srv.ReadMsgUDPAddrPort(buf, oob)
		cl.Close()
		if err != nil || string(buf[:n]) != "hello" {
			t.Fatalf("a datagram to %v: %q, %v", a, buf[:n], err)
		}
		if oobn == 0 {
			t.Errorf("a datagram to %v came with no control message naming its destination", a)
		}
	}
}

func bindable(a netip.Addr) bool {
	c, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, 0)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}
