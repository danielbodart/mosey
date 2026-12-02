//go:build linux

package e2e

import (
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ownSSHConfig is a client config that mosey's own SSH takes for host at
// 127.0.0.1:port: the harness's config less IdentityAgent, so that the
// client decides about the agent of SSH_AUTH_SOCK. BatchMode is ignored
// (ssh.md §3.5). The user key is under dir,
// and known is the known_hosts file. ForwardAgent yes makes the client
// decide about the agent, which the Go path does not forward yet (ssh.md
// §6.3).
func ownSSHConfig(t *testing.T, host string, port int, dir, known string) string {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "ssh_config")
	text := fmt.Sprintf(`Host %s
  HostName 127.0.0.1
  Port %d
  User %s
  IdentityFile %s/user
  IdentitiesOnly yes
  ForwardAgent yes
  UserKnownHostsFile %s
  GlobalKnownHostsFile /dev/null
  StrictHostKeyChecking yes
  BatchMode yes
`, host, port, me.Username, dir, known)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// ownSSHEnv is the environment of a client on mosey's own SSH: HOME is a
// throwaway directory and SSH_AUTH_SOCK names a socket that does not
// exist, so nothing can reach the user's ~/.ssh or agent. PATH is an
// empty directory, so a client that ran the system ssh would fail.
func ownSSHEnv(t *testing.T, state string) []string {
	home := t.TempDir()
	return childEnv("XDG_STATE_HOME="+state, "TERM=xterm-256color", "LANG=C.UTF-8",
		"HOME="+home, "SSH_AUTH_SOCK="+filepath.Join(home, "no-agent.sock"), "PATH="+t.TempDir())
}

// startOwnSSH runs mosey on a pty of its own, with args, the test's state
// and ownSSHEnv.
func startOwnSSH(t *testing.T, mosey, state string, args ...string) *clientRun {
	t.Helper()
	master, slave := openPTY(t)
	c := &clientRun{cmd: command(mosey, args...), master: master, exited: make(chan error, 1)}
	c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = slave, slave, slave
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	c.cmd.Env = ownSSHEnv(t, state)
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	go c.screen.collect(master)
	go func() { c.exited <- c.cmd.Wait() }()
	t.Cleanup(func() {
		select {
		case <-c.exited:
			return
		default:
		}
		if t.Failed() {
			t.Logf("the client's screen:\n%q\nits log:\n%s", c.screen.String(), readFile(filepath.Join(state, "mosey", "client.log")))
		}
		c.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-c.exited:
		case <-time.After(10 * time.Second):
			c.cmd.Process.Kill()
			<-c.exited
		}
	})
	return c
}

// A session through mosey's own SSH (plan §5, ssh.md §2.3) and a real,
// throwaway sshd, with -remote, so it runs on a host whose login shell
// puts a mosey on PATH too: the far shell answers, exiting it ends the
// client with 0, and -list reaches the server the same way. The
// client asks for the agent, and is told once that the Go path does not
// forward it (D25). The client has no ssh on its PATH.
func TestARealSessionThroughMoseysOwnSSH(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	s := startSSHD(t)
	mosey := buildMoseyFrom(t, "0-e2e-ownssh", "./testdata/ownssh")
	config := ownSSHConfig(t, s.host, s.port, s.dir, filepath.Join(s.dir, "known_hosts"))
	state := t.TempDir()

	c := startOwnSSH(t, mosey, state, "-remote", mosey, "--", "-F", config, s.host)
	c.up(t)
	if out := c.screen.String(); strings.Count(out, "not forwarding the agent: mosey's own SSH makes no session-bind yet (D25)") != 1 {
		t.Errorf("not told once about the agent: %q", out)
	}
	list := command(mosey, "-list", "-remote", mosey, "--", "-F", config, s.host)
	list.Env = ownSSHEnv(t, state)
	out, err := list.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "NAME ") || !strings.Contains(string(out), "attached") {
		t.Errorf("mosey -list: %v\n%q", err, out)
	}
	c.end(t, state)
}

