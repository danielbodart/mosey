//go:build linux || darwin

package server

import (
	"bytes"
	"context"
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
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/transport"
)

// A server takes a sessions line straight to a spawner on every platform
// it runs on: there is no platform refusal (server.md §2.16), even with
// the offer of a platform that has no forward role.
func TestEveryServerTakesASessionsLine(t *testing.T) {
	saved := offeredChannels
	offeredChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent}
	t.Cleanup(func() { offeredChannels = saved })
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachSessions, Cols: 80, Rows: 24, Public: jumpKey(t),
	})
	if err := checkClientLine(line); err != nil {
		t.Errorf("the spawner refused a sessions line: %v", err)
	}
}

// serveLine runs the real binary's launcher with line, with its own
// state directory under home and the runtime directory run, and gives the
// credential line and the state directory.
func serveLine(t *testing.T, bin, home, run, state string, line []byte) bootstrap.CredentialLine {
	t.Helper()
	cmd := exec.Command(bin, "--serve")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_STATE_HOME=" + state,
		"XDG_RUNTIME_DIR=" + run,
		"SHELL=/bin/sh",
		"SSH_CONNECTION=127.0.0.1 40000 127.0.0.1 22",
		"MOSEY_SOAK_ACTION=kill",
	}
	cmd.Dir = home
	cmd.Stdin = bytes.NewReader(line)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	t.Cleanup(func() { killSpawner(t, state) })
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mosey --serve: %v\nstderr: %s\nlog:\n%s", err, stderr.String(), sessionLog(state))
	}
	cl, err := bootstrap.ParseCredentialLine(out)
	if err != nil {
		t.Fatalf("stdout %q: %v", out, err)
	}
	return cl
}

// The real binary serves a sessions session (server.md §2.16) with proto
// in its sandbox: on Linux under seccomp Kill, its policy refusing every
// ioctl, and on macOS under its Seatbelt profile. A terminal session runs
// beside it. A client dials with a hello of ui alone, and gets the
// sessions list with that session's row, from the spawner's Sessions
// message. The client's END ends the session with JumpEnded. A call that
// the sandbox refuses kills proto on Linux, and the log says so.
func TestASessionsSessionListsTheUsersSessionsInProtosSandbox(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the real binary")
	}
	bin := buildMosey(t, "soak")
	home, run := t.TempDir(), runtimeDir(t)
	key := func() *handshake.OneShotKey {
		k, err := handshake.NewOneShotKey()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(k.Wipe)
		return k
	}
	terminal := serveLine(t, bin, home, run, filepath.Join(home, "state-terminal"), bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachNew, Cols: 80, Rows: 24, Public: key().PublicKey(),
	}))
	k := key()
	state := filepath.Join(home, "state-sessions")
	cl := serveLine(t, bin, home, run, state, bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachSessions, Cols: 80, Rows: 24, Public: k.PublicKey(),
	}))
	if cl.Name != "sessions" {
		t.Fatalf("the sessions session is called %q", cl.Name)
	}

	pc, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cred := handshake.Credential{ID: cl.CredentialID, SessionID: cl.SessionID, PSK: cl.PSK, ServerPublic: cl.Public}
	conn, err := transport.DialWith(ctx, pc, netip.AddrPortFrom(cl.Addr, cl.Port), cred, k,
		transport.Offer{Channels: sessionsChannels}, discardLog())
	if err != nil {
		t.Fatalf("dialling the sessions session: %v\nlog:\n%s", err, sessionLog(state))
	}
	defer conn.Close()
	ep := uiClient(ctx, conn)
	for {
		st, _ := ep.Remote()
		if s, ok := st.Get(sessionsSeq); ok {
			labels, names := rowsOf(t, s)
			if slices.Equal(names, []string{terminal.Name}) {
				if labels[0][1] != "new" {
					t.Errorf("the row is %q, not new", labels[0])
				}
				break
			}
		}
		select {
		case <-ep.RemoteChanged():
		case <-ctx.Done():
			t.Fatalf("no list with session %q\nlog:\n%s", terminal.Name, sessionLog(state))
		}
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
