package server

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/nocore"
	"github.com/danielbodart/mosey/internal/pty"
	"github.com/danielbodart/mosey/internal/sandbox"
)

// childProtoForward is proto's side of a forwarded socket under its
// policy (jump.md §6.5): each ForwardConn's fd arrives by recvmsg, is
// wrapped with os.NewFile, never net.FileConn, and is used through
// forwardedSocket, as proto uses it: read, write and, for TCP, shutdown.
// It reports success with Exit.
func childProtoForward() error {
	if err := nocore.Process(); err != nil {
		return err
	}
	ctl, err := wrapRoleSocket(os.NewFile(3, "ipc"), ipc.Proto, ipc.Spawner)
	if err != nil {
		return err
	}
	// proto's policy names its pty master, so it has one, as in a
	// terminal session; nothing here uses it.
	master, slave, err := pty.Open(pty.Size{Cols: 80, Rows: 24})
	if err != nil {
		return err
	}
	defer master.Close()
	defer slave.Close()
	var ptyFD int
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	raw.Control(func(fd uintptr) { ptyFD = int(fd) })
	udpFD, err := childUDPSocket()
	if err != nil {
		return err
	}
	settleLazyInit()
	if err := sandbox.Enter(sandbox.Proto, childAction(), sandbox.Params{PTY: ptyFD, UDP: udpFD}, nil); err != nil {
		return fmt.Errorf("entering the sandbox: %w", err)
	}
	conn := func(kind ipc.ForwardKind) (io.ReadWriteCloser, error) {
		m, err := ctl.Recv()
		if err != nil {
			return nil, fmt.Errorf("waiting for the %v ForwardConn: %w", kind, err)
		}
		c, ok := m.(ipc.ForwardConn)
		if !ok || c.Status != ipc.ForwardOK {
			return nil, fmt.Errorf("got %#v, not a connected ForwardConn", m)
		}
		return forwardedSocket(c.Conn, kind), nil
	}

	tcp, err := conn(ipc.ForwardTCP)
	if err != nil {
		return err
	}
	if _, err := tcp.Write([]byte("ping")); err != nil {
		return fmt.Errorf("write on the TCP socket: %w", err)
	}
	buf := make([]byte, 64)
	if _, err := io.ReadFull(tcp, buf[:4]); err != nil || string(buf[:4]) != "pong" {
		return fmt.Errorf("read on the TCP socket: %q, %v", buf[:4], err)
	}
	// The client's FIN: a half-close (jump.md §4.4). The destination's
	// last bytes still come after it.
	hc, ok := tcp.(interface{ CloseWrite() error })
	if !ok {
		return fmt.Errorf("a direct-tcp socket cannot half-close")
	}
	if err := hc.CloseWrite(); err != nil {
		return fmt.Errorf("shutdown under the sandbox: %w", err)
	}
	rest, err := io.ReadAll(tcp)
	if err != nil || string(rest) != "bye" {
		return fmt.Errorf("read after the half-close: %q, %v", rest, err)
	}
	tcp.Close()

	udp, err := conn(ipc.ForwardUDP)
	if err != nil {
		return err
	}
	if _, err := udp.Write([]byte("u1")); err != nil {
		return fmt.Errorf("write on the UDP socket: %w", err)
	}
	n, err := udp.Read(buf)
	if err != nil || string(buf[:n]) != "u2" {
		return fmt.Errorf("read on the UDP socket: %q, %v", buf[:n], err)
	}
	udp.Close()
	return ctl.Send(ipc.Exit{Code: ipc.ShellExited, Reason: "forwarded"})
}

// fileOf is a copy of c's socket, as the forward role hands it over.
func fileOf(t *testing.T, c interface{ File() (*os.File, error) }) *os.File {
	t.Helper()
	f, err := c.File()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestProtoUsesAForwardedSocketUnderItsPolicy(t *testing.T) {
	requireSeccomp(t)
	local, remote, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	spawner, err := ipc.NewConn(local, ipc.Spawner, ipc.Proto)
	if err != nil {
		t.Fatal(err)
	}
	defer spawner.Close()
	child := startRoleChild(t, "proto-forward", remote)
	deadline := time.Now().Add(time.Minute)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	dest, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	dest.SetDeadline(deadline)
	f := fileOf(t, client.(*net.TCPConn))
	client.Close()
	if err := spawner.Send(ipc.ForwardConn{ID: 1, Status: ipc.ForwardOK, Addr: netip.MustParseAddr("127.0.0.1"), Conn: f}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	buf := make([]byte, 64)
	if _, err := io.ReadFull(dest, buf[:4]); err != nil || string(buf[:4]) != "ping" {
		t.Fatalf("the destination read %q, %v\n%s", buf[:4], err, child.stderr)
	}
	dest.Write([]byte("pong"))
	if n, err := dest.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("after the half-close the destination read %q, %v\n%s", buf[:n], err, child.stderr)
	}
	dest.Write([]byte("bye"))
	dest.Close()

	udest, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer udest.Close()
	udest.SetDeadline(deadline)
	uc, err := net.DialUDP("udp", nil, udest.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	uf := fileOf(t, uc)
	uc.Close()
	if err := spawner.Send(ipc.ForwardConn{ID: 2, Status: ipc.ForwardOK, Addr: netip.MustParseAddr("127.0.0.1"), Conn: uf}); err != nil {
		t.Fatal(err)
	}
	uf.Close()
	n, from, err := udest.ReadFromUDPAddrPort(buf)
	if err != nil || string(buf[:n]) != "u1" {
		t.Fatalf("the destination read %q, %v\n%s", buf[:n], err, child.stderr)
	}
	udest.WriteToUDPAddrPort([]byte("u2"), from)

	spawner.File().SetReadDeadline(deadline)
	m, err := spawner.Recv()
	if e, ok := m.(ipc.Exit); err != nil || !ok || e.Reason != "forwarded" {
		t.Fatalf("got %#v, %v\n%s", m, err, child.stderr)
	}
	child.wait(t)
}
