//go:build linux

package e2e

import (
	"bytes"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// jumpWorld is one throwaway sshd that is both the jump host and the
// destination, under two names, a and b (jump.md §18): the client logs
// in to a, and through a's jump session to b, which is the same sshd.
// localhost is a name too, for -J a localhost, which a resolves itself.
type jumpWorld struct {
	s *sshd
	// config is the client's ssh_config, for -F: hosts a, b and
	// localhost, all on the sshd's port, with known_hosts entries for
	// 127.0.0.1 and localhost.
	config string
	// known is its known_hosts file, and hostKey the line's key.
	known, hostKey string
	// mosey is the build the far side runs, with -remote, and client the
	// build of the client: the same, unless a test wants an old B.
	mosey, client string
}

// jumpOptions vary the jump world.
type jumpOptions struct {
	// agent is a throwaway agent to forward to b, which the sshd then
	// allows.
	agent *throwawayAgent
	// first is more text for the start of the client's config, where
	// its values win (ssh.md §3.3).
	first string
	// far, if set, is the build the far side runs.
	far string
}

func startJumpWorld(t *testing.T, o jumpOptions) *jumpWorld {
	t.Helper()
	skipUntilBuilt(t, allPackages...)
	s := startSSHDWith(t, sshdOptions{allowAgent: o.agent != nil})
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	pub, err := os.ReadFile(filepath.Join(s.dir, "host.pub"))
	if err != nil {
		t.Fatal(err)
	}
	known := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(known, fmt.Appendf(nil, "[127.0.0.1]:%d %s[localhost]:%d %s", s.port, pub, s.port, pub), 0o600); err != nil {
		t.Fatal(err)
	}
	agent := "  IdentityAgent none\n"
	if o.agent != nil {
		// Asked for on both hosts: a is never given it (jump.md §5.2).
		agent = "  IdentityAgent SSH_AUTH_SOCK\n  ForwardAgent yes\n"
	}
	var text strings.Builder
	text.WriteString(o.first)
	for _, h := range []struct{ name, hostName string }{{"a", "127.0.0.1"}, {"b", "127.0.0.1"}, {"localhost", "localhost"}} {
		fmt.Fprintf(&text, `Host %s
  HostName %s
  Port %d
  User %s
  IdentityFile %s/user
  IdentitiesOnly yes
  UserKnownHostsFile %s
  GlobalKnownHostsFile /dev/null
  StrictHostKeyChecking yes
%s`, h.name, h.hostName, s.port, me.Username, s.dir, known, agent)
	}
	config := filepath.Join(t.TempDir(), "ssh_config")
	if err := os.WriteFile(config, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &jumpWorld{s: s, config: config, known: known, hostKey: string(pub), client: buildMosey(t, "0-e2e-jump")}
	w.mosey = w.client
	if o.far != "" {
		w.mosey = o.far
	}
	return w
}

// start runs the client with flags, then -remote, then the ssh options
// -F and the words after it. HOME is a throwaway directory and
// SSH_AUTH_SOCK the throwaway agent, or a socket that is not there, so
// nothing reaches the user's own.
func (w *jumpWorld) start(t *testing.T, agent *throwawayAgent, flags []string, words ...string) *realClient {
	t.Helper()
	args := append(append(append([]string{}, flags...), "-remote", w.mosey, "--", "-F", w.config), words...)
	home := t.TempDir()
	sock := filepath.Join(home, "no-agent.sock")
	if agent != nil {
		sock = agent.sock
	}
	c := startArgs(t, "the client", w.client, args, "HOME="+home, "SSH_AUTH_SOCK="+sock, "XDG_RUNTIME_DIR="+runtimeDir(t))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the client's screen:\n%s\nits log:\n%s\nsshd's log:\n%s", screenOf([]byte(c.screen.String()), 100, 30), c.log(), readFile(filepath.Join(w.s.dir, "sshd.log")))
		}
	})
	return c
}

// works checks that the far shell answers.
func (c *realClient) works() {
	c.t.Helper()
	c.shows("$")
	c.typeLine("echo jumped-$((6*7))")
	c.shows("jumped-42")
}

