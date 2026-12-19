//go:build unix && !android

package sshclient

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/testkit/sshdtest"
	"github.com/danielbodart/mosey/internal/userenv"
)

// realSSHD is a throwaway, unprivileged OpenSSH server, run as `sshd -i`
// for each connection through a ProxyCommand: no port, no wait for a
// listener, and never the system sshd. Its host keys, the user key and
// the agent are the test's own, all under t.TempDir() (AGENTS.md), as
// internal/e2e's harness has them. The far side's whole environment is
// the test's (sshdtest), so the host's own profile cannot put its agent
// or PATH into the session.
type realSSHD struct {
	dir     string
	hostEd  string // the host keys' public lines
	hostRSA string
	// hostPQ and userPQ are the ssh-mldsa44-ed25519 host key's public
	// line and the user's ssh-mldsa44-ed25519 private key file. They are
	// empty when this ssh-keygen cannot make one (before OpenSSH 10.6).
	hostPQ   string
	userPQ   string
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
	hostKeys := "HostKey " + s.dir + "/host_ed\nHostKey " + s.dir + "/host_rsa\n"
	authorized := s.dir + "/user.pub"
	pq := true
	for _, name := range []string{"host_pq", "user_pq"} {
		args := []string{"-q", "-t", "mldsa44-ed25519", "-N", "", "-C", "mosey-test", "-f", filepath.Join(s.dir, name)}
		if exec.Command("ssh-keygen", args...).Run() != nil {
			pq = false
		}
	}
	if pq {
		s.hostPQ, s.userPQ = read("host_pq.pub"), filepath.Join(s.dir, "user_pq")
		hostKeys += "HostKey " + s.dir + "/host_pq\n"
		authorized += " " + s.dir + "/user_pq.pub"
	}
	allow := "no"
	if allowAgent {
		allow = "yes"
	}
	// The Ed25519 key comes first, so it is the key sshd prefers.
	s.config = writeFile(t, s.dir, "sshd_config", fmt.Sprintf(`%[5]sPidFile none
AuthorizedKeysFile %[6]s
PasswordAuthentication no
KbdInteractiveAuthentication no
StrictModes no
UsePAM no
AllowAgentForwarding %[2]s
AllowTcpForwarding no
X11Forwarding no
SetEnv HOME=%[3]s %[4]s
`, s.dir, allow, t.TempDir(), strings.Join(sshdtest.Environment(t), " "), hostKeys, authorized))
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
func (s *realSSHD) run(t *testing.T, tr Transport, c sshconfig.Resolved, req bootstrap.ExecRequest, stdin string) result {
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
func (s *realSSHD) resolve(t *testing.T, known string, extra string) (Transport, sshconfig.Resolved) {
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

// A real sshd that known_hosts lists only by its RSA key is refused
// before the dial: mosey's own SSH takes no ssh-rsa host key (ssh.md
// §5.2).
func TestARealSSHDKnownOnlyByItsRSAKeyIsRefused(t *testing.T) {
	s := startRealSSHD(t, false)
	tr, c := s.resolve(t, "mosey-test "+s.hostRSA, "")
	r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo ran'"}, "")
	if r.status != StatusFailed || r.stdout != "" || !strings.Contains(r.stderr, "no usable host key for box: known_hosts lists only ssh-rsa") {
		t.Fatalf("got %+v", r)
	}
}

// skipIfNoPQ skips a test that needs ssh-mldsa44-ed25519 keys when this
// OpenSSH cannot make them.
func (s *realSSHD) skipIfNoPQ(t *testing.T) {
	t.Helper()
	if s.hostPQ == "" {
		t.Skip("this ssh-keygen cannot make an ssh-mldsa44-ed25519 key (OpenSSH 10.6 or later can)")
	}
}

// A real OpenSSH sshd with an ssh-mldsa44-ed25519 host key connects when
// known_hosts lists only that key, and the user logs in with an
// ssh-mldsa44-ed25519 key from an OpenSSH key file (ssh.md §4.3, §5.2).
// This is interop with OpenSSH, not only with x/crypto.
func TestARealSSHDWithAPostQuantumHostKeyAndUserKeyConnects(t *testing.T) {
	s := startRealSSHD(t, false)
	s.skipIfNoPQ(t)
	tr, c := s.resolve(t, "mosey-test "+s.hostPQ, "")
	c.IdentityFiles = []string{s.userPQ}
	r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo hi'"}, "")
	if r.status != 0 || r.stdout != "hi\n" {
		t.Fatalf("got %+v", r)
	}
	log, err := os.ReadFile(filepath.Join(s.dir, "sshd.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "Accepted publickey for "+s.userName) || !strings.Contains(string(log), "ssh2: MLDSA44-ED25519 ") {
		t.Errorf("the sshd did not log an ssh-mldsa44-ed25519 login:\n%s", log)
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

// agentRun is a run that asks for the agent, with a throwaway recording
// agent that alone holds the user key: the config names only the public
// key (ssh.md §4.3).
func (s *realSSHD) agentRun(t *testing.T, remote string) (result, *Cmd, *bindLog) {
	t.Helper()
	return s.agentRunWith(t, s.hostEd, s.userKey, remote)
}

// agentRunWith is agentRun with host as the known_hosts key and userKey
// as the key file that only the agent holds.
func (s *realSSHD) agentRunWith(t *testing.T, host, userKey, remote string) (result, *Cmd, *bindLog) {
	t.Helper()
	tr, c := s.resolve(t, "mosey-test "+host, "  ForwardAgent yes\n")
	pem, err := os.ReadFile(userKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.ParseRawPrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	c.IdentityFiles = []string{userKey + ".pub"}
	if k, ok := key.(*ed25519.PrivateKey); ok {
		key = *k
	}
	var log *bindLog
	tr.DialAgent, log = recordingAgent(t, key)
	if _, on := bootstrap.AgentSocket(c, userenv.Agent{Socket: "/throwaway"}, userenv.Environ{}); !on {
		t.Fatal("the config does not forward the agent")
	}
	cmd := tr.Exec(context.Background(), c, bootstrap.ExecRequest{Remote: remote, ForwardAgent: true}).(*Cmd)
	var out, errb syncBuffer
	cmd.SetStdio(strings.NewReader(""), &out, &errb)
	err = cmd.Run()
	s.skipIfNoSession(t)
	return result{out.String(), errb.String(), bootstrap.ExitStatus(err)}, cmd, log
}

// skipIfNoSession skips the test when the sshd log shows that the sshd
// could not open a session as this user (noAuditSession).
func (s *realSSHD) skipIfNoSession(t *testing.T) {
	t.Helper()
	if log, err := os.ReadFile(filepath.Join(s.dir, "sshd.log")); err == nil && strings.Contains(string(log), noAuditSession) {
		t.Skipf("this sshd cannot open a session unless it runs as root (macOS BSM audit): %q", noAuditSession)
	}
}

// With a real sshd, mosey's own SSH makes the bind that ssh makes (D25,
// ssh.md §6.3). The agent that signs the login gets a session-bind with
// is_forwarding 0, the sshd's host key, the session identifier, and the
// sshd's signature over it. SessionBind gives the same bind with
// is_forwarding 1. The far side has an SSH_AUTH_SOCK, but ssh-add there
// gets no answer: the client refuses the agent channel on the
// bootstrap's connection, so it never reaches the user's agent
// (ssh.md §6.4).
func TestMoseysOwnSSHBindsTheAgentToARealSSHD(t *testing.T) {
	sshAdd, err := exec.LookPath("ssh-add")
	if err != nil {
		t.Skip("no ssh-add")
	}
	s := startRealSSHD(t, true)
	r, cmd, log := s.agentRun(t, fmt.Sprintf(`exec /bin/sh -c 'test -S "$SSH_AUTH_SOCK" && echo sock; %s -l 2>/dev/null; echo "status=$?"'`, sshAdd))
	if r.status != 0 || !strings.HasPrefix(r.stdout, "sock\nstatus=") || r.stdout == "sock\nstatus=0\n" {
		t.Fatalf("got %+v", r)
	}
	bind, err := cmd.SessionBind()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.hostEd))
	if err != nil {
		t.Fatal(err)
	}
	if string(bind.HostKey.Marshal()) != string(host.Marshal()) {
		t.Errorf("the bind's host key is %s, not the sshd's", ssh.FingerprintSHA256(bind.HostKey))
	}
	binds := log.all()
	if len(binds) != 1 {
		t.Fatalf("the agent got %d binds", len(binds))
	}
	want := agent.BindContents(host.Marshal(), bind.SessionID, bindSignature(t, bind), false)
	if string(binds[0]) != string(want) {
		t.Errorf("the agent's bind is not the connection's, with is_forwarding 0")
	}
}

// A real sshd with AllowAgentForwarding no refuses the agent request.
// Then the agent is off, as with ssh -A (ssh.md §6.4): the far side has
// no SSH_AUTH_SOCK, and SessionBind says why. The login was still bound.
func TestARealSSHDThatRefusesTheAgentGivesNoBind(t *testing.T) {
	s := startRealSSHD(t, false)
	r, cmd, log := s.agentRun(t, `exec /bin/sh -c 'echo "sock=${SSH_AUTH_SOCK:-none}"'`)
	if r.status != 0 || r.stdout != "sock=none\n" || r.stderr != "" {
		t.Fatalf("got %+v", r)
	}
	if _, err := cmd.SessionBind(); !errors.Is(err, ErrAgentRefused) {
		t.Errorf("SessionBind = %v", err)
	}
	if n := len(log.all()); n != 1 {
		t.Errorf("the agent got %d binds for the login", n)
	}
}

// With a real sshd's ssh-mldsa44-ed25519 host key, an ssh-mldsa44-ed25519
// user key signs through the agent, and the bind carries the composite
// host key and its signature (D25, ssh.md §6.3).
func TestAPostQuantumHostKeyBindsTheAgentToARealSSHD(t *testing.T) {
	s := startRealSSHD(t, true)
	s.skipIfNoPQ(t)
	r, cmd, log := s.agentRunWith(t, s.hostPQ, s.userPQ, "exec /bin/sh -c 'exit 0'")
	if r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	bind, err := cmd.SessionBind()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.hostPQ))
	if err != nil {
		t.Fatal(err)
	}
	if bind.HostKey.Type() != ssh.KeyAlgoMLDSA44Ed25519 || string(bind.HostKey.Marshal()) != string(host.Marshal()) {
		t.Errorf("the bind's host key is %s %s, not the sshd's", bind.HostKey.Type(), ssh.FingerprintSHA256(bind.HostKey))
	}
	binds := log.all()
	if len(binds) != 1 || string(binds[0]) != string(agent.BindContents(host.Marshal(), bind.SessionID, bindSignature(t, bind), false)) {
		t.Errorf("the agent got %d binds, or not the connection's", len(binds))
	}
}

// debugLog makes this sshd log at DEBUG1, so a test can read the host key
// algorithm and the user key that it saw.
func (s *realSSHD) debugLog(t *testing.T) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(s.dir, "sshd_config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("LogLevel DEBUG1\n"); err != nil {
		t.Fatal(err)
	}
}

// log is this sshd's log so far.
func (s *realSSHD) log(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, "sshd.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// otherKeyLine is a known_hosts key line of a new key of the same type
// as line: a pin that the sshd's key does not match.
func otherKeyLine(t *testing.T, line string) string {
	t.Helper()
	if strings.HasPrefix(line, ssh.KeyAlgoMLDSA44Ed25519+" ") {
		other, _ := newCompositeKey(t)
		return authorizedLine(other.PublicKey())
	}
	other, _ := newKey(t)
	return authorizedLine(other.PublicKey())
}

// With nix-config's HostKeyAlgorithms list, which puts
// ssh-mldsa44-ed25519 first, a real sshd with an Ed25519 and an
// ssh-mldsa44-ed25519 host key, both pinned, signs with the ML-DSA key.
// The order of the list decides, and the key is checked against its pin:
// a wrong ML-DSA pin fails although the Ed25519 pin is right (ssh.md
// §3.9, §5.2).
func TestHostKeyAlgorithmsChoosesThePinnedPostQuantumHostKey(t *testing.T) {
	s := startRealSSHD(t, false)
	s.skipIfNoPQ(t)
	s.debugLog(t)
	pinned := "mosey-test " + s.hostEd + "mosey-test " + s.hostPQ
	hostAlgo := func(t *testing.T) string {
		t.Helper()
		log := s.log(t)
		i := strings.LastIndex(log, "kex: host key algorithm: ")
		if i < 0 {
			t.Fatalf("the sshd logged no host key algorithm:\n%s", log)
		}
		algo, _, _ := strings.Cut(log[i+len("kex: host key algorithm: "):], "\n")
		algo = strings.TrimSuffix(strings.TrimSpace(algo), " [preauth]")
		return strings.TrimSpace(algo)
	}
	for _, c := range []struct {
		name, known, value string
		want               string // the host key algorithm; "" is a host key failure
	}{
		{"the policy list", pinned, policySignatures, ssh.KeyAlgoMLDSA44Ed25519},
		{"Ed25519 first", pinned, "ssh-ed25519,ssh-mldsa44-ed25519", ssh.KeyAlgoED25519},
		{"Ed25519 first with ^", pinned, "^ssh-ed25519", ssh.KeyAlgoED25519},
		{"ML-DSA removed with -", pinned, "-ssh-mldsa44-*", ssh.KeyAlgoED25519},
		{"a wrong Ed25519 pin is not asked about", "mosey-test " + otherKeyLine(t, s.hostEd) + "mosey-test " + s.hostPQ, policySignatures, ssh.KeyAlgoMLDSA44Ed25519},
		{"a wrong ML-DSA pin fails", "mosey-test " + s.hostEd + "mosey-test " + otherKeyLine(t, s.hostPQ), policySignatures, ""},
		{"a wrong Ed25519 pin fails when Ed25519 comes first", "mosey-test " + otherKeyLine(t, s.hostEd) + "mosey-test " + s.hostPQ, "^ssh-ed25519", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, cfg := s.resolve(t, c.known, "  HostKeyAlgorithms "+c.value+"\n")
			r := s.run(t, tr, cfg, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo hi'"}, "")
			if c.want == "" {
				if r.status != StatusFailed || r.stdout != "" || !strings.Contains(r.stderr, "the host key of box (") {
					t.Fatalf("got %+v", r)
				}
				return
			}
			if r.status != 0 || r.stdout != "hi\n" {
				t.Fatalf("got %+v", r)
			}
			if got := hostAlgo(t); got != c.want {
				t.Errorf("the host key algorithm is %s, want %s", got, c.want)
			}
		})
	}
}

// A HostKeyAlgorithms list that has no algorithm of a pinned key stops
// before the dial, and says so (ssh.md §5.2).
func TestHostKeyAlgorithmsWithNoPinnedTypeIsAnUnknownHost(t *testing.T) {
	s := startRealSSHD(t, false)
	tr, cfg := s.resolve(t, "mosey-test "+s.hostEd, "  HostKeyAlgorithms ecdsa-sha2-nistp256\n")
	r := s.run(t, tr, cfg, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo ran'"}, "")
	if r.status != StatusFailed || r.stdout != "" || !strings.Contains(r.stderr, "no usable host key for box: known_hosts lists only ssh-ed25519, and HostKeyAlgorithms allows only ecdsa-sha2-nistp256") {
		t.Fatalf("got %+v", r)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "sshd.log")); err == nil {
		t.Error("the sshd ran: the client dialled")
	}
}

// PubkeyAcceptedAlgorithms decides which user keys are offered. Two key
// files, Ed25519 first: with no list the Ed25519 key logs in; with
// ssh-mldsa44-ed25519 alone, the Ed25519 key is never offered and the
// ML-DSA key logs in; with a list that has neither, no key is offered
// (ssh.md §3.9, §4.3).
func TestPubkeyAcceptedAlgorithmsLimitsTheOfferedKeys(t *testing.T) {
	s := startRealSSHD(t, false)
	s.skipIfNoPQ(t)
	s.debugLog(t)
	both := "  IdentityFile " + s.userPQ + "\n"
	for _, c := range []struct {
		name, extra string
		want        string // the key type that logs in; "" is Permission denied
	}{
		{"not set", both, "ED25519"},
		{"ML-DSA only", both + "  PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519\n", "MLDSA44-ED25519"},
		{"Ed25519 removed with -", both + "  PubkeyAcceptedAlgorithms -ssh-ed25519\n", "MLDSA44-ED25519"},
		{"the policy list", both + "  PubkeyAcceptedAlgorithms " + policySignatures + "\n", "ED25519"},
		{"neither", both + "  PubkeyAcceptedAlgorithms ecdsa-sha2-nistp256\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := os.Remove(filepath.Join(s.dir, "sshd.log")); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			tr, cfg := s.resolve(t, "mosey-test "+s.hostEd, c.extra)
			r := s.run(t, tr, cfg, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'echo hi'"}, "")
			log := s.log(t)
			if c.want == "" {
				if r.status != StatusFailed || !strings.Contains(r.stderr, "Permission denied (publickey)") || !strings.Contains(r.stderr, "not in PubkeyAcceptedAlgorithms") {
					t.Fatalf("got %+v", r)
				}
				if strings.Contains(log, " pkalg ") {
					t.Errorf("a key was offered:\n%s", log)
				}
				return
			}
			if r.status != 0 || r.stdout != "hi\n" {
				t.Fatalf("got %+v", r)
			}
			if !strings.Contains(log, "Accepted publickey for "+s.userName) || !strings.Contains(log, "ssh2: "+c.want+" ") {
				t.Errorf("the sshd did not log a %s login:\n%s", c.want, log)
			}
			if c.want == "MLDSA44-ED25519" && strings.Contains(log, "pkalg ssh-ed25519 ") {
				t.Errorf("the Ed25519 key was offered:\n%s", log)
			}
		})
	}
}

// An encrypted key file logs in to a real sshd after its passphrase
// prompt, and AddKeysToAgent yes puts it in a throwaway agent, which the
// next login, with no prompt, signs with (ssh.md §4.3.1, §4.3.3).
func TestAnEncryptedKeyLogsInToARealSshd(t *testing.T) {
	s := startRealSSHD(t, false)
	tr, c := s.resolve(t, "mosey-test "+s.hostEd, "")
	enc := filepath.Join(t.TempDir(), "enc")
	data, err := os.ReadFile(s.userKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(enc, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ssh-keygen", "-q", "-p", "-P", "", "-N", "right", "-f", enc).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen -p: %v %s", err, out)
	}
	c.IdentityFiles = []string{enc}
	c.AddKeysToAgent = sshconfig.AddKeys{Mode: sshconfig.AddKeysYes}
	kr := sshagent.NewKeyring()
	tr.DialAgent = func() (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			sshagent.ServeAgent(kr, b)
			b.Close()
		}()
		return a, nil
	}
	a := &asker{answers: []string{"wrong", "right"}}
	tr.Keys = newKeyStore(nil)
	tr.Prompts = Prompts{Passphrase: a.passphrase}
	if r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "echo in"}, ""); r.status != 0 || r.stdout != "in\n" {
		t.Fatalf("the login with the passphrase: %+v", r)
	}
	if n := a.count(); n != 2 {
		t.Errorf("%d prompts, want 2", n)
	}
	if keys, err := kr.List(); err != nil || len(keys) != 1 {
		t.Fatalf("the agent holds %v, %v", keys, err)
	}
	tr.Keys, tr.Prompts = newKeyStore(nil), Prompts{}
	if r := s.run(t, tr, c, bootstrap.ExecRequest{Remote: "echo again"}, ""); r.status != 0 || r.stdout != "again\n" {
		t.Fatalf("the login through the agent: %+v", r)
	}
}
