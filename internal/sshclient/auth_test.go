package sshclient

import (
	"crypto/rand"
	"crypto/rsa"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// An IdentityFile that is a public key is used through the agent, as
// Dan's config names .pub files (ssh.md §4.3).
func TestAPublicKeyIdentityFileSignsThroughTheAgent(t *testing.T) {
	f := newFixture(t)
	f.config["identityfile"] = []string{writeFile(t, f.dir, "id.pub", authorizedLine(f.user.PublicKey()))}
	tr := f.server.transport(t)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed || !strings.Contains(r.stderr, "Permission denied (publickey)") || !strings.Contains(r.stderr, "the agent does not have this key") {
		t.Fatalf("with no agent: %+v", r)
	}
	tr.DialAgent = keyringAgent(t, f.userKey)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("with the agent: %+v", r)
	}
}

// With IdentitiesOnly yes, a key the agent has but no IdentityFile names
// is not offered; with no, the agent's keys come first (ssh.md §4.3).
func TestIdentitiesOnlyDecidesWhetherTheAgentsOtherKeysAreOffered(t *testing.T) {
	f := newFixture(t)
	_, other := newKey(t)
	f.config["identityfile"] = []string{privateKeyFile(t, f.dir, "other", other, "")}
	tr := f.server.transport(t)
	tr.DialAgent = keyringAgent(t, f.userKey)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed {
		t.Fatalf("IdentitiesOnly yes offered the agent's key: %+v", r)
	}
	f.config["identitiesonly"] = []string{"no"}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("IdentitiesOnly no: %+v", r)
	}
}

// An encrypted key is used only through the agent: there is no
// passphrase prompt (ssh.md §4.3, §10 question 5).
func TestAnEncryptedKeyIsUsedOnlyThroughTheAgent(t *testing.T) {
	f := newFixture(t)
	f.config["identityfile"] = []string{privateKeyFile(t, f.dir, "enc", f.userKey, "secret")}
	tr := f.server.transport(t)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "enc: the agent does not have this key") {
		t.Fatalf("with no agent: %+v", r)
	}
	tr.DialAgent = keyringAgent(t, f.userKey)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("with the agent: %+v", r)
	}
}

// A file that does not exist is skipped, as ssh skips it; a later file
// still signs.
func TestAMissingIdentityFileIsSkipped(t *testing.T) {
	f := newFixture(t)
	f.config["identityfile"] = append([]string{f.dir + "/absent"}, f.config["identityfile"]...)
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestAnIdentityFileOverTheBoundIsNotRead(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "big", strings.Repeat("x", maxIdentityFile+1))
	if _, ok, note := readIdentity(p); ok || !strings.Contains(note, "over 64 KiB") {
		t.Fatalf("ok %v, note %q", ok, note)
	}
}

// An ssh-mldsa44-ed25519 user key logs in from an IdentityFile and
// through the agent (ssh.md §4.3).
func TestAPostQuantumUserKeyLogsIn(t *testing.T) {
	f := newFixture(t)
	pq, priv := newCompositeKey(t)
	f.server.authorized = []ssh.PublicKey{pq.PublicKey()}
	tr := f.server.transport(t)
	f.config["identityfile"] = []string{privateKeyFile(t, f.dir, "id_pq", priv, "")}
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("from the file: %+v", r)
	}
	f.config["identityfile"] = []string{writeFile(t, f.dir, "id_pq.pub", authorizedLine(pq.PublicKey()))}
	tr.DialAgent = keyringAgent(t, priv)
	if r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("through the agent: %+v", r)
	}
}

// An RSA key signs with the SHA-2 algorithms of PubkeyAcceptedAlgorithms,
// in the order of the list, and never with ssh-rsa; a key with no
// algorithm in the list gives no signer (ssh.md §4.3).
func TestPubkeyAcceptedAlgorithmsSetsTheSignatureAlgorithms(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		accepted []string
		want     []string // nil: no signer
	}{
		{pubkeyAlgorithms, []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}},
		{[]string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoED25519, ssh.KeyAlgoRSASHA512}, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}},
		{[]string{ssh.CertAlgoRSASHA512v01, ssh.KeyAlgoRSASHA256}, []string{ssh.KeyAlgoRSASHA256}},
		{[]string{ssh.KeyAlgoED25519, ssh.KeyAlgoRSA}, nil},
	} {
		got, note := withAlgorithms(signer, c.accepted)
		if c.want == nil {
			if got != nil || !strings.Contains(note, "not in PubkeyAcceptedAlgorithms") {
				t.Errorf("%q: got %v %q", c.accepted, got, note)
			}
			continue
		}
		ms, ok := got.(ssh.MultiAlgorithmSigner)
		if !ok || !slices.Equal(ms.Algorithms(), c.want) {
			t.Errorf("%q: got %v %q, want %q", c.accepted, got, note, c.want)
		}
	}
	ed, _ := newKey(t)
	if got, note := withAlgorithms(ed, []string{ssh.KeyAlgoECDSA256}); got != nil || note == "" {
		t.Errorf("an Ed25519 key with no ssh-ed25519 in the list: %v %q", got, note)
	}
	if got, _ := withAlgorithms(ed, pubkeyAlgorithms); got != ed {
		t.Errorf("an Ed25519 key was changed: %v", got)
	}
}
