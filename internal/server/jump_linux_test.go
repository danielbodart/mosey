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
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/transport"
)

// A jump session (server.md §2.12) is the spawner and proto alone: no pty,
// no emu and no shell, and no attach socket, so -list does not see it. The
// launcher's line goes to the spawner as it is, and the credential line
// names the session jump. The stand-in proto (fakeJumpProto) checks that
// Start came with the UDP socket alone, so with no pty master, and that
// nothing else follows. The spawner is not dumpable, so its fds cannot be
// read from /proc: the Start it sent is the evidence.
func TestAJumpSessionHasNoPtyNoEmuAndNoShell(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Cleanup(func() { killSpawner(t, state) })
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: oneShotKey(t),
	})
	var stdout, stderr bytes.Buffer
	l := &Launcher{
		Stdin: bytes.NewReader(line), Stdout: &stdout, Stderr: &stderr,
		Self: startup.Process{Path: self},
		Env: envOf(
			"PATH="+os.Getenv("PATH"),
			"HOME="+home,
			"XDG_STATE_HOME="+state,
			"XDG_RUNTIME_DIR="+runtimeDir(t),
			"SHELL=/bin/sh",
			"SSH_CONNECTION=127.0.0.1 40000 127.0.0.1 22",
		),
	}
	l.sessions = testSessionsDir(l.Env.Dirs)
	if err := l.Run(context.Background()); err != nil {
		t.Fatalf("the launcher: %v\nstderr: %s\nlog:\n%s", err, stderr.String(), sessionLog(state))
	}
	cl, err := bootstrap.ParseCredentialLine(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout %q: %v", stdout.String(), err)
	}
	if cl.Name != "jump" {
		t.Errorf("the session is named %q, not jump", cl.Name)
	}

	m := jumpProtoWaiting.FindStringSubmatch(waitForLog(t, logPath(state), jumpProtoWaiting.MatchString))
	protoPid, _ := strconv.Atoi(m[1])
	spawner := spawnerPid.FindStringSubmatch(sessionLog(state))
	pid, _ := strconv.Atoi(spawner[1])
	kids := childrenOf(t, pid)
	if len(kids) != 1 || kids[protoPid] != "--serve=proto" {
		t.Errorf("the spawner's children are %v, not proto %d alone", kids, protoPid)
	}
	// No attach socket: a listing finds nothing, and the sessions
	// directory holds no session of it.
	if live := liveSessions(l.sessionsDir()); len(live) != 0 {
		for _, s := range live {
			s.f.Close()
		}
		t.Errorf("%d session(s) listed", len(live))
	}
	if entries, _ := os.ReadDir(l.sessionsDir()); len(entries) != 0 {
		t.Errorf("the sessions directory holds %v", entries)
	}

	if err := syscall.Kill(protoPid, syscall.SIGUSR1); err != nil {
		t.Fatalf("telling the stand-in proto to go on: %v", err)
	}
	log := waitForLog(t, logPath(state), func(s string) bool { return strings.Contains(s, "session ended") })
	if !strings.Contains(log, "exit code 6 nothing from the spawner") {
		t.Errorf("the session did not end with JumpEnded, or the spawner sent proto something:\n%s", log)
	}
	for _, bad := range []string{"emu pid=", "shell started", "attach socket", "agent socket"} {
		if strings.Contains(log, bad) {
			t.Errorf("the log says %q:\n%s", bad, log)
		}
	}
}

// The real binary serves a jump session (server.md §2.12) with proto under
// seccomp Kill, its policy refusing every ioctl: a client dials with no
// terminal, a direct-tcp stream reaches a destination on this host through
// the forward role, and the client's END ends the session with JumpEnded.
// A syscall missing from the policy would kill proto, and the log says so.
func TestAJumpSessionServesADirectTCPStreamUnderKill(t *testing.T) {
	needsEverything(t)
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
