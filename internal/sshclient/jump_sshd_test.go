//go:build unix && !android

package sshclient

import (
	"context"
	"io"
	"net/netip"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// sshdOnPipes starts the throwaway sshd as `sshd -i`, as its ProxyCommand
// would, and gives its stdin and stdout as the socket A's forward role
// connected (jump.md §6).
func sshdOnPipes(t *testing.T, s *realSSHD) (io.ReadWriteCloser, error) {
	cmd := exec.Command("/bin/sh", "-c", "exec "+s.config)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return pipes{out, in, func() error { in.Close(); return cmd.Process.Kill() }}, nil
}

// pipes is a socket that the forward role connected: here, two pipes.
type pipes struct {
	io.Reader
	io.Writer
	close func() error
}

func (p pipes) Close() error { return p.close() }

// Through a jump host, mosey's own SSH runs on a direct-tcp stream to B's
// HostName and Port, which A resolves, and checks B's host key with the
// client's known_hosts by [HostName]:Port, as for a direct connection
// (jump.md §7.1, G21 (4)). Here A's forward role starts a throwaway sshd
// on the stream, for a HostName that only A knows.
func TestThroughAJumpHostKnownHostsIsCheckedByTheHostNameAndPort(t *testing.T) {
	s := startRealSSHD(t, false)
	// B as the client's config gives it: a HostName that only A can
	// resolve, on a port that is not 22.
	known := func(t *testing.T, line string) (Transport, sshconfig.Resolved) {
		tr, c := s.resolve(t, line, "")
		c.HostName, c.Port, c.ProxyCommand = "b.internal", 2222, ""
		return tr, c
	}
	var mu sync.Mutex
	var asked []channel.Request
	st := newStreams(func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
		mu.Lock()
		asked = append(asked, r)
		mu.Unlock()
		conn, err := sshdOnPipes(t, s)
		if err != nil {
			return jump.Dialed{}, err
		}
		return jump.Dialed{Conn: conn, Reached: netip.MustParseAddr("127.0.0.1")}, nil
	})
	defer st.stop()

	tr, c := known(t, "[b.internal]:2222 "+s.hostEd)
	tr.Jump = st.jumpDialer()
	cmd := tr.Exec(context.Background(), c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo through a; exit 3'"}).(*Cmd)
	var out, errb syncBuffer
	cmd.SetStdio(strings.NewReader(""), &out, &errb)
	status := bootstrap.ExitStatus(cmd.Run())
	s.skipIfNoSession(t)
	if out.String() != "through a\n" || status != 3 {
		t.Fatalf("got %q, status %d, stderr %q", out.String(), status, errb.String())
	}
	if got := cmd.Reached(); got != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("Reached is %v, want the address A's ACCEPT carried", got)
	}
	mu.Lock()
	// The stream's id is the mux's to choose; the destination is what
	// counts.
	for i := range asked {
		asked[i].Stream = 0
	}
	if len(asked) != 1 || asked[0] != (channel.Request{Type: channel.TypeDirectTCP, Host: "b.internal", Port: 2222}) {
		t.Errorf("A was asked for %+v", asked)
	}
	asked = nil
	mu.Unlock()

	// known_hosts that lists b.internal only on port 22 does not know B
	// on 2222: the run stops before it opens a stream.
	tr, c = known(t, "b.internal "+s.hostEd)
	tr.Jump = st.jumpDialer()
	r := run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo ran'"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "no known host key for box") || r.stdout != "" {
		t.Errorf("an unknown B: %+v", r)
	}
	mu.Lock()
	if len(asked) != 0 {
		t.Errorf("an unknown B was dialled: %+v", asked)
	}
	mu.Unlock()
}
