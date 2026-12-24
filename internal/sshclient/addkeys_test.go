package sshclient

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// addAgent is a throwaway in-process agent that keeps each key added to
// it as the wire gave it, constraints too, and holds no key at first.
// fail, when set, refuses every add.
type addAgent struct {
	sshagent.ExtendedAgent
	mu   sync.Mutex
	adds []sshagent.AddedKey
	fail error
}

func (a *addAgent) Add(k sshagent.AddedKey) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.adds = append(a.adds, k)
	return a.fail
}

func (a *addAgent) added() []sshagent.AddedKey {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]sshagent.AddedKey(nil), a.adds...)
}

func newAddAgent(t *testing.T) (*addAgent, func() (net.Conn, error)) {
	t.Helper()
	a := &addAgent{ExtendedAgent: sshagent.NewKeyring().(sshagent.ExtendedAgent)}
	return a, func() (net.Conn, error) {
		c, s := net.Pipe()
		go func() {
			sshagent.ServeAgent(a, s)
			s.Close()
		}()
		return c, nil
	}
}

// questions is a throwaway ask prompt that answers yes or no, and keeps
// each question.
type questions struct {
	mu     sync.Mutex
	answer bool
	asked  []string
}

func (q *questions) ask(_ context.Context, question string) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, question)
	return q.answer, nil
}

func addFixture(t *testing.T, mode sshconfig.AddKeys) (*fixture, Transport, *addAgent, string) {
	t.Helper()
	f, tr, enc := encryptedFixture(t, &asker{answers: []string{"right"}})
	ag, dial := newAddAgent(t)
	tr.DialAgent = dial
	f.config.AddKeysToAgent = mode
	return f, tr, ag, enc
}

func TestAddKeysToAgentYesAddsTheUnlockedKey(t *testing.T) {
	f, tr, ag, enc := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysYes})
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	adds := ag.added()
	if len(adds) != 1 || adds[0].LifetimeSecs != 0 || adds[0].ConfirmBeforeUse || adds[0].Comment != enc {
		t.Fatalf("adds %+v", adds)
	}
	// The next login of the process adds it no more.
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 || len(ag.added()) != 1 {
		t.Fatalf("the second login: %+v, %d adds", r, len(ag.added()))
	}
}

// ssh adds an unencrypted key too [ssh: checked black-box] (ssh.md
// §4.3.3), with the comment of its .pub file.
func TestAddKeysToAgentAddsAnUnencryptedKeyToo(t *testing.T) {
	f, tr, ag, _ := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysYes})
	plain := privateKeyFile(t, f.dir, "plain", f.userKey, "")
	writeFile(t, f.dir, "plain.pub", strings.TrimSuffix(authorizedLine(f.user.PublicKey()), "\n")+" me@box\n")
	f.config.IdentityFiles = []string{plain}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if adds := ag.added(); len(adds) != 1 || adds[0].Comment != "me@box" {
		t.Fatalf("adds %+v", adds)
	}
}

func TestAddKeysToAgentConfirmAndATimeSetTheConstraints(t *testing.T) {
	for _, c := range []struct {
		mode     sshconfig.AddKeys
		lifetime uint32
		confirm  bool
	}{
		{sshconfig.AddKeys{Mode: sshconfig.AddKeysConfirm}, 0, true},
		{sshconfig.AddKeys{Mode: sshconfig.AddKeysConfirm, Lifetime: time.Hour}, 3600, true},
		{sshconfig.AddKeys{Mode: sshconfig.AddKeysYes, Lifetime: 90 * time.Second}, 90, false},
	} {
		f, tr, ag, _ := addFixture(t, c.mode)
		if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
			t.Fatalf("%s: %+v", c.mode, r)
		}
		if adds := ag.added(); len(adds) != 1 || adds[0].LifetimeSecs != c.lifetime || adds[0].ConfirmBeforeUse != c.confirm {
			t.Errorf("%s: adds %+v", c.mode, adds)
		}
	}
}

func TestAddKeysToAgentNoAddsNothing(t *testing.T) {
	f, tr, ag, _ := addFixture(t, sshconfig.AddKeys{})
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 || len(ag.added()) != 0 {
		t.Fatalf("got %+v, adds %+v", r, ag.added())
	}
}

func TestAddKeysToAgentAskAddsOnlyAfterAYes(t *testing.T) {
	for _, yes := range []bool{false, true} {
		f, tr, ag, enc := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysAsk})
		q := &questions{answer: yes}
		tr.Prompts.Ask = q.ask
		for range 2 {
			if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
				t.Fatalf("yes %v: %+v", yes, r)
			}
		}
		want := "Add key " + enc + " (" + enc + ") to agent?"
		if len(q.asked) != 1 || q.asked[0] != want {
			t.Errorf("yes %v: questions %q, want one %q", yes, q.asked, want)
		}
		if n, wantN := len(ag.added()), map[bool]int{false: 0, true: 1}[yes]; n != wantN {
			t.Errorf("yes %v: %d adds, want %d", yes, n, wantN)
		}
	}
}

// A reconnect never asks (ssh.md §4.3.2), so ask adds nothing then.
func TestABatchLoginNeverAsksToAddAKey(t *testing.T) {
	f, tr, ag, _ := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysAsk})
	q := &questions{answer: true}
	tr.Prompts.Ask = q.ask
	f.config.IdentityFiles = []string{privateKeyFile(t, f.dir, "plain", f.userKey, "")}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true", Batch: true}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if len(q.asked) != 0 || len(ag.added()) != 0 {
		t.Errorf("questions %q, adds %d", q.asked, len(ag.added()))
	}
}

func TestAFailedAddWritesOneLineAndTheLoginGoesOn(t *testing.T) {
	f, tr, ag, enc := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysYes})
	ag.fail = errors.New("locked")
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != 0 || strings.Count(r.stderr, "\n") != 2 || !strings.Contains(r.stderr, "mosey: ssh: adding "+enc+" to the agent: ") {
		t.Fatalf("got %+v", r)
	}
}

// ssh adds only a key that signed [ssh: checked black-box]: not one that
// the server refused.
func TestAKeyTheServerRefusedIsNotAdded(t *testing.T) {
	f, tr, ag, _ := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysYes})
	_, stranger := newKey(t)
	f.config.IdentityFiles = []string{privateKeyFile(t, f.dir, "stranger", stranger, ""), privateKeyFile(t, f.dir, "plain", f.userKey, "")}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if adds := ag.added(); len(adds) != 1 || adds[0].Comment != filepath.Join(f.dir, "plain") {
		t.Fatalf("adds %+v", adds)
	}
}

// With no agent, ssh adds nothing and says nothing [ssh: checked
// black-box].
func TestWithNoAgentAddKeysToAgentSaysNothing(t *testing.T) {
	f, tr, _, _ := addFixture(t, sshconfig.AddKeys{Mode: sshconfig.AddKeysYes})
	tr.DialAgent = nil
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 || strings.Contains(r.stderr, "agent") {
		t.Fatalf("got %+v", r)
	}
}
