//go:build linux || darwin

package server

import (
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
)

// asProtoGetsIt is a copy of c's socket as proto gets one: an fd of its
// own, wrapped with os.NewFile, as ipc does (jump.md §6.5).
func asProtoGetsIt(t *testing.T, c syscall.Conn) *os.File {
	t.Helper()
	raw, err := c.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var fd int
	var derr error
	raw.Control(func(s uintptr) { fd, derr = unix.Dup(int(s)) })
	if derr != nil {
		t.Fatal(derr)
	}
	unix.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), "forwarded")
}

func TestAForwardedTCPSocketHalfClosesAndStillReadsTheAnswer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	heard := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		req, _ := io.ReadAll(c) // to the half-close
		heard <- string(req)
		c.Write([]byte("answer"))
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	sock := forwardedSocket(asProtoGetsIt(t, c.(*net.TCPConn)), ipc.ForwardTCP)
	c.Close()
	defer sock.Close()

	if _, err := sock.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if err := sock.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if got := <-heard; got != "request" {
		t.Errorf("the destination heard %q", got)
	}
	got, err := io.ReadAll(sock)
	if err != nil || string(got) != "answer" {
		t.Errorf("read %q, %v after the half-close", got, err)
	}
}

func TestAForwardedUDPSocketReadsAnEmptyDatagramAsADatagram(t *testing.T) {
	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer peer.Close()
	c, err := net.DialUDP("udp", nil, peer.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	sock := forwardedSocket(asProtoGetsIt(t, c), ipc.ForwardUDP)
	c.Close()

	if _, err := sock.Write([]byte("to B")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, flowReadBufferForTest)
	n, from, err := peer.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "to B" {
		t.Fatalf("B read %q, %v", buf[:n], err)
	}
	for _, p := range []string{"", "from B"} {
		if _, err := peer.WriteToUDP([]byte(p), from); err != nil {
			t.Fatal(err)
		}
		n, err := sock.Read(buf)
		if err != nil || string(buf[:n]) != p {
			t.Errorf("read %q, %v; want %q", buf[:n], err, p)
		}
	}

	sock.Close()
	if _, err := sock.Read(buf); !errors.Is(err, os.ErrClosed) {
		t.Errorf("a read after Close: %v, want os.ErrClosed", err)
	}
	if _, err := sock.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("a write after Close: %v, want os.ErrClosed", err)
	}
}

// flowReadBufferForTest is jump's read buffer for a flow.
const flowReadBufferForTest = 1233
