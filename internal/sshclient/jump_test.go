package sshclient

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/transport"
)

// streams is an in-process jump connection's stream half: a client mux
// and a server mux over a lossless pair of queues, with jump.Server's
// Accept on A's side, as proto has it (jump.md §4.4). Dial is A's forward
// role.
type streams struct {
	client *channel.Mux
	stop   func()
}

func newStreams(dial jump.Dial) *streams {
	c, s := queuePair()
	sv := &jump.Server{Dial: dial}
	ctx, cancel := context.WithCancel(context.Background())
	cm := channel.NewMux(c, channel.Config{Role: channel.Client})
	sm := channel.NewMux(s, channel.Config{Role: channel.Server, Accept: sv.Accept})
	var wg sync.WaitGroup
	wg.Go(func() { cm.Run(ctx) })
	wg.Go(func() { sm.Run(ctx) })
	return &streams{client: cm, stop: func() { cancel(); wg.Wait() }}
}

// jumpDialer is what the client's carrier gives sshclient: a direct-tcp
// stream to the host and port, as a net.Conn.
func (s *streams) jumpDialer() JumpDialer {
	return func(ctx context.Context, host string, port uint16) (net.Conn, error) {
		st, err := s.client.Open(ctx, channel.Request{Type: channel.TypeDirectTCP, Host: host, Port: port})
		if err != nil {
			return nil, err
		}
		return jump.NewConn(st), nil
	}
}

// queue is one end of a lossless in-memory pair of CHANNEL frame queues.
type queue struct {
	in, out chan []byte
}

func queuePair() (*queue, *queue) {
	a, b := make(chan []byte, 1024), make(chan []byte, 1024)
	return &queue{in: a, out: b}, &queue{in: b, out: a}
}

func (q *queue) SendChannel(b []byte) error {
	select {
	case q.out <- bytes.Clone(b):
		return nil
	default:
		return transport.ErrBlocked
	}
}

func (q *queue) RecvChannel(ctx context.Context) ([]byte, error) {
	select {
	case b := <-q.in:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (q *queue) MaxPayload() int { return transport.MaxPayload }

// The jump stream's deadlines bound ConnectTimeout, as a TCP socket's do
// (jump.md §7.1, ssh.md §4.1): a B that never answers the version
// exchange fails after ConnectTimeout, in virtual time.
func TestThroughAJumpHostConnectTimeoutBoundsTheVersionExchange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		st := newStreams(func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
			pr, pw := net.Pipe()
			go func() {
				// B reads and says nothing.
				buf := make([]byte, 512)
				for {
					if _, err := pw.Read(buf); err != nil {
						return
					}
				}
			}()
			return jump.Dialed{Conn: pr, Reached: netip.MustParseAddr("10.0.0.2")}, nil
		})
		defer st.stop()
		c := f.config
		c.HostName, c.Port, c.ConnectTimeout = "b.internal", 2222, 5*time.Second
		writeFile(t, f.dir, "known_hosts", "[b.internal]:2222 "+authorizedLine(f.hostKey.PublicKey()))
		tr := Transport{Jump: st.jumpDialer()}
		start := time.Now()
		r := run(t, tr, c, bootstrap.ExecRequest{Remote: "true"}, "")
		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("the run failed after %v, want ConnectTimeout, 5s", took)
		}
		if r.status != StatusFailed || !strings.Contains(r.stderr, "timed out") {
			t.Errorf("got %+v", r)
		}
	})
}

// A config with a jump host and no Jump to carry it is refused before any
// dial: to connect straight to the host would ignore the jump host.
func TestAJumpHostThatIsNotConnectedIsNotDialledAround(t *testing.T) {
	f := newFixture(t)
	tr := f.server.transport(t)
	c := f.config
	c.ProxyJump, c.ProxyJumpText = []sshconfig.Hop{{Host: "a"}}, "a"
	r := run(t, tr, c, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "the jump host a is not connected") {
		t.Errorf("got %+v", r)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.dials != 0 {
		t.Errorf("the host was dialled %d times", f.server.dials)
	}
}

// A dial through the jump host that fails prints nothing: its error is
// already the user's one line, which the client says (jump.md §9). The
// run fails, and Through set the dialer that failed.
func TestAFailedDialThroughAJumpHostPrintsNothing(t *testing.T) {
	f := newFixture(t)
	refused := errors.New("a refused the connection")
	tr := Transport{}.Through(func(context.Context, string, uint16) (net.Conn, error) { return nil, refused }).(Transport)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || r.stderr != "" {
		t.Errorf("got %+v", r)
	}
}
