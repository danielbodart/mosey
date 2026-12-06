package sshclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// bindSignature is the signature blob in a bind's frame.
func bindSignature(t *testing.T, b agent.Bind) []byte {
	t.Helper()
	f := b.Frame()
	_, rest, ok := sshString(f[5:]) // the length, message 27, the name
	_, rest, ok1 := sshString(rest) // the host key
	_, rest, ok2 := sshString(rest) // the session identifier
	sig, _, ok3 := sshString(rest)
	if !ok || !ok1 || !ok2 || !ok3 {
		t.Fatal("a malformed bind frame")
	}
	return sig
}

// agentFixture is a fixture whose user key only the agent holds, a
// recording agent, so the login is signed through it (ssh.md §4.3).
func agentFixture(t *testing.T) (*fixture, Transport, *bindLog) {
	t.Helper()
	f := newFixture(t)
	f.config.IdentityFiles = []string{writeFile(t, f.dir, "id.pub", authorizedLine(f.user.PublicKey()))}
	tr := f.server.transport(t)
	var log *bindLog
	tr.DialAgent, log = recordingAgent(t, f.userKey)
	return f, tr, log
}

// runAgent runs a command that asks for the agent, and returns the Cmd.
func runAgent(t *testing.T, tr Transport, c sshconfig.Resolved) (*Cmd, result) {
	t.Helper()
	cmd := tr.Exec(context.Background(), c, bootstrap.ExecRequest{Remote: "true", ForwardAgent: true}).(*Cmd)
	var out, errb syncBuffer
	cmd.SetStdio(nil, &out, &errb)
	err := cmd.Run()
	return cmd, result{out.String(), errb.String(), bootstrap.ExitStatus(err)}
}

// With the agent asked for, mosey's own SSH makes the bind from its own
// key exchange (D25, ssh.md §6.3). The bind carries the host key that
// known_hosts accepted, the session identifier, and the signature the
// server made over it: Ed25519 signatures are deterministic [RFC 8032],
// so the test makes it again with the server's key. The login's agent
// got the same bind with is_forwarding 0 before it signed. The agent
// request comes before the exec. An agent channel that the server opens
// on this connection is refused: it never reaches the user's agent, and
// mosey's own agent channel does the forwarding (ssh.md §6.4).
func TestMoseysOwnSSHMakesTheBindFromItsKeyExchange(t *testing.T) {
	f, tr, log := agentFixture(t)
	f.server.allowAgent = true
	cmd, r := runAgent(t, tr, f.config)
	if r.status != 0 || r.stderr != "on stderr\n" {
		t.Fatalf("got %+v", r)
	}
	if got := f.server.seen(); !slices.Equal(got, []string{"auth-agent-req@openssh.com", "exec"}) {
		t.Errorf("requests %v", got)
	}
	sid, openErr := f.server.agentOpened()
	if oc, ok := openErr.(*ssh.OpenChannelError); !ok || oc.Reason != ssh.UnknownChannelType {
		t.Errorf("opening an agent channel gave %v, want a refusal", openErr)
	}
	bind, err := cmd.SessionBind()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bind.HostKey.Marshal(), f.hostKey.PublicKey().Marshal()) || !bytes.Equal(bind.SessionID, sid) {
		t.Error("the bind is not for this host and this session")
	}
	want, err := f.hostKey.Sign(rand.Reader, sid)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bindSignature(t, bind), ssh.Marshal(want)) {
		t.Error("the bind's signature is not the server's")
	}
	if got := log.all(); len(got) != 1 || !bytes.Equal(got[0], agent.BindContents(f.hostKey.PublicKey().Marshal(), sid, ssh.Marshal(want), false)) {
		t.Errorf("the login's agent got %d binds, or the wrong one", len(got))
	}
}

