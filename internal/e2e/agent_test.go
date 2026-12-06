//go:build linux

package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
)

// agentFrame is an agent protocol message with its length prefix.
func agentFrame(body []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...)
}

func sshString(b, s []byte) []byte {
	return append(binary.BigEndian.AppendUint32(b, uint32(len(s))), s...)
}

// testBind is a session-bind as ssh sends one at the bootstrap: a
// throwaway host key's signature over a session id, for forwarding.
func testBind(t *testing.T) agent.Bind {
	t.Helper()
	key, err := ssh.NewSignerFromKey(mustEd25519(t))
	if err != nil {
		t.Fatal(err)
	}
	sid := bytes.Repeat([]byte{0x5a}, 32)
	sig, err := key.Sign(rand.Reader, sid)
	if err != nil {
		t.Fatal(err)
	}
	body := sshString([]byte{27}, []byte(agent.SessionBindExtension))
	body = sshString(body, key.PublicKey().Marshal())
	body = sshString(body, sid)
	body = sshString(body, ssh.Marshal(sig))
	b, err := agent.ParseBind(agentFrame(append(body, 1)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readAgentFrame(r io.Reader) ([]byte, error) {
	var l [4]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	f := make([]byte, 4+binary.BigEndian.Uint32(l[:]))
	copy(f, l[:])
	_, err := io.ReadFull(r, f[4:])
	return f, err
}

// agentSession is a client and a server Session over netsim, as in
// netsim_test.go, with the client forwarding to fwd (nil for none) and
// the server's Session kept so a test can hand it agent connections.
func agentSession(t *testing.T, p netsim.Profile, fwd *agent.Forwarder) *server.Session {
	t.Helper()
	return agentSessionAfter(t, p, fwd, nil, nil)
}

// agentSessionAfter is agentSession with early run on the server's
// Session after it starts and before the client does, and the server
// logging to log if it is not nil.
func agentSessionAfter(t *testing.T, p netsim.Profile, fwd *agent.Forwarder, early func(*server.Session), log *slog.Logger) *server.Session {
	t.Helper()
	n := newSimNet(t, p)
	if log != nil {
		n.log = log
	}
	ctx, cancel := context.WithCancel(context.Background())
	em, err := emu.New(80, 24, emu.Options{ScrollbackCells: emu.DefaultScrollbackCells})
	if err != nil {
		t.Fatal(err)
	}
	prog := newShell()
	srv := &server.Session{Listener: transport.Listen(n.sc, n.creds, n.log), Terminal: prog, Emulator: em, Log: n.log, Host: simHost}
	served := make(chan error, 1)
	go func() { served <- srv.Run(ctx) }()
	if early != nil {
		early(srv)
	}
	user := &userTerminal{keys: make(chan []byte), resized: make(chan struct{})}
	cli := &client.Session{Conn: n.cc, Server: serverAddr, Credential: n.cred, Key: n.key, Terminal: user, Log: n.log,
		Capabilities: render.Capabilities{UTF8: true}, Agent: fwd}
	ran := make(chan error, 1)
	go func() { ran <- cli.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		close(user.keys)
		prog.Close()
		<-served
		<-ran
	})
	// The session is up once the user sees the shell's prompt.
	for !bytes.Contains(user.bytes(), []byte("$")) {
		time.Sleep(50 * time.Millisecond)
	}
	return srv
}

// A program on the far host talks to the user's agent over the session,
// as under ssh -A: the agent first sees ssh's bind, replayed, and its
// answer to it never reaches the program; then a request and an
// extension message (unheard-of@example.com, D28) arrive byte for byte,
// and the agent's answers go back byte for byte, over a LAN and over a
// lossy hotel wifi (agent.md §1, §3).
func TestAFarProgramReachesTheUsersAgentThroughTheSession(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	for _, p := range []netsim.Profile{netsim.LAN(), netsim.HotelWifi()} {
		t.Run(p.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				bind := testBind(t)
				agentSide, forwarded := net.Pipe()
				srv := agentSession(t, p, &agent.Forwarder{Bind: bind, Dial: func(context.Context) (net.Conn, error) { return forwarded, nil }})

				requests := [][]byte{
					agentFrame([]byte{11}), // REQUEST_IDENTITIES
					agentFrame(append(sshString([]byte{27}, []byte("unheard-of@example.com")), bytes.Repeat([]byte{0, 0x1b, 0x9b, 0xff}, 2300)...)),
				}
				answers := [][]byte{
					agentFrame([]byte{12, 0, 0, 0, 0}),
					agentFrame(append([]byte{6}, bytes.Repeat([]byte("signed statement "), 600)...)),
				}
				agentErr := make(chan error, 1)
				go func() {
					got, err := readAgentFrame(agentSide)
					if err != nil || !bytes.Equal(got, bind.Frame()) {
						agentErr <- errors.New("the agent's first message is not the replayed bind")
						return
					}
					agentSide.Write(agentFrame([]byte{5})) // an agent that does not know session-bind
					for i, want := range requests {
						got, err := readAgentFrame(agentSide)
						if err != nil || !bytes.Equal(got, want) {
							agentErr <- errors.New("a request was changed on the way")
							return
						}
						agentSide.Write(answers[i])
					}
					agentErr <- nil
				}()

				program, local := net.Pipe()
				srv.AgentConn(local)
				for i, req := range requests {
					program.Write(req)
					got, err := readAgentFrame(program)
					if err != nil || !bytes.Equal(got, answers[i]) {
						t.Fatalf("answer %d: %d bytes, %v", i, len(got), err)
					}
				}
				if err := <-agentErr; err != nil {
					t.Fatal(err)
				}
				program.Close()
			})
		})
	}
}