// The whole bootstrap through mosey's own SSH (plan §5, ssh.md §2.3) and
// a real, throwaway sshd: on a host with no mosey, the probe answers, the
// client asks, the upload copies the client's own file, and the session
// runs from it; a second client's probe finds the copy and starts a
// session with no question; -list reaches the copy too. The client asks
// for the agent, and is told once that the Go path does not forward it
// (D25). The client has no ssh on its PATH.
func TestMoseysOwnSSHProbesCopiesAndStartsASessionThroughARealSSHD(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	// noSystemEnvironment keeps a NixOS login shell from putting this
	// machine's own mosey on the far PATH, so the probe finds none.
	s := startSSHDWith(t, sshdOptions{path: tools(t), shell: plainShell(t), env: []string{noSystemEnvironment}})
	noMoseyOnFarPath(t, s)
	mosey := buildMoseyFrom(t, "0-e2e-ownssh", "./testdata/ownssh")
	t.Cleanup(func() { killExe(s.installed()) })
	config := ownSSHConfig(t, s.host, s.port, s.dir, filepath.Join(s.dir, "known_hosts"))
	state := t.TempDir()

	t.Run("the probe, the copy and a session", func(t *testing.T) {
		c := startOwnSSH(t, mosey, state, "--", "-F", config, s.host)
		waitFor(t, "the question", func() bool { return strings.Contains(c.screen.String(), "[y/N]") })
		c.master.Write([]byte("y\r"))
		c.up(t)
		c.end(t, state)
		if !sameFile(t, s.installed(), mosey) {
			t.Fatal("~/.local/bin/mosey is not the client's own file")
		}
		if out := c.screen.String(); strings.Count(out, "not forwarding the agent: mosey's own SSH makes no session-bind yet (D25)") != 1 {
			t.Errorf("not told once about the agent: %q", out)
		}
	})

	t.Run("the probe finds the copy", func(t *testing.T) {
		c := startOwnSSH(t, mosey, state, "--", "-F", config, s.host)
		c.session(t, state)
		if strings.Contains(c.screen.String(), "[y/N]") {
			t.Errorf("asked again: %q", c.screen.String())
		}
	})

	t.Run("-list finds the copy", func(t *testing.T) {
		cmd := command(mosey, "-list", "--", "-F", config, s.host)
		cmd.Env = ownSSHEnv(t, state)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "no sessions") && !strings.HasPrefix(string(out), "NAME ") {
			t.Errorf("mosey -list: %v\n%q", err, out)
		}
	})
}

// An unknown host is a hard failure with no prompt (plan §5, ssh.md
// §5.3): mosey's own SSH names the file it read, nothing is asked, and no
// connection is made. The "host" is a listener of the test's.
func TestMoseysOwnSSHRefusesAnUnknownHostWithNoPromptAndNoConnection(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	mosey := buildMoseyFrom(t, "0-e2e-ownssh", "./testdata/ownssh")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Addr, 16)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c.RemoteAddr()
			c.Close()
		}
	}()
	dir := t.TempDir()
	empty := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	config := ownSSHConfig(t, "mosey-e2e", l.Addr().(*net.TCPAddr).Port, dir, empty)

	c := startOwnSSH(t, mosey, t.TempDir(), "-remote", "true", "--", "-F", config, "mosey-e2e")
	if status := c.wait(t); status == 0 {
		t.Errorf("exit 0")
	}
	out := c.screen.String()
	for _, want := range []string{"no known host key for mosey-e2e in " + empty, "ssh to mosey-e2e failed"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	for _, prompt := range []string{"yes/no", "[y/N]", "fingerprint"} {
		if strings.Contains(out, prompt) {
			t.Errorf("a prompt (%q): %q", prompt, out)
		}
	}
	// The client has exited. A connection it made is in the listener's
	// queue before the test's own, which accept takes in order: so the
	// first address accepted is the test's exactly when the client made
	// none.
	own, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	if first := <-accepted; first.String() != own.LocalAddr().String() {
		t.Errorf("the client connected to the host from %v", first)
	}
}