// A server that refuses auth-agent-req@openssh.com (AllowAgentForwarding
// no) gives no bind, so the agent is off, as with ssh -A (ssh.md §6.4).
// The run itself goes on, and nothing is written on stderr: the client
// says it once.
func TestAServerThatRefusesTheAgentGivesNoBind(t *testing.T) {
	f, tr, _ := agentFixture(t)
	cmd, r := runAgent(t, tr, f.config)
	if r.status != 0 || r.stderr != "on stderr\n" {
		t.Fatalf("got %+v", r)
	}
	if _, err := cmd.SessionBind(); !errors.Is(err, ErrAgentRefused) {
		t.Errorf("SessionBind = %v", err)
	}
}

// A run that does not ask for the agent sends no agent request and has
// no bind.
func TestARunThatDoesNotAskForTheAgentHasNoBind(t *testing.T) {
	f, tr, _ := agentFixture(t)
	f.server.allowAgent = true
	cmd := tr.Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "true"}).(*Cmd)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if got := f.server.seen(); !slices.Equal(got, []string{"exec"}) {
		t.Errorf("requests %v", got)
	}
	if _, err := cmd.SessionBind(); err == nil {
		t.Error("a bind")
	}
}

// When the tap reads no reply it can trust, there is no bind, so the
// agent is not asked for at all (D25: no trustworthy bind, no agent), and
// the login gets no bind. Here the server sends more lines before its
// version than the tap reads (ssh.md §6.3), which x/crypto still takes.
func TestNoVerifiedSignatureMeansNoAgentRequest(t *testing.T) {
	f, tr, log := agentFixture(t)
	f.server.allowAgent = true
	dial := tr.dial
	tr.dial = func(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
		c, err := dial(ctx, addr, timeout)
		if err != nil {
			return nil, err
		}
		lines := strings.Repeat(strings.Repeat("x", 200)+"\r\n", maxTapVersion/200+1)
		return &prefixConn{Conn: c, r: io.MultiReader(strings.NewReader(lines), c)}, nil
	}
	cmd, r := runAgent(t, tr, f.config)
	if r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if _, err := cmd.SessionBind(); !errors.Is(err, ErrNoSessionBind) {
		t.Errorf("SessionBind = %v", err)
	}
	if got := f.server.seen(); slices.Contains(got, "auth-agent-req@openssh.com") {
		t.Errorf("the agent was asked for: %v", got)
	}
	if n := len(log.all()); n != 0 {
		t.Errorf("the login's agent got %d binds", n)
	}
}

// prefixConn reads r in place of the connection.
type prefixConn struct {
	net.Conn
	r io.Reader
}

func (c *prefixConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// SessionBind waits for the agent request's reply, so the client can call
// it before it writes the line, and the line says !agent=yes only for a
// forwarded agent (bootstrap.md §8). The run reads its stdin only after
// the answer, so the answer cannot depend on the line.
func TestSessionBindWaitsForTheAgentRequestsReply(t *testing.T) {
	f, tr, _ := agentFixture(t)
	f.server.allowAgent = true
	cmd := tr.Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "true", ForwardAgent: true}).(*Cmd)
	inR, inW := io.Pipe()
	var out, errb syncBuffer
	cmd.SetStdio(inR, &out, &errb)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd.SessionBind(); err != nil {
		t.Fatalf("SessionBind = %v", err)
	}
	inW.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

// A run that ends before the agent request has its reply gives
// bootstrap.ErrNoAgentAnswer: the run's own failure says what went
// wrong, so the client says nothing more about the agent.
func TestARunThatEndsBeforeTheAgentReplyHasNoAnswer(t *testing.T) {
	f, tr, _ := agentFixture(t)
	tr.dial = func(context.Context, string, time.Duration) (net.Conn, error) {
		return nil, errors.New("no route to host")
	}
	cmd, r := runAgent(t, tr, f.config)
	if r.status == 0 {
		t.Fatalf("got %+v", r)
	}
	if _, err := cmd.SessionBind(); !errors.Is(err, bootstrap.ErrNoAgentAnswer) {
		t.Errorf("SessionBind = %v", err)
	}
}