// logLines is a server log a test reads back.
type logLines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logLines) logger() *slog.Logger { return slog.New(slog.NewTextHandler(l, nil)) }

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// count is how many lines hold every one of parts.
func (l *logLines) count(parts ...string) int {
	n := 0
	for line := range strings.Lines(l.String()) {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(line, p)
		}
		if all {
			n++
		}
	}
	return n
}

// The reasons proto logs a refused agent connection for (agent.md §4.3).
const (
	refusedNoClient = `msg="refusing an agent connection: no client is attached"`
	refusedLate     = `msg="refusing an agent connection: no client attached in time"`
	refusedNoAgent  = `msg="refusing an agent connection: the attached client forwards no agent"`
	refusedChannels = `msg="refusing an agent connection: the attached client has the most agent channels open"`
	refusedTooMany  = `msg="closing an agent connection unanswered: too many refused connections are open"`
)

// signRequest is an SSH2_AGENTC_SIGN_REQUEST, as git's ssh-keygen -Y sign
// sends one. Its contents do not matter to a refusal.
var signRequest = agentFrame(append([]byte{13}, bytes.Repeat([]byte{1}, 120)...))

// isRefused checks that program is answered as an agent with no keys
// would: an empty list, then a failure for a signature (agent.md §4.3).
func isRefused(t *testing.T, program net.Conn) {
	t.Helper()
	for _, c := range []struct{ req, want []byte }{
		{agentFrame([]byte{11}), agentFrame([]byte{12, 0, 0, 0, 0})},
		{signRequest, agentFrame([]byte{5})},
	} {
		go program.Write(c.req)
		if got, err := readAgentFrame(program); err != nil || !bytes.Equal(got, c.want) {
			t.Fatalf("a refused connection answered %x, %v; want %x", got, err, c.want)
		}
	}
}

// A client that forwards no agent offers no agent channel. The far
// program finds an agent with no keys, so `ssh-add -l` says "The agent
// has no identities." and not "communication with agent failed", and
// the server logs why, once (agent.md §2.4, §4.2, §4.3).
func TestWithoutAnAgentTheFarProgramFindsAnAgentWithNoKeys(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		var logs logLines
		srv := agentSessionAfter(t, netsim.LAN(), nil, nil, logs.logger())
		program, local := net.Pipe()
		srv.AgentConn(local)
		isRefused(t, program)
		program.Close()
		if n := logs.count(refusedNoAgent); n != 1 {
			t.Errorf("%d log lines say the client forwards no agent, want 1:\n%s", n, logs.String())
		}
		if n := logs.count("refusing an agent connection"); n != 1 {
			t.Errorf("%d refusals logged, want 1", n)
		}
	})
}

// At most MaxRefusedAgentConns refused connections are answered at once:
// the next is closed unanswered, with its own log line that names the
// limit, until one of them ends (agent.md §4.3).
func TestRefusedAgentConnectionsAreBounded(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		var logs logLines
		srv := agentSessionAfter(t, netsim.LAN(), nil, nil, logs.logger())
		var open []net.Conn
		for range server.MaxRefusedAgentConns {
			program, local := net.Pipe()
			srv.AgentConn(local)
			isRefused(t, program)
			open = append(open, program)
		}
		program, local := net.Pipe()
		srv.AgentConn(local)
		go program.Write(agentFrame([]byte{11}))
		if _, err := program.Read(make([]byte, 1)); err == nil {
			t.Error("a refused connection over the limit was answered")
		}
		if n := logs.count(refusedTooMany, "limit="+strconv.Itoa(server.MaxRefusedAgentConns)); n != 1 {
			t.Errorf("%d log lines say too many refused connections are open, want 1:\n%s", n, logs.String())
		}
		open[0].Close()
		synctest.Wait()
		program, local = net.Pipe()
		srv.AgentConn(local)
		isRefused(t, program)
		for _, c := range append(open[1:], program) {
			c.Close()
		}
	})
}

