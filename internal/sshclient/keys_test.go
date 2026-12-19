package sshclient

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// asker is a throwaway passphrase prompt: it gives its answers in order,
// then the last one again, and keeps every buffer it gave and every
// prompt it showed.
type asker struct {
	mu      sync.Mutex
	answers []string
	prompts []string
	given   [][]byte
	// wait, when set, holds each prompt until it closes; asked gets one
	// value as each prompt starts.
	wait  chan struct{}
	asked chan struct{}
}

func (a *asker) passphrase(ctx context.Context, prompt string) ([]byte, error) {
	a.mu.Lock()
	a.prompts = append(a.prompts, prompt)
	n := len(a.prompts)
	a.mu.Unlock()
	if a.asked != nil {
		a.asked <- struct{}{}
	}
	if a.wait != nil {
		select {
		case <-a.wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	answer := a.answers[min(n, len(a.answers))-1]
	b := []byte(answer)
	a.given = append(a.given, b)
	return b, nil
}

func (a *asker) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.prompts)
}

func (a *asker) prompts_() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.prompts)
}

// encryptedFixture is a fixture whose one IdentityFile is the user key,
// encrypted with "right", and a Transport with a and a store of its own.
func encryptedFixture(t *testing.T, a *asker) (*fixture, Transport, string) {
	t.Helper()
	f := newFixture(t)
	enc := privateKeyFile(t, f.dir, "enc", f.userKey, "right")
	f.config.IdentityFiles = []string{enc}
	tr := f.server.transport(t)
	tr.Keys = newKeyStore(nil)
	tr.Prompts = Prompts{Passphrase: a.passphrase}
	return f, tr, enc
}

func TestAnEncryptedKeyIsUnlockedWithThePassphraseAndSigns(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, enc := encryptedFixture(t, a)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if want := []string{"Enter passphrase for key '" + enc + "': "}; !slices.Equal(a.prompts_(), want) {
		t.Errorf("prompts %q, want %q", a.prompts_(), want)
	}
}

// ssh asks only for a key that the server accepts [ssh: checked
// black-box] (ssh.md §4.3.1).
func TestThePassphraseIsAskedOnlyAfterTheServerAcceptsTheKey(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, _ := encryptedFixture(t, a)
	_, stranger := newKey(t)
	f.config.IdentityFiles = []string{privateKeyFile(t, f.dir, "stranger", stranger, "right"), privateKeyFile(t, f.dir, "plain", f.userKey, "")}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if n := a.count(); n != 0 {
		t.Errorf("%d prompts for a key the server refused", n)
	}
}

func TestAWrongPassphraseIsAskedAgainUpToThreeTimes(t *testing.T) {
	a := &asker{answers: []string{"wrong1", "wrong2", "right"}}
	f, tr, _ := encryptedFixture(t, a)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("the third try: %+v", r)
	}
	a = &asker{answers: []string{"wrong"}}
	f, tr, enc := encryptedFixture(t, a)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "Permission denied (publickey)") || !strings.Contains(r.stderr, enc+": 3 wrong passphrases") {
		t.Fatalf("three wrong: %+v", r)
	}
	if n := a.count(); n != 3 {
		t.Errorf("%d prompts, want 3", n)
	}
}

// After a decline, ssh goes on to the next key [ssh: checked black-box]
// (ssh.md §4.3.1): on the same connection, through AuthCallback.
func TestADeclinedKeyGoesOnToTheNextKey(t *testing.T) {
	for _, answers := range [][]string{{""}, {"wrong"}} {
		a := &asker{answers: answers}
		f, tr, enc := encryptedFixture(t, a)
		other, otherKey := newKey(t)
		f.server.authorized = append(f.server.authorized, other.PublicKey())
		f.config.IdentityFiles = []string{enc, privateKeyFile(t, f.dir, "other", otherKey, "")}
		if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
			t.Fatalf("%q: got %+v", answers, r)
		}
		if f.server.dials != 1 {
			t.Errorf("%q: %d connections, want 1", answers, f.server.dials)
		}
	}
}

func TestAKeyUnlockedOnceIsUsedByLaterLoginsWithNoPrompt(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, _ := encryptedFixture(t, a)
	for i := range 3 {
		if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
			t.Fatalf("login %d: %+v", i, r)
		}
	}
	if n := a.count(); n != 1 {
		t.Errorf("%d prompts, want 1", n)
	}
}

// A reconnect never asks (ssh.md §4.3.2), but it uses a key that an
// earlier prompt unlocked.
func TestABatchLoginUsesAnUnlockedKeyAndNeverAsks(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, enc := encryptedFixture(t, a)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true", Batch: true}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, enc+": the agent does not have this key, and this login asks for no passphrase") {
		t.Fatalf("a batch login with no unlocked key: %+v", r)
	}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("the interactive login: %+v", r)
	}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true", Batch: true}, ""); r.status != 0 {
		t.Fatalf("a batch login after the unlock: %+v", r)
	}
	if n := a.count(); n != 1 {
		t.Errorf("%d prompts, want 1", n)
	}
}

