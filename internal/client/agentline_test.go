package client

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// bindSSH is an shSSH whose runs answer the agent request as mosey's own
// SSH does (ssh.md §6.5): with bind, or with err.
type bindSSH struct {
	*shSSH
	bind agent.Bind
	err  error
}

func (s *bindSSH) Exec(ctx context.Context, c sshconfig.Resolved, r bootstrap.ExecRequest) bootstrap.Cmd {
	return &bindCmd{Cmd: s.shSSH.Exec(ctx, c, r), bind: s.bind, err: s.err}
}

type bindCmd struct {
	bootstrap.Cmd
	bind agent.Bind
	err  error
}

func (c *bindCmd) SessionBind() (agent.Bind, error) { return c.bind, c.err }

// agentLine runs the bootstrap with ForwardAgent yes, an agent socket,
// and runs that answer the agent request with bind or err. It returns
// the line that the server read, and what the user was told.
func agentLine(t *testing.T, bind agent.Bind, err error, knownHosts string) (bootstrap.ClientLine, string) {
	t.Helper()
	dir := t.TempDir()
	config := sshconfig.Resolved{HostName: "far", Port: 22, ForwardAgent: true, UserKnownHosts: []string{knownHosts}}
	tr := &bindSSH{shSSH: fakeSSH(t, dir, config, false), bind: bind, err: err}
	var stderr strings.Builder
	b := &spawn{
		ssh:    bootstrap.SSH{Transport: tr, Destination: "far", Server: fakeServer(t, dir, credLine(), nil, "0")},
		line:   testLine(),
		stderr: &stderr,
		log:    slog.New(slog.DiscardHandler),
		agent:  userenv.Agent{Socket: filepath.Join(dir, "agent.sock")},
	}
	if _, _, err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	stdin, rerr := os.ReadFile(filepath.Join(dir, "stdin"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	line, perr := bootstrap.ParseClientLine(stdin)
	if perr != nil {
		t.Fatalf("the server read %q: %v", stdin, perr)
	}
	if line.Agent != (b.forward != nil) {
		t.Errorf("the line says agent=%v, the forwarder is %v", line.Agent, b.forward)
	}
	return line, stderr.String()
}

// A server that refuses the agent request gives no bind, so the agent is
// off (bootstrap.md §8 step 4). The line must then not say !agent=yes:
// else the far shell gets an SSH_AUTH_SOCK with no agent behind it, where
// ssh -A gives none (agent.md §1, §4.1).
func TestTheLineSaysNoAgentWhenTheServerRefusesIt(t *testing.T) {
	line, said := agentLine(t, agent.Bind{}, errors.New("the server refused agent forwarding"), filepath.Join(t.TempDir(), "known_hosts"))
	if line.Agent {
		t.Error("the line says !agent=yes for an agent that is not forwarded")
	}
	if !strings.Contains(said, "mosey: not forwarding the agent: the server refused agent forwarding") {
		t.Errorf("the user was told %q", said)
	}
}

// A bind whose host key known_hosts does not list is not pinned, so the
// agent is off and the line says no agent (agent.md §2.3, §2.4).
func TestTheLineSaysNoAgentWhenThePinFails(t *testing.T) {
	bind, _ := testBind(t)
	line, said := agentLine(t, bind, nil, filepath.Join(t.TempDir(), "known_hosts"))
	if line.Agent {
		t.Error("the line says !agent=yes for an agent that is not forwarded")
	}
	if !strings.Contains(said, "mosey: not forwarding the agent: no known_hosts file lists far") {
		t.Errorf("the user was told %q", said)
	}
}

// A verified bind that pins gives a forwarder, and the line says
// !agent=yes, so the server makes the agent socket (server.md §2.7).
func TestTheLineSaysAgentWhenTheBindIsPinned(t *testing.T) {
	bind, key := testBind(t)
	kh := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(kh, []byte(knownhosts.Line([]string{"far"}, key)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	line, said := agentLine(t, bind, nil, kh)
	if !line.Agent {
		t.Error("the line does not say !agent=yes for a forwarded agent")
	}
	if said != "" {
		t.Errorf("the user was told %q", said)
	}
}

// testBind is a verified bind by a new host key, and that key.
func testBind(t *testing.T) (agent.Bind, ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	sid := make([]byte, 32)
	rand.Read(sid)
	sig, err := signer.Sign(rand.Reader, sid)
	if err != nil {
		t.Fatal(err)
	}
	bind, err := agent.NewBind(signer.PublicKey().Marshal(), sid, ssh.Marshal(sig))
	if err != nil {
		t.Fatal(err)
	}
	return bind, signer.PublicKey()
}

// IdentityAgent none turns the agent off even with ForwardAgent yes, as
// in ssh (bootstrap.md §5). The note names that cause, not SSH_AUTH_SOCK,
// which plays no part (agent.md §2.4).
func TestIdentityAgentNoneSaysTheConfigTurnedTheAgentOff(t *testing.T) {
	var stderr strings.Builder
	b := &spawn{
		stderr: &stderr,
		log:    slog.New(slog.DiscardHandler),
		agent:  userenv.Agent{Socket: filepath.Join(t.TempDir(), "agent.sock")},
	}
	if sock := b.sshAgent(sshconfig.Resolved{ForwardAgent: true, IdentityAgent: "none"}); sock != "" {
		t.Errorf("the agent %q is forwarded", sock)
	}
	if b.ssh.ForwardAgent {
		t.Error("the connection asks for the agent")
	}
	if want := "mosey: not forwarding the agent: IdentityAgent is none in the ssh config\n"; stderr.String() != want {
		t.Errorf("the user was told %q, want %q", stderr.String(), want)
	}
}
