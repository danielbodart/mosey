package sshclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// testEnv is an sshconfig.Env with home in a temp directory and no
// system file, so no test reads ~/.ssh or /etc/ssh (ssh.md §9).
func testEnv(t *testing.T) (sshconfig.Env, string) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	return sshconfig.Env{Home: home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}, home
}

// policySignatures is nix-config's HostKeyAlgorithms and
// PubkeyAcceptedAlgorithms list (features/ssh/_policy.nix, with mldsa).
const policySignatures = "ssh-mldsa44-ed25519,ssh-mldsa44-ed25519-cert,ssh-ed25519,ssh-ed25519-cert-v01@openssh.com," +
	"sk-ssh-ed25519@openssh.com,sk-ssh-ed25519-cert-v01@openssh.com,ecdsa-sha2-nistp384,ecdsa-sha2-nistp384-cert-v01@openssh.com," +
	"ecdsa-sha2-nistp256,ecdsa-sha2-nistp256-cert-v01@openssh.com,sk-ecdsa-sha2-nistp256@openssh.com,sk-ecdsa-sha2-nistp256-cert-v01@openssh.com"

// Resolve gives the typed config as it is, and the lists that the key
// exchange and the authentication use come from it (ssh.md §2.4, §3.9).
func TestResolveGivesTheConfigAndItsAlgorithmLists(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", `Host dan-desktop
  HostName %h.LAN
  User dan
  IdentityFile ~/.ssh/a.pub
  IdentityFile ~/.ssh/b
  IdentitiesOnly yes
  ConnectTimeout 3
  StrictHostKeyChecking yes
  UserKnownHostsFile ~/.ssh/k1 ~/.ssh/k2
  GlobalKnownHostsFile none
  ProxyCommand wake %h %p
  Ciphers ^chacha20-poly1305@openssh.com
  MACs -hmac-sha2-256*
  HostKeyAlgorithms `+policySignatures+`
  PubkeyAcceptedAlgorithms -sk-*,*-cert*,rsa-*
`)
	c, err := Transport{Env: env}.Resolve(context.Background(), "dan-desktop", bootstrap.SSHOptions{Agent: 'A'})
	if err != nil {
		t.Fatal(err)
	}
	s := home + "/.ssh/"
	want := sshconfig.Resolved{
		Host:                     "dan-desktop",
		HostName:                 "dan-desktop.lan",
		Port:                     22,
		User:                     "dan",
		ForwardAgent:             true,
		IdentityFiles:            []string{s + "a.pub", s + "b"},
		IdentitiesOnly:           true,
		ConnectTimeout:           3 * time.Second,
		StrictHostKeyChecking:    "true",
		UserKnownHosts:           []string{s + "k1", s + "k2"},
		ProxyCommand:             "wake dan-desktop.lan 22",
		Ciphers:                  "^chacha20-poly1305@openssh.com",
		MACs:                     "-hmac-sha2-256*",
		HostKeyAlgorithms:        policySignatures,
		PubkeyAcceptedAlgorithms: "-sk-*,*-cert*,rsa-*",
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got  %+v\nwant %+v", c, want)
	}
	// With no IdentityAgent, AgentSocket gives SSH_AUTH_SOCK's agent.
	if p, ok := bootstrap.AgentSocket(c, userenv.Agent{Socket: "/agent"}, userenv.Environ{}); !ok || p != "/agent" {
		t.Fatalf("AgentSocket = %q %v", p, ok)
	}
	got, err := algorithmsOf(c)
	if err != nil {
		t.Fatal(err)
	}
	wantA := algorithms{
		kex:     []string{"mlkem768x25519-sha256"},
		ciphers: []string{"chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"},
		macs:    []string{"hmac-sha2-512-etm@openssh.com"},
		hostKey: strings.Split("ssh-mldsa44-ed25519,ssh-ed25519,sk-ssh-ed25519@openssh.com,ecdsa-sha2-nistp384,ecdsa-sha2-nistp256,sk-ecdsa-sha2-nistp256@openssh.com", ","),
		pubkey:  strings.Split("ssh-mldsa44-ed25519,ssh-ed25519,ecdsa-sha2-nistp256,ecdsa-sha2-nistp384,ecdsa-sha2-nistp521", ","),
	}
	if !reflect.DeepEqual(got, wantA) {
		t.Fatalf("algorithms %+v\nwant       %+v", got, wantA)
	}
}

// A directive outside the subset is a ResolveError that names it, as a
// typo in ~/.ssh/config is with ssh -G (ssh.md §3.5).
func TestResolveRefusesADirectiveOutsideTheSubset(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", "Host h\n  CertificateFile j\n")
	_, err := Transport{Env: env}.Resolve(context.Background(), "h", bootstrap.SSHOptions{})
	var re *bootstrap.ResolveError
	if !errors.As(err, &re) || !strings.Contains(string(re.Stderr), "CertificateFile") {
		t.Fatalf("Resolve = %v", err)
	}
}

// sshconfig reads ProxyJump, but until the connection through a jump
// host lands, a host with one is refused, never reached straight.
func TestAHostWithAJumpHostIsRefusedUntilJumpsAreSupported(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", "Host h\n  ProxyJump j\n")
	_, err := Transport{Env: env}.Resolve(context.Background(), "h", bootstrap.SSHOptions{})
	var re *bootstrap.ResolveError
	if !errors.As(err, &re) || string(re.Stderr) != "mosey: h: mosey's own SSH does not support ProxyJump yet\n" {
		t.Fatalf("Resolve = %v", err)
	}
	if _, err := (Transport{Env: env}).Resolve(context.Background(), "other", bootstrap.SSHOptions{}); err != nil {
		t.Fatalf("a host with no jump host: %v", err)
	}
}

// KexAlgorithms, Ciphers and MACs in the system file narrow mosey's own
// lists. A value that leaves no algorithm refuses the host, and names it
// (ssh.md §3.9).
func TestAnAlgorithmListThatLeavesNothingRefusesTheHost(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", `Host old
  KexAlgorithms curve25519-sha256,diffie-hellman-group14-sha256
Host new
  KexAlgorithms sntrup761x25519-sha512,mlkem768x25519-sha256,curve25519-sha256
Host nomac
  MACs -hmac-sha2-*
`)
	tr := Transport{Env: env}
	_, err := tr.Resolve(context.Background(), "old", bootstrap.SSHOptions{})
	var re *bootstrap.ResolveError
	want := "mosey: KexAlgorithms curve25519-sha256,diffie-hellman-group14-sha256 for old leaves no algorithm that mosey's own SSH accepts (mlkem768x25519-sha256)\n"
	if !errors.As(err, &re) || string(re.Stderr) != want {
		t.Fatalf("Resolve = %v", err)
	}
	if _, err := tr.Resolve(context.Background(), "nomac", bootstrap.SSHOptions{}); !errors.As(err, &re) || !strings.Contains(string(re.Stderr), "MACs -hmac-sha2-* for nomac leaves no algorithm") {
		t.Fatalf("Resolve = %v", err)
	}
	c, err := tr.Resolve(context.Background(), "new", bootstrap.SSHOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if a, err := algorithmsOf(c); err != nil || !slices.Equal(a.kex, []string{"mlkem768x25519-sha256"}) {
		t.Fatalf("algorithms = %+v %v", a, err)
	}
}

// A HostKeyAlgorithms or PubkeyAcceptedAlgorithms list that leaves no
// algorithm refuses the host, as KexAlgorithms does (ssh.md §3.9).
func TestAKeyListThatLeavesNothingRefusesTheHost(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", `Host rsa
  HostKeyAlgorithms ssh-rsa,rsa-sha2-512
Host certs
  PubkeyAcceptedAlgorithms ssh-ed25519-cert-v01@openssh.com,ssh-rsa
`)
	tr := Transport{Env: env}
	var re *bootstrap.ResolveError
	if _, err := tr.Resolve(context.Background(), "rsa", bootstrap.SSHOptions{}); !errors.As(err, &re) || !strings.HasPrefix(string(re.Stderr), "mosey: HostKeyAlgorithms ssh-rsa,rsa-sha2-512 for rsa leaves no algorithm that mosey's own SSH accepts (ssh-mldsa44-ed25519,") {
		t.Fatalf("Resolve = %v", err)
	}
	if _, err := tr.Resolve(context.Background(), "certs", bootstrap.SSHOptions{}); errors.As(err, &re) {
		t.Fatalf("a certificate name is one that mosey's own SSH accepts: %s", re.Stderr)
	}
}

// The lists reach the key exchange: a Ciphers list of chacha20 alone is
// the cipher the server sees (ssh.md §3.9, §4.2).
func TestTheConfiguredCipherIsTheOneNegotiated(t *testing.T) {
	f := newFixture(t)
	f.config.Ciphers = ssh.CipherChaCha20Poly1305
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.algos.Read.Cipher != ssh.CipherChaCha20Poly1305 {
		t.Fatalf("negotiated %+v", f.server.algos)
	}
}

// Exec refuses a config that it cannot dial with, or whose lists leave
// no algorithm, with ssh's status for its own failure (ssh.md §4.5). A
// config from Resolve is never one, but a test may build one by hand.
func TestExecRefusesAConfigItCannotUse(t *testing.T) {
	ok := sshconfig.Resolved{HostName: "h", User: "u", Port: 22}
	with := func(change func(*sshconfig.Resolved)) sshconfig.Resolved {
		c := ok
		change(&c)
		return c
	}
	for _, c := range []sshconfig.Resolved{
		{},
		with(func(c *sshconfig.Resolved) { c.Port = 0 }),
		with(func(c *sshconfig.Resolved) { c.Port = 65536 }),
		with(func(c *sshconfig.Resolved) { c.User = "" }),
		with(func(c *sshconfig.Resolved) { c.KexAlgorithms = "curve25519-sha256" }),
		with(func(c *sshconfig.Resolved) { c.MACs = "hmac-sha1" }),
		with(func(c *sshconfig.Resolved) { c.HostKeyAlgorithms = "ssh-rsa" }),
		with(func(c *sshconfig.Resolved) { c.PubkeyAcceptedAlgorithms = "ssh-rsa" }),
	} {
		if r := run(t, Transport{}, c, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed || !strings.HasPrefix(r.stderr, "mosey: ssh: ") {
			t.Errorf("%+v: %+v", c, r)
		}
	}
}