func TestBatchModeYesNeverAsks(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, _ := encryptedFixture(t, a)
	f.config.BatchMode = true
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed {
		t.Fatalf("got %+v", r)
	}
	if n := a.count(); n != 0 {
		t.Errorf("%d prompts with BatchMode yes", n)
	}
}

func TestADeclinedKeyIsNotAskedAgainByTheNextLogin(t *testing.T) {
	for _, answers := range [][]string{{""}, {"wrong"}} {
		a := &asker{answers: answers}
		f, tr, enc := encryptedFixture(t, a)
		want := map[string]string{"": "no passphrase was given", "wrong": "3 wrong passphrases"}[answers[0]]
		for i := range 2 {
			if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed || !strings.Contains(r.stderr, enc+": "+want) {
				t.Fatalf("%q, login %d: %+v", answers, i, r)
			}
		}
		if n, max := a.count(), map[string]int{"": 1, "wrong": 3}[answers[0]]; n != max {
			t.Errorf("%q: %d prompts, want %d", answers, n, max)
		}
	}
}

// The second login waits for the first one's prompt, and then uses the
// key it unlocked.
func TestTwoLoginsAtOnceAskOnce(t *testing.T) {
	a := &asker{answers: []string{"right"}, wait: make(chan struct{}), asked: make(chan struct{}, 4)}
	f, tr, _ := encryptedFixture(t, a)
	offered := make(chan struct{}, 8)
	f.server.onKey = func(ssh.PublicKey) { offered <- struct{}{} }
	results := make(chan result, 2)
	go func() { results <- run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "") }()
	<-a.asked
	<-offered
	go func() { results <- run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "") }()
	<-offered // the second login's key is accepted: it is on its way to Sign
	close(a.wait)
	for range 2 {
		if r := <-results; r.status != 0 {
			t.Fatalf("got %+v", r)
		}
	}
	if n := a.count(); n != 1 {
		t.Errorf("%d prompts, want 1", n)
	}
}

func TestAKeyTheAgentHasIsNotAsked(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, _ := encryptedFixture(t, a)
	tr.DialAgent = keyringAgent(t, f.userKey)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if n := a.count(); n != 0 {
		t.Errorf("%d prompts for a key the agent has", n)
	}
}

// A hand-up's login signs only through the agent (jump.md §14.2), so it
// never asks for a key file.
func TestAHandUpLoginNeverAsks(t *testing.T) {
	dir := t.TempDir()
	_, key := newKey(t)
	file := privateKeyFile(t, dir, "enc", key, "right")
	out, notes := signers([]string{file}, true, nil, pubkeyAlgorithms, true, func(identity) (ssh.Signer, string) {
		t.Fatal("a hand-up login asked for a key file")
		return nil, ""
	})
	if len(out) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "signs only with the agent") {
		t.Errorf("signers %v, notes %q", out, notes)
	}
}

func TestThePassphraseBufferIsZeroedAfterTheParse(t *testing.T) {
	a := &asker{answers: []string{"wrong", "right"}}
	f, tr, _ := encryptedFixture(t, a)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	if len(a.given) != 2 {
		t.Fatalf("%d passphrases given", len(a.given))
	}
	for i, b := range a.given {
		if strings.Trim(string(b), "\x00") != "" {
			t.Errorf("passphrase %d is still %q", i, b)
		}
	}
}

// The process is kept out of core dumps before the first prompt
// (threat-model.md §4.17), once.
func TestTheProcessIsMadeNotDumpableBeforeTheFirstPrompt(t *testing.T) {
	a := &asker{answers: []string{"right"}}
	f, tr, _ := encryptedFixture(t, a)
	calls := 0
	tr.Keys = newKeyStore(func() error {
		if a.count() != 0 {
			t.Error("a prompt came before the call")
		}
		calls++
		return nil
	})
	for range 2 {
		run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	}
	if calls != 1 {
		t.Errorf("%d calls, want 1", calls)
	}
	tr.Keys = newKeyStore(func() error { return errors.New("no prctl") })
	a2 := &asker{answers: []string{"right"}}
	tr.Prompts = Prompts{Passphrase: a2.passphrase}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed || a2.count() != 0 {
		t.Errorf("a failed call still asked: %+v, %d prompts", r, a2.count())
	}
}

// A key file whose public part is not its private part signs nothing.
func TestAnUnlockedKeyMustMatchItsPublicKey(t *testing.T) {
	_, key := newKey(t)
	other, _ := newKey(t)
	if _, err := newUnlocked(key, other.PublicKey()); err == nil {
		t.Fatal("a key that does not match its public key was taken")
	}
	if _, err := newUnlocked(&key, ed25519SignerKey(t, key)); err != nil {
		t.Fatal(err)
	}
}

func ed25519SignerKey(t *testing.T, k ed25519.PrivateKey) ssh.PublicKey {
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s.PublicKey()
}
