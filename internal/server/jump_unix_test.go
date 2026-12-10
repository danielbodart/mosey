//go:build linux || darwin

package server

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/transport"
)

// A server whose platform has no forward role does not offer direct-tcp
// and direct-udp, so it refuses !attach=jump with platform and the detail
// attach, before it starts anything (jump.md §5.1, server.md §2.12,
// bootstrap.md §6.4). Linux and macOS both forward, so the test gives the
// launcher the offer of such a platform (offer_other.go). Self is empty,
// so a launcher that went on to start a spawner would fail with internal
// instead.
func TestAServerThatCannotForwardRefusesAJumpLineWithPlatform(t *testing.T) {
	saved := offeredChannels
	offeredChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent}
	t.Cleanup(func() { offeredChannels = saved })
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: jumpKey(t),
	})
	var stdout, stderr bytes.Buffer
	l := &Launcher{Stdin: bytes.NewReader(line), Stdout: &stdout, Stderr: &stderr,
		Env: envOf("HOME="+t.TempDir(), "XDG_RUNTIME_DIR="+runtimeDir(t))}
	if err := l.Run(t.Context()); err == nil {
		t.Fatal("the launcher accepted a jump line")
	}
	e, err := bootstrap.ParseErrorLine(stdout.Bytes())
	if err != nil || e.Code != bootstrap.CodePlatform || e.Detail != "attach" {
		t.Errorf("stdout %q (%v), not platform with the detail attach", stdout.String(), err)
	}
	if !strings.Contains(stderr.String(), "jump host") {
		t.Errorf("stderr %q does not say why", stderr.String())
	}
	// The spawner trusts no other process's parse: it refuses the line too.
	if err := checkClientLine(line); err == nil {
		t.Error("the spawner accepted a jump line on a server that does not offer forwarding")
	}
}

// A Linux or macOS server offers forwarding and handup (jump.md §4.1,
// §6.5), and takes a jump line straight to a spawner: the spawner's own
// check passes it, with no name of the client's (server.md §2.12).
func TestAServerThatOffersForwardingTakesAJumpLine(t *testing.T) {
	if !offersForwarding() || !slices.Contains(offeredChannels, handshake.ChannelHandup) {
		t.Fatalf("this server offers %v, not direct-tcp, direct-udp and handup", offeredChannels)
	}
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: jumpKey(t),
	})
	if err := checkClientLine(line); err != nil {
		t.Errorf("the spawner refused a jump line: %v", err)
	}
}

// jumpKey is a client's one-shot public key; attach_linux_test.go's
// oneShotKey is Linux-only, and these tests run on darwin too.
func jumpKey(t *testing.T) []byte {
	t.Helper()
	k, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Wipe)
	return k.PublicKey()
}

// The real binary serves a jump session (server.md §2.12) with proto in
// its sandbox: on Linux under seccomp Kill, its policy refusing every
// ioctl, and on macOS under its Seatbelt profile, which has no rule for a
// socket that the forward role connected (jump.md §6.5 [M]). A client
// dials with no terminal. A direct-tcp stream reaches a destination on
// this host through the forward role, and a direct-udp flow carries a
// datagram there and its answer back. The client's END ends the session
// with JumpEnded. A call that the sandbox refuses breaks the stream or
// the flow, or on Linux kills proto, and the log says so.
func TestAJumpSessionServesDirectTCPAndUDPInProtosSandbox(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the real binary")
	}
	bin := buildMosey(t, "soak")
	dest, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	go func() {
		c, err := dest.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("SSH-2.0-B\r\n"))
		io.Copy(c, c)
	}()
	udest, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer udest.Close()
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := udest.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			udest.WriteToUDPAddrPort(append([]byte("B:"), buf[:n]...), from)
		}
	}()

	key, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	defer key.Wipe()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	cmd := exec.Command(bin, "--serve")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_STATE_HOME=" + state,
		"XDG_RUNTIME_DIR=" + runtimeDir(t),
		"SHELL=/bin/sh",
		"SSH_CONNECTION=127.0.0.1 40000 127.0.0.1 22",
		"MOSEY_SOAK_ACTION=kill",
	}
	cmd.Dir = home
	cmd.Stdin = bytes.NewReader(bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: key.PublicKey(),
	}))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	t.Cleanup(func() { killSpawner(t, state) })
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mosey --serve: %v\nstderr: %s\nlog:\n%s", err, stderr.String(), sessionLog(state))
	}
	cl, err := bootstrap.ParseCredentialLine(out)
	if err != nil || cl.Name != "jump" {
		t.Fatalf("stdout %q: %v", out, err)
	}

	pc, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cred := handshake.Credential{ID: cl.CredentialID, SessionID: cl.SessionID, PSK: cl.PSK, ServerPublic: cl.Public}
	conn, err := transport.DialWith(ctx, pc, netip.AddrPortFrom(cl.Addr, cl.Port), cred, key,
		transport.Offer{Channels: jumpChannels}, discardLog())
	if err != nil {
		t.Fatalf("dialling the jump session: %v\nlog:\n%s", err, sessionLog(state))
	}
	defer conn.Close()
	mux := channel.NewMux(conn, channel.Config{Role: channel.Client})
	go mux.Run(ctx)
	port := uint16(dest.Addr().(*net.TCPAddr).Port)
	s, err := mux.Open(ctx, channel.Request{Type: channel.TypeDirectTCP, Host: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatalf("opening direct-tcp: %v\nlog:\n%s", err, sessionLog(state))
	}
	if _, err := s.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	want := "SSH-2.0-B\r\nhello"
	got := make([]byte, len(want))
	if _, err := io.ReadFull(s, got); err != nil || string(got) != want {
		t.Fatalf("read %q, %v\nlog:\n%s", got, err, sessionLog(state))
	}

	uport := uint16(udest.LocalAddr().(*net.UDPAddr).Port)
	f, err := mux.Open(ctx, channel.Request{Type: channel.TypeDirectUDP, Host: "127.0.0.1", Port: uport})
	if err != nil {
		t.Fatalf("opening direct-udp: %v\nlog:\n%s", err, sessionLog(state))
	}
	// Loopback loses nothing, so one datagram and its answer are enough.
	flow := uint16(f.ID())
	if err := conn.SendDatagram(flow, []byte("ssp")); err != nil {
		t.Fatal(err)
	}
	id, answer, err := conn.RecvDatagram(ctx)
	if err != nil || id != flow || string(answer) != "B:ssp" {
		t.Fatalf("flow %d answered %q on flow %d, %v\nlog:\n%s", flow, answer, id, err, sessionLog(state))
	}

	conn.End(transport.EndDetached)
	log := waitForLog(t, logPath(state), func(s string) bool { return strings.Contains(s, "session ended") })
	if !strings.Contains(log, "exit code 6") {
		t.Errorf("the session did not end with JumpEnded:\n%s", log)
	}
	for _, bad := range []string{"bad system call", "violat", "emu pid=", "shell started"} {
		if strings.Contains(log, bad) {
			t.Errorf("the log says %q:\n%s", bad, log)
		}
	}
}
