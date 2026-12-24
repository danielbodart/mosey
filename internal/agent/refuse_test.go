package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// scripted is a requester's whole side of a connection: what it sends,
// and what it was answered.
type scripted struct {
	in     *bytes.Reader
	out    bytes.Buffer
	closed bool
}

func (s *scripted) Read(p []byte) (int, error)  { return s.in.Read(p) }
func (s *scripted) Write(p []byte) (int, error) { return s.out.Write(p) }
func (s *scripted) Close() error                { s.closed = true; return nil }

func requests(bodies ...[]byte) []byte {
	var b []byte
	for _, body := range bodies {
		b = append(b, frame(body...)...)
	}
	return b
}

// A refused connection is answered as an agent with no keys would: no
// identities for a list, and a failure for a signature or anything else,
// one answer per request, until the requester closes (agent.md §4.3).
func TestARefusedConnectionIsAnAgentWithNoKeys(t *testing.T) {
	sign := append([]byte{13}, bytes.Repeat([]byte{7}, 300)...) // SSH2_AGENTC_SIGN_REQUEST
	c := &scripted{in: bytes.NewReader(requests([]byte{11}, sign, []byte{27, 0, 0, 0, 0}, []byte{11}))}
	if err := Refuse(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	want := bytes.Join([][]byte{noIdentities, failure, failure, noIdentities}, nil)
	if !bytes.Equal(c.out.Bytes(), want) {
		t.Errorf("answers %x, want %x", c.out.Bytes(), want)
	}
	if !c.closed {
		t.Error("the connection is left open")
	}
}

// A request over MaxRefusedRequest, or of no bytes, ends the connection
// unanswered and unread past its length.
func TestARefusedConnectionEndsOnABadLength(t *testing.T) {
	for _, n := range []uint32{0, MaxRefusedRequest + 1, 1 << 31} {
		c := &scripted{in: bytes.NewReader(binary.BigEndian.AppendUint32(nil, n))}
		if err := Refuse(context.Background(), c); err == nil {
			t.Errorf("a request of %d bytes was taken", n)
		}
		if c.out.Len() != 0 || !c.closed {
			t.Errorf("a request of %d bytes: answered %d bytes, closed %v", n, c.out.Len(), c.closed)
		}
	}
}

// One refused connection gets at most MaxRefusedRequests answers, so a
// requester cannot keep it busy for ever.
func TestARefusedConnectionAnswersAtMostMaxRefusedRequests(t *testing.T) {
	var many [][]byte
	for range MaxRefusedRequests + 5 {
		many = append(many, []byte{11})
	}
	c := &scripted{in: bytes.NewReader(requests(many...))}
	if err := Refuse(context.Background(), c); err == nil {
		t.Error("a connection over the limit ended cleanly")
	}
	if got := c.out.Len() / len(noIdentities); got != MaxRefusedRequests {
		t.Errorf("%d answers, want %d", got, MaxRefusedRequests)
	}
}

// A refused connection that its requester holds open idle ends when the
// session does.
func TestARefusedConnectionEndsWithItsContext(t *testing.T) {
	requester, conn := net.Pipe()
	defer requester.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Refuse(ctx, conn); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Refuse did not return when its context ended")
	}
}

// OpenSSH's own tools, given a refused connection as their agent, say
// what is true: `ssh-add -l` and `ssh-add -L` print "The agent has no
// identities." (and not "communication with agent failed"), and adding
// a key reports "agent refused operation" (agent.md §4.3).
func TestOpenSSHSaysTheRefusedAgentHasNoIdentities(t *testing.T) {
	if _, err := exec.LookPath("ssh-add"); err != nil {
		t.Skip("no ssh-add")
	}
	// Win32-OpenSSH's ssh-add reaches an agent through a named pipe:
	// given this socket, it printed nothing [M: Windows 11 26300,
	// 2026-12-24]. Linux and macOS test this.
	if runtime.GOOS == "windows" {
		t.Skip("Windows' ssh-add does not use a unix socket agent")
	}
	// Not t.TempDir(): on macOS $TMPDIR is long enough that the socket
	// path would not fit in sun_path (104 bytes), and bind fails with
	// EINVAL. /tmp is short on every platform (server.md §10 [M]).
	dir, err := os.MkdirTemp("/tmp", "mra")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "agent.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go Refuse(context.Background(), c)
		}
	}()
	key := filepath.Join(dir, "id")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Skipf("ssh-keygen: %v %s", err, out)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-l"}, "The agent has no identities."},
		{[]string{"-L"}, "The agent has no identities."},
		{[]string{key}, "agent refused operation"},
	} {
		cmd := exec.Command("ssh-add", c.args...)
		cmd.Env = []string{"SSH_AUTH_SOCK=" + sock, "HOME=" + dir}
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), c.want) {
			t.Errorf("ssh-add %v printed %q, want %q", c.args, out, c.want)
		}
	}
}

// Whatever a requester sends, Refuse answers each whole, well-formed
// request with exactly one of its two answers, in order, and nothing
// else, and stops at the first bad one or after MaxRefusedRequests.
func FuzzRefuse(f *testing.F) {
	f.Add(requests([]byte{11}, []byte{13, 1, 2, 3}))
	f.Add(requests([]byte{27}, []byte{11})[:7])
	f.Add([]byte{0, 0, 0, 0})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 11})
	f.Fuzz(func(t *testing.T, in []byte) {
		c := &scripted{in: bytes.NewReader(in)}
		Refuse(context.Background(), c)
		// The reference: walk the requests as the protocol frames them.
		var want []byte
		rest := in
		for range MaxRefusedRequests {
			if len(rest) < 4 {
				break
			}
			n := binary.BigEndian.Uint32(rest)
			if n == 0 || n > MaxRefusedRequest || uint64(len(rest)-4) < uint64(n) {
				break
			}
			if rest[4] == agentRequestIdentities {
				want = append(want, noIdentities...)
			} else {
				want = append(want, failure...)
			}
			rest = rest[4+n:]
		}
		if !bytes.Equal(c.out.Bytes(), want) {
			t.Fatalf("answers %x, want %x", c.out.Bytes(), want)
		}
		if !c.closed {
			t.Fatal("the connection is left open")
		}
	})
}
