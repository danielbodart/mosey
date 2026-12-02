//go:build unix && !android

package sshclient

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// realSSHD is a throwaway, unprivileged OpenSSH server, run as `sshd -i`
// for each connection through a ProxyCommand: no port, no wait for a
// listener, and never the system sshd. Its host keys, the user key and
// the agent are the test's own, all under t.TempDir() (CLAUDE.md), as
// internal/e2e's harness has them.
type realSSHD struct {
	dir      string
	hostEd   string // the host keys' public lines
	hostRSA  string
	userKey  string // the user's private key file
	userName string
	config   string // the sshd_config
}

func startRealSSHD(t *testing.T, allowAgent bool) *realSSHD {
	t.Helper()
	bin, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("no sshd")
	}
	if bin, err = filepath.EvalSymlinks(bin); err != nil { // sshd wants an absolute path
		t.Skip(err)
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	s := &realSSHD{dir: t.TempDir(), userName: me.Username}
	for _, k := range []struct{ name, kind string }{{"host_ed", "ed25519"}, {"host_rsa", "rsa"}, {"user", "ed25519"}} {
		args := []string{"-q", "-t", k.kind, "-N", "", "-C", "mosey-test", "-f", filepath.Join(s.dir, k.name)}
		if k.kind == "rsa" {
			args = append(args, "-b", "2048")
		}
		if out, err := exec.Command("ssh-keygen", args...).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v %s", err, out)
		}
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	s.hostEd, s.hostRSA, s.userKey = read("host_ed.pub"), read("host_rsa.pub"), filepath.Join(s.dir, "user")
	allow := "no"
	if allowAgent {
		allow = "yes"
	}
	// The Ed25519 key comes first, so it is the key sshd prefers.
	s.config = writeFile(t, s.dir, "sshd_config", fmt.Sprintf(`HostKey %[1]s/host_ed
HostKey %[1]s/host_rsa
PidFile none
AuthorizedKeysFile %[1]s/user.pub
PasswordAuthentication no
KbdInteractiveAuthentication no
StrictModes no
UsePAM no
AllowAgentForwarding %[2]s
AllowTcpForwarding no
X11Forwarding no
SetEnv HOME=%[3]s
`, s.dir, allow, t.TempDir()))
	if out, err := exec.Command(bin, "-t", "-f", s.config).CombinedOutput(); err != nil {
		t.Skipf("this sshd will not take a throwaway config: %v %s", err, out)
	}
	s.config = bin + " -i -f " + s.config + " -E " + filepath.Join(s.dir, "sshd.log")
	return s
}

// noAuditSession is what macOS's sshd logs when it cannot start a BSM
// audit session for the user after login. setaudit_addr(2) needs root,
// so an unprivileged sshd closes the connection there, before it opens
// a session. OpenSSH's own ssh fails the same way against it [M:
// dan-mac, macOS 15.7, 2026-12-02]. A test sshd cannot run that far.
const noAuditSession = "Could not create new audit session"

// run runs req on this sshd. It skips the test when the sshd log shows
// that the sshd itself could not open a session as this user. Any other
// failure is the test's to judge.
func (s *realSSHD) run(t *testing.T, tr Transport, c bootstrap.Config, req bootstrap.ExecRequest, stdin string) result {
	t.Helper()
	r := run(t, tr, c, req, stdin)
	if log, err := os.ReadFile(filepath.Join(s.dir, "sshd.log")); err == nil && strings.Contains(string(log), noAuditSession) {
		t.Skipf("this sshd cannot open a session unless it runs as root (macOS BSM audit): %q", noAuditSession)
	}
	return r
}

// resolve writes a client config for host "box" with known as its
// known_hosts, and resolves it as the client does: with -F, so neither
// ~/.ssh/config nor /etc/ssh/ssh_config is read (ssh.md §9).
func (s *realSSHD) resolve(t *testing.T, known string, extra string) (Transport, bootstrap.Config) {
	t.Helper()
	knownFile := writeFile(t, t.TempDir(), "known_hosts", known)
	cfg := writeFile(t, t.TempDir(), "ssh_config", fmt.Sprintf(`Host box
  HostName mosey-test
  User %s
  IdentityFile %s
  IdentitiesOnly yes
  UserKnownHostsFile %s
  GlobalKnownHostsFile none
  StrictHostKeyChecking yes
  ProxyCommand %s
%s`, s.userName, s.userKey, knownFile, s.config, extra))
	env, _ := testEnv(t)
	tr := Transport{Env: env}
	c, err := tr.Resolve(context.Background(), "box", bootstrap.SSHOptions{Args: []string{"-F", cfg}})
	if err != nil {
		t.Fatal(err)
	}
	return tr, c
}

// mosey's own SSH runs the bootstrap's kind of command on a real sshd:
// the user's config, the pinned key, the key file, stdin to EOF, and the
// exit status (plan §5, ssh.md §9).
func TestMoseysOwnSSHRunsACommandOnARealSSHD(t *testing.T) {
	s := startRealSSHD(t, false)
	tr, c := s.resolve(t, "mosey-test "+s.hostEd, "")
	r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo hi; cat; echo err >&2; exit 7'"}, "from stdin\n")
	if r.stdout != "hi\nfrom stdin\n" || r.stderr != "err\n" || r.status != 7 {
		t.Fatalf("got %+v", r)
	}
}

// A real sshd prefers its Ed25519 key. With only its RSA key in
// known_hosts the connection still works (plan §5, ssh.md §5.2).
func TestARealSSHDKnownOnlyByItsRSAKeyConnects(t *testing.T) {
	s := startRealSSHD(t, false)
	tr, c := s.resolve(t, "mosey-test "+s.hostRSA, "")
	if r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'exit 0'"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
}

// A real sshd whose key is not the listed one is refused with 255 and
// no prompt (ssh.md §5.3).
func TestARealSSHDWithAnotherKeyIsRefused(t *testing.T) {
	s := startRealSSHD(t, false)
	other, _ := newKey(t)
	tr, c := s.resolve(t, "mosey-test "+authorizedLine(other.PublicKey()), "")
	r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo ran'"}, "")
	if r.status != StatusFailed || r.stdout != "" || !strings.Contains(r.stderr, "the host key of box (") {
		t.Fatalf("got %+v", r)
	}
}

// Even where sshd allows agent forwarding and the config asks for it,
// mosey's own SSH forwards no agent until there is a session-bind (D25,
// ssh.md §6.3): the far side has no SSH_AUTH_SOCK. The throwaway agent
// still signs the login.
func TestMoseysOwnSSHForwardsNoAgentToARealSSHD(t *testing.T) {
	s := startRealSSHD(t, true)
	tr, c := s.resolve(t, "mosey-test "+s.hostEd, "  ForwardAgent yes\n")
	pem, err := os.ReadFile(s.userKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.ParseRawPrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	// Only the agent signs: the config names the public key.
	c["identityfile"] = []string{s.userKey + ".pub"}
	tr.DialAgent = keyringAgent(t, *key.(*ed25519.PrivateKey))
	fa, _ := bootstrap.AgentSocket(c, func(string) string { return "/throwaway" })
	r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: `exec /bin/sh -c 'echo "sock=${SSH_AUTH_SOCK:-none}"'`, ForwardAgent: fa != ""}, "")
	if r.status != 0 || r.stdout != "sock=none\n" || r.stderr != agentOffLine {
		t.Fatalf("got %+v", r)
	}
}