// mustSay checks that the client exits with status and said line on the
// terminal, and no other line of mosey's.
func (c *realClient) mustSay(status int, line string) {
	c.t.Helper()
	if st := c.exits(); st != status {
		c.t.Errorf("exit status %d, want %d", st, status)
	}
	out := screenOf([]byte(c.screen.String()), 100, 30)
	if !strings.Contains(out, "mosey: "+line) || strings.Count(out, "mosey:") != 1 {
		c.t.Errorf("said %q, want the one line %q", out, line)
	}
}

// mosey -J a b reaches b through a (jump.md §1, §7): b's SSH goes on a
// direct-tcp stream through a, its UDP on a flow, and the session works.
// A detach repeats the jump in its hint (§7.6).
func TestMoseyDashJReachesBThroughA(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{})
	c := w.start(t, nil, []string{"-J", "a"}, "b")
	c.works()
	if log := c.log(); !strings.Contains(log, "through a jump host") || !strings.Contains(log, "a flow is open") {
		t.Errorf("the session did not go through a:\n%s", log)
	}
	name := c.name()
	c.cmd.Process.Signal(syscall.SIGTERM)
	if st := c.exits(); st != 0 {
		t.Errorf("a detach exited %d", st)
	}
	if want := "resume it with: mosey -s " + name + " -J a b"; !strings.Contains(c.screen.String(), want) {
		t.Errorf("no hint %q in %q", want, c.screen.String())
	}

	// -list runs through a too (jump.md §7.1).
	list := command(w.client, "-list", "-remote", w.mosey, "-J", "a", "--", "-F", w.config, "b")
	list.Env = childEnv("HOME="+t.TempDir(), "XDG_STATE_HOME="+t.TempDir())
	if out, err := list.CombinedOutput(); err != nil || !strings.HasPrefix(string(out), "NAME ") || !strings.Contains(string(out), name) {
		t.Errorf("mosey -list -J a b: %v\n%s", err, out)
	}

	// The hint's command resumes the same session, through a again.
	again := w.start(t, nil, []string{"-s", name, "-J", "a"}, "b")
	again.works()
	again.typeLine("exit")
	if st := again.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// ProxyJump in the client's config does what -J does (jump.md §1, §3):
