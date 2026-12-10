package sshclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
)

// jumpHostBind is the pinned bind of a session to a jump host A, with
// is_forwarding 1, as the client keeps it (bootstrap.md §8): A's host key,
// a session identifier, and A's signature over it.
func jumpHostBind(t *testing.T) agent.Bind {
	t.Helper()
	signer, _ := newKey(t)
	sid := make([]byte, 32)
	rand.Read(sid)
	sig, err := signer.Sign(rand.Reader, sid)
	if err != nil {
		t.Fatal(err)
	}
	b, err := agent.NewBind(signer.PublicKey().Marshal(), sid, ssh.Marshal(sig))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// forwardedDial is a dial to the agent that the client forwards to A.
func forwardedDial(dial func() (net.Conn, error)) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) { return dial() }
}

// A hand-up's login to B (jump.md §14.2) sends the agent A's bind, with
// is_forwarding 1, then the bind of its own key exchange, with
// is_forwarding 0, and only then signs: the chain that `ssh -A A`, then
// `ssh B` on A, shows the agent.
func TestAForwardedLoginBindsTheJumpHostThenItsOwn(t *testing.T) {
	f, tr, log := agentFixture(t)
	a := jumpHostBind(t)
	dial := tr.DialAgent
	tr.DialAgent = nil
	fwd := tr.ForwardedThrough(a, forwardedDial(dial)).(Transport)
	r := run(t, fwd, f.config, bootstrap.ExecRequest{Remote: "x"}, "")
	if r.status != 0 {
		t.Fatalf("the login failed: %+v", r)
	}
	binds := log.all()
	if len(binds) != 2 {
		t.Fatalf("the agent got %d binds, want A's then B's", len(binds))
	}
	if want := a.Frame()[4+1+4+len(agent.SessionBindExtension):]; !bytes.Equal(binds[0], want) {
		t.Errorf("the first bind is not A's, for forwarding")
	}
	b := binds[1]
	if b[len(b)-1] != 0 {
		t.Errorf("B's bind has is_forwarding %d", b[len(b)-1])
	}
	key, _, ok := sshString(b)
	if !ok || !bytes.Equal(key, f.hostKey.PublicKey().Marshal()) {
		t.Errorf("the second bind does not carry B's host key")
	}
}

// refusingBindAgent is a throwaway in-process agent that takes A's bind,
// for forwarding, and refuses the login's own bind, as an agent that
// cannot verify it would. It counts the signs it is asked for.
type refusingBindAgent struct {
	sshagent.ExtendedAgent
	mu    sync.Mutex
	signs int
}

func (a *refusingBindAgent) Extension(typ string, contents []byte) ([]byte, error) {
	if typ != agent.SessionBindExtension || len(contents) == 0 || contents[len(contents)-1] != 1 {
		return nil, sshagent.ErrExtensionUnsupported
	}
	return []byte{6}, nil // SSH_AGENT_SUCCESS
}

func (a *refusingBindAgent) SignWithFlags(key ssh.PublicKey, data []byte, flags sshagent.SignatureFlags) (*ssh.Signature, error) {
	a.mu.Lock()
	a.signs++
	a.mu.Unlock()
	return a.ExtendedAgent.SignWithFlags(key, data, flags)
}

func (a *refusingBindAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.SignWithFlags(key, data, 0)
}

// A forwarded login whose own bind does not reach the agent does not sign
// (jump.md §14.2): the agent would see a sign after A's bind, for
// forwarding, with no destination, which it could take as a sign for A.
func TestAForwardedLoginDoesNotSignWhenItsOwnBindFails(t *testing.T) {
	f := newFixture(t)
	f.config.IdentityFiles = []string{writeFile(t, f.dir, "id.pub", authorizedLine(f.user.PublicKey()))}
	kr := sshagent.NewKeyring()
	if err := kr.Add(sshagent.AddedKey{PrivateKey: f.userKey}); err != nil {
		t.Fatal(err)
	}
	ag := &refusingBindAgent{ExtendedAgent: kr.(sshagent.ExtendedAgent)}
	dial := func() (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			sshagent.ServeAgent(ag, b)
			b.Close()
		}()
		return a, nil
	}
	tr := f.server.transport(t).ForwardedThrough(jumpHostBind(t), forwardedDial(dial)).(Transport)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "x"}, "")
	if r.status != StatusFailed {
		t.Errorf("the login did not fail: %+v", r)
	}
	ag.mu.Lock()
	signs := ag.signs
	ag.mu.Unlock()
	if signs != 0 {
		t.Errorf("the agent was asked for %d signs", signs)
	}
	if got := f.server.seen(); len(got) != 0 {
		t.Errorf("the login ran %q", got)
	}
}

// A forwarded login signs only with the agent: a key file of the client's
// is not something that a program on A could use (jump.md §14.2). With an
// agent that lacks the key, the login fails, and says why.
func TestAForwardedLoginDoesNotSignWithAKeyFile(t *testing.T) {
	f := newFixture(t)
	dial, _ := recordingAgent(t)
	tr := f.server.transport(t).ForwardedThrough(jumpHostBind(t), forwardedDial(dial)).(Transport)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "x"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "signs only with the agent") {
		t.Errorf("got %+v", r)
	}
	if got := f.server.seen(); len(got) != 0 {
		t.Errorf("the login ran %q", got)
	}
}

// With no agent to reach, a forwarded login fails before it dials: it has
// nothing to sign with (jump.md §14.2).
func TestAForwardedLoginWithNoAgentFails(t *testing.T) {
	f := newFixture(t)
	tr := f.server.transport(t).ForwardedThrough(jumpHostBind(t), func(context.Context) (net.Conn, error) {
		return nil, net.ErrClosed
	}).(Transport)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "x"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "forwarded agent") {
		t.Errorf("got %+v", r)
	}
}

// KnowsHostKey answers before anything connects: a host that known_hosts
// lists is known, and one it does not list is not, with no error (jump.md
// §14.1 step 6).
func TestKnowsHostKeyAnswersFromKnownHostsAlone(t *testing.T) {
	f := newFixture(t)
	tr := Transport{}
	if known, err := tr.KnowsHostKey(f.config); err != nil || !known {
		t.Errorf("a listed host: %v, %v", known, err)
	}
	other := f.config
	other.HostName = "192.0.2.9"
	if known, err := tr.KnowsHostKey(other); err != nil || known {
		t.Errorf("an unlisted host: %v, %v", known, err)
	}
	alias := other
	alias.HostKeyAlias = "127.0.0.1"
	if known, err := tr.KnowsHostKey(alias); err != nil || !known {
		t.Errorf("a HostKeyAlias that is listed: %v, %v", known, err)
	}
}