// A client with channel.MaxStreams agent channels open gets no more: the
// next far program finds an agent with no keys, and the server logs the
// reason and the limit (agent.md §4.2, §4.3).
func TestAClientWithTheMostAgentChannelsOpenGetsNoMore(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		var logs logLines
		// An agent with one key, so its answers differ from a refusal's.
		oneKey := agentFrame([]byte{12, 0, 0, 0, 1})
		var dials atomic.Int32
		dial := func(context.Context) (net.Conn, error) {
			dials.Add(1)
			agentSide, forwarded := net.Pipe()
			go func() {
				for {
					if _, err := readAgentFrame(agentSide); err != nil {
						agentSide.Close()
						return
					}
					agentSide.Write(oneKey)
				}
			}()
			return forwarded, nil
		}
		srv := agentSessionAfter(t, netsim.LAN(), &agent.Forwarder{Unbound: true, Dial: dial}, nil, logs.logger())
		var open []net.Conn
		for range channel.MaxStreams {
			program, local := net.Pipe()
			srv.AgentConn(local)
			go program.Write(agentFrame([]byte{11}))
			if got, err := readAgentFrame(program); err != nil || !bytes.Equal(got, oneKey) {
				t.Fatalf("a forwarded connection answered %x, %v", got, err)
			}
			open = append(open, program)
		}
		program, local := net.Pipe()
		srv.AgentConn(local)
		isRefused(t, program)
		if n := dials.Load(); n != channel.MaxStreams {
			t.Errorf("the agent was dialled %d times, want %d", n, channel.MaxStreams)
		}
		if n := logs.count(refusedChannels, "limit="+strconv.Itoa(channel.MaxStreams)); n != 1 {
			t.Errorf("%d log lines say the client has the most channels open, want 1:\n%s", n, logs.String())
		}
		for _, c := range append(open, program) {
			c.Close()
		}
	})
}

// A program the login rc runs, such as `ssh-add -l`, connects before the
// client has finished its handshake; it is held until the client attaches
// and then reaches the agent, as under ssh -A, where the agent is there
// from the shell's first line (agent.md §4.2).
func TestAnAgentConnectionMadeBeforeTheClientAttachesWaitsForIt(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		bind := testBind(t)
		agentSide, forwarded := net.Pipe()
		go func() {
			if _, err := readAgentFrame(agentSide); err != nil {
				return
			}
			agentSide.Write(agentFrame([]byte{6})) // the bind's answer
			if _, err := readAgentFrame(agentSide); err != nil {
				return
			}
			agentSide.Write(agentFrame([]byte{12, 0, 0, 0, 0}))
		}()
		program, local := net.Pipe()
		agentSessionAfter(t, netsim.LAN(), &agent.Forwarder{Bind: bind, Dial: func(context.Context) (net.Conn, error) { return forwarded, nil }},
			func(srv *server.Session) {
				srv.AgentConn(local)
				// The connection waits a while for the client, not at once.
				time.Sleep(time.Second)
			}, nil)
		go program.Write(agentFrame([]byte{11}))
		got, err := readAgentFrame(program)
		if err != nil || !bytes.Equal(got, agentFrame([]byte{12, 0, 0, 0, 0})) {
			t.Fatalf("the early program's answer: %x, %v", got, err)
		}
		program.Close()
	})
}

// If no client attaches within AgentStartupHold, a connection held for
// one is refused then, so a requester does not wait for ever: it finds an
// agent with no keys. A connection made after the hold, still with no
// client, is refused at once. Each logs its own reason (agent.md §4.2,
// §4.3).
func TestAnAgentConnectionWithNoClientIsRefusedAfterTheHold(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		n := newSimNet(t, netsim.LAN())
		var logs logLines
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		em, err := emu.New(80, 24, emu.Options{ScrollbackCells: emu.DefaultScrollbackCells})
		if err != nil {
			t.Fatal(err)
		}
		prog := newShell()
		defer prog.Close()
		srv := &server.Session{Listener: transport.Listen(n.sc, n.creds, n.log), Terminal: prog, Emulator: em, Log: logs.logger(), Host: simHost}
		served := make(chan error, 1)
		go func() { served <- srv.Run(ctx) }()
		program, local := net.Pipe()
		start := time.Now()
		srv.AgentConn(local)
		isRefused(t, program)
		if waited := time.Since(start); waited < server.AgentStartupHold || waited > server.AgentStartupHold+time.Second {
			t.Errorf("answered after %v, want %v", waited, server.AgentStartupHold)
		}
		program.Close()

		program, local = net.Pipe()
		start = time.Now()
		srv.AgentConn(local)
		isRefused(t, program)
		if waited := time.Since(start); waited != 0 {
			t.Errorf("a connection after the hold waited %v", waited)
		}
		program.Close()
		if logs.count(refusedLate) != 1 || logs.count(refusedNoClient) != 1 {
			t.Errorf("want one line for each reason:\n%s", logs.String())
		}
		cancel()
		<-served
	})
}

func mustEd25519(t *testing.T) any {
	t.Helper()
	_, priv, err := ed25519GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

var ed25519GenerateKey = func() (any, any, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	return pub, priv, err
}