// mosey reads it as OpenSSH does.
func TestProxyJumpInTheConfigReachesB(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{first: "Host b\n  ProxyJump a\n"})
	c := w.start(t, nil, nil, "b")
	c.works()
	if !strings.Contains(c.log(), "through a jump host") {
		t.Errorf("the session did not go through a:\n%s", c.log())
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// Through a jump host localhost is the jump host's own loopback, as in
// OpenSSH (bootstrap.md §2.2): a resolves it, and the session is a's.
func TestMoseyDashJToLocalhostReachesA(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{})
	c := w.start(t, nil, []string{"-J", "a"}, "localhost")
	c.works()
	if log := c.log(); !strings.Contains(log, "a flow is open") || !strings.Contains(log, "to=127.0.0.1:") {
		t.Errorf("the session is not on a's loopback through a:\n%s", log)
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// The agent reaches b over b's own agent channel, and a never gets it
// (jump.md §1, §5.2, §7.1; G21 (4)): the config asks for it on both, but
// b's shell lists the key, the SSH to a asked for no agent, and the only
// agent socket on the host is b's session's.
func TestTheAgentOnBDoesNotPassThroughA(t *testing.T) {
	agentKeys := startAgent(t)
	agentKeys.add(agentKeys.key)
	w := startJumpWorld(t, jumpOptions{agent: agentKeys})
	c := w.start(t, agentKeys, []string{"-J", "a"}, "b")
	c.works()
	c.typeLine("ssh-add -l")
	c.shows(agentKeyComment)
	if !strings.Contains(c.log(), `"jump host"=true off=true`) {
		t.Errorf("the SSH to a was not told to forward no agent:\n%s", c.log())
	}
	var socks []string
	filepath.WalkDir(w.s.runtime, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "agent.sock" {
			socks = append(socks, p)
		}
		return nil
	})
	if len(socks) != 1 {
		t.Errorf("agent sockets on the host: %q, want b's alone", socks)
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// A b from before the feature jumped would send packets that do not fit
// through a, so the client stops with one line (jump.md §7.3, §9).
func TestAnOldBIsRefusedWithOneLine(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{far: buildMoseyTagged(t, "0-e2e-unjumped", "mosey_e2e_unjumped")})
	c := w.start(t, nil, []string{"-J", "a"}, "b")
	c.mustSay(1, "b's mosey is older and cannot be reached through a jump host")
}

// A chain of two jump hosts stops with one line before it connects
// anything (jump.md §3, §9): two hops on the command line, and a jump
// host whose own config has a ProxyJump.
func TestAChainOfTwoJumpHostsGivesTheOneHopLine(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{first: "Host chained\n  HostName 127.0.0.1\n  ProxyJump a\n"})
	for _, jump := range []string{"a,a", "chained"} {
		c := w.start(t, nil, []string{"-J", jump}, "b")
		c.mustSay(1, "ProxyJump through more than one host is not supported yet")
	}
	if log := readFile(filepath.Join(w.s.dir, "sshd.log")); strings.Contains(log, "Accepted") {
		t.Errorf("a chain connected:\n%s", log)
	}
}

// A refusal from a is the whole message, in one line (jump.md §4.3, §9):
// here a's connect to b's port is refused.
func TestARefusalFromAIsOneLine(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().(*net.TCPAddr).Port
	l.Close()
	w := startJumpWorld(t, jumpOptions{first: fmt.Sprintf("Host b\n  Port %d\n", closed)})
	// b's host key is known on that port too: the check comes first
	// (jump.md §7.1).
	f, err := os.OpenFile(w.known, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "[127.0.0.1]:%d %s", closed, w.hostKey)
	f.Close()
	c := w.start(t, nil, []string{"-J", "a"}, "b")
	c.mustSay(1, fmt.Sprintf("127.0.0.1:%d refused the connection from a", closed))
}

// When the carrier to a goes, the client makes a new jump connection to
// a and moves b's flow onto it, and b's session goes on (jump.md §7.5):
// here a's jump session is killed, so the carrier hears nothing. b's
// connection goes on over the moved flow, as a roam, and is not resumed
// by R3: both would give a working shell, so the log tells them apart.
func TestBGoesOnWhenTheCarrierToAIsReplaced(t *testing.T) {
	w := startJumpWorld(t, jumpOptions{})
	c := w.start(t, nil, []string{"-J", "a"}, "b")
	c.works()
	var jumps, sessions []int
	for _, pid := range spawners(w.mosey) {
		if hasChild(pid, w.mosey, "--serve=emu") {
			sessions = append(sessions, pid)
		} else {
			jumps = append(jumps, pid)
		}
	}
	if len(jumps) != 1 || len(sessions) != 1 {
		t.Fatalf("jump sessions: %v, sessions: %v, want one of each", jumps, sessions)
	}
	for _, pid := range append(childrenOf(jumps[0]), jumps[0]) {
		syscall.Kill(pid, syscall.SIGKILL)
	}
	waitFor(t, "a flow moved", func() bool { return strings.Contains(c.log(), "a flow moved") })
	c.typeLine("echo after-$((7*6))")
	c.shows("after-42")
	if log := c.log(); !strings.Contains(log, "a new carrier") || strings.Contains(log, "reconnected:") {
		t.Errorf("b's session was resumed, not moved to a new carrier:\n%s", log)
	}
	if !running(sessions[0]) {
		t.Errorf("b's session %d is gone", sessions[0])
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// hasChild says whether pid has a child that runs path with role.
func hasChild(pid int, path, role string) bool {
	for _, c := range childrenOf(pid) {
		argv, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(c), "cmdline"))
		if args := bytes.Split(argv, []byte{0}); len(args) > 1 && string(args[0]) == path && string(args[1]) == role {
			return true
		}
	}
	return false
}

// handupWorld is the jump world with a throwaway agent that holds the
// sshd's user key, forwarded to a: a hand-up needs the session to a to
// forward the agent, and its login to b signs only with the agent
// (jump.md §14.1 step 4, §14.2).
func handupWorld(t *testing.T) (*jumpWorld, *throwawayAgent) {
	t.Helper()
	agentKeys := startAgent(t)
	w := startJumpWorld(t, jumpOptions{agent: agentKeys})
	agentKeys.add(filepath.Join(w.s.dir, "user"))
	return w, agentKeys
}

// mosey b, typed in a session on a with the client attached, hands up
// (jump.md §1, §10): the client connects to b through a and puts b on
// top; when b's shell ends, a comes back, and the command on a exits with
// b's status, with no line of mosey's.
func TestMoseyBInASessionOnAHandsUp(t *testing.T) {
	w, agentKeys := handupWorld(t)
	c := w.start(t, agentKeys, nil, "a")
	c.shows("$")
	c.typeLine("printenv MOSEY_UI")
	c.shows("/ui.sock")
	c.typeLine(w.mosey + " b; echo handed-$?-back")
	// Keys typed before b is on top go to a, so wait until b's session
	// is up: the second connected in the log.
	waitFor(t, "the hand-up", func() bool {
		log := c.log()
		i := strings.Index(log, "handing up")
		return i >= 0 && strings.Contains(log[i:], "msg=connected")
	})
	c.works()
	c.typeLine("exit")
	c.shows("handed-0-back")
	if log := c.log(); !strings.Contains(log, "a flow is open") {
		t.Errorf("b's UDP did not go through a:\n%s", log)
	}
	if out := screenOf([]byte(c.screen.String()), 100, 30); strings.Contains(out, "mosey:") {
		t.Errorf("mosey said something:\n%s", out)
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// With no client attached to a's session, mosey b nests (jump.md §12.2
// step 1, §15): it asks on the session socket, proto answers no-client,
// and the command connects to b itself, as it does today, and prints
// nothing about the fallback. The commands run here with MOSEY_UI set to
// the session's socket, as the shell of the detached session would.
func TestMoseyBNestsWhenNoClientIsAttached(t *testing.T) {
	w, agentKeys := handupWorld(t)
	first := w.start(t, agentKeys, nil, "a")
	first.shows("$")
	first.cmd.Process.Signal(syscall.SIGTERM)
	if st := first.exits(); st != 0 {
		t.Fatalf("the detach exited %d", st)
	}
	var socks []string
	filepath.WalkDir(w.s.runtime, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "ui.sock" {
			socks = append(socks, p)
		}
		return nil
	})
	if len(socks) != 1 {
		t.Fatalf("session sockets: %q, want a's alone", socks)
	}

	// A command with only the options that hand-up carries asks on the
	// socket (§12.1), and proto answers nest, no-client. The command logs
	// that reason only at debug level, which mosey has no switch for yet
	// (§15), so proto's session log shows it. What the command does next
	// is the nesting below.
	asks := startArgs(t, "the command that asks", w.client, []string{"b"},
		"HOME="+t.TempDir(), "SSH_AUTH_SOCK="+agentKeys.sock, "XDG_RUNTIME_DIR="+runtimeDir(t), "MOSEY_UI="+socks[0])
	waitFor(t, "proto's answer no-client", func() bool {
		return strings.Contains(sessionLogs(w.s.home), `msg="a hand-up request nests" origin=user destination=b reason=no-client`)
	})
	asks.cmd.Process.Signal(syscall.SIGTERM)
	asks.exits()
	if strings.Contains(asks.log(), "handed up") {
		t.Errorf("the command handed up with no client attached:\n%s", asks.log())
	}

	// The nested command runs b's session, and says nothing about the
	// fallback. -remote, which this test needs, is not carried, so this
	// one nests before it asks (§12.1).
	nested := startArgs(t, "the nested command", w.client,
		[]string{"-remote", w.mosey, "--", "-F", w.config, "b"},
		"HOME="+t.TempDir(), "SSH_AUTH_SOCK="+agentKeys.sock, "XDG_RUNTIME_DIR="+runtimeDir(t), "MOSEY_UI="+socks[0])
	nested.works()
	if strings.Contains(nested.log(), "handed up") {
		t.Errorf("the command handed up with no client attached:\n%s", nested.log())
	}
	if out := screenOf([]byte(nested.screen.String()), 100, 30); strings.Contains(out, "mosey:") {
		t.Errorf("mosey said something about the fallback:\n%s", out)
	}
	nested.typeLine("exit")
	if st := nested.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// sessionLogs is every session log on the throwaway sshd's host: proto's
// lines, in ~/.local/state/mosey of the home that the sshd gives
// (server.md §6.4).
func sessionLogs(home string) string {
	paths, _ := filepath.Glob(filepath.Join(home, ".local", "state", "mosey", "serve-*.log"))
	var all strings.Builder
	for _, p := range paths {
		all.WriteString(readFile(p))
	}
	return all.String()
}
