//go:build linux

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/testkit/sshdtest"
)

// thisMachine is what a local mosey (localhost, bootstrap.md §2.2)
// sees of the machine it runs on: a home, a runtime directory for the
// attach sockets and a login shell, all the test's own, so nothing
// touches the user's sessions, agent or rc files (AGENTS.md).
type thisMachine struct {
	home, runtime, shell string
	// terminal is more of the client's environment, NAME=value: what the
	// terminal the client starts in sets.
	terminal []string
}

func newMachine(t *testing.T) *thisMachine {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	return &thisMachine{home: t.TempDir(), runtime: runtimeDir(t), shell: profileShell(t)}
}

// profileShell writes the machine's login shell into a directory of t's
// and returns its path. A local start gives the shell sshd's minimal PATH
// and none of the client's other variables (server.md §2.5), and a real
// login profile then extends PATH. This shell is that profile: it sets
// the test's own PATH and runs /bin/sh as no login shell, so it reads no
// profile of the host's, which could name another agent or PATH.
func profileShell(t *testing.T) string {
	t.Helper()
	path := sshdtest.Path(t)
	file := filepath.Join(t.TempDir(), "profilesh")
	script := "#!/bin/sh\nPATH='" + path + "'; export PATH\n[ $# -eq 0 ] && exec /bin/sh -i\nexec /bin/sh \"$@\"\n"
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return file
}

// env is the client's environment on this machine: the test's own, less
// anything of the user's that a session would use, plus the machine's
// directories, and the agent socket if one is given. Local mode passes
// the client's SSH_AUTH_SOCK to the session on purpose (bootstrap.md
// §2.2), so it is only ever the throwaway agent's, or unset, and the
// login shell (profileShell) reads no system environment that could name
// another.
func (m *thisMachine) env(state, agentSock string) []string {
	agent := "SSH_AUTH_SOCK"
	if agentSock != "" {
		agent += "=" + agentSock
	}
	set := []string{"XDG_CONFIG_HOME", "ENV", "BASH_ENV", agent,
		"HOME=" + m.home, "XDG_RUNTIME_DIR=" + m.runtime, "XDG_STATE_HOME=" + state,
		"SHELL=" + m.shell, "TERM=xterm-256color", "LANG=C.UTF-8", sshdtest.NoSystemEnvironment}
	return childEnv(append(set, m.terminal...)...)
}

// startLocal is the real mosey client given flags and then localhost, and
// after it any words, on a pty of its own, as a user at a terminal on this
// machine runs it.
func startLocal(t *testing.T, name, mosey string, m *thisMachine, agentSock string, flags []string, words ...string) *realClient {
	t.Helper()
	return startLocalTTY(t, true, name, mosey, m, agentSock, flags, words...)
}

// startLocalTTY is startLocal with the pty its controlling terminal or
// not. Without one, closing the master reaches the client only as EIO on
// its reads, never as SIGHUP, which pins the path a closed window takes
// when its EIO beats its SIGHUP.
func startLocalTTY(t *testing.T, ctty bool, name, mosey string, m *thisMachine, agentSock string, flags []string, words ...string) *realClient {
	t.Helper()
	return startLocalAt(t, ctty, m.home, name, mosey, m, agentSock, flags, words...)
}

// startLocalAt is startLocalTTY with the client started in dir. A new
// session with no -dir starts its shell there (bootstrap.md §9.2.4), so
// the other helpers start in the machine's home, never in the package
// directory the test runs in.
func startLocalAt(t *testing.T, ctty bool, dir, name, mosey string, m *thisMachine, agentSock string, flags []string, words ...string) *realClient {
	t.Helper()
	return startLocalOn(t, &screenLog{}, ctty, dir, name, mosey, m, agentSock, flags, words...)
}

// startLocalOn is startLocalAt on a terminal whose answers screen gives.
func startLocalOn(t *testing.T, screen *screenLog, ctty bool, dir, name, mosey string, m *thisMachine, agentSock string, flags []string, words ...string) *realClient {
	t.Helper()
	master, slave := openPTY(t)
	c := &realClient{t: t, label: name, master: master, screen: screen, exited: make(chan error, 1), state: t.TempDir()}
	c.cmd = command(mosey, append(append(slices.Clone(flags), "localhost"), words...)...)
	c.cmd.Stdin, c.cmd.Stdout, c.cmd.Stderr = slave, slave, slave
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: ctty}
	c.cmd.Env = m.env(c.state, agentSock)
	c.cmd.Dir = dir
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	go c.screen.collect(master)
	go func() { c.exited <- c.cmd.Wait() }()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("%s's screen:\n%s\nits log:\n%s", name, screenOf([]byte(c.screen.String()), 100, 30), c.log())
		}
		select {
		case <-c.exited:
		default:
			c.cmd.Process.Kill()
			<-c.exited
		}
	})
	return c
}

// localCmd runs a local mosey that does not attach (-list, -kill), with
// no DESTINATION, which is this machine (bootstrap.md §2.2), and returns
// what it printed and its exit status.
func localCmd(t *testing.T, mosey string, m *thisMachine, args ...string) (string, int) {
	t.Helper()
	cmd := command(mosey, args...)
	cmd.Env = m.env(t.TempDir(), "")
	out, err := cmd.CombinedOutput()
	return string(out), bootstrap.ExitStatus(err)
}

// anyTitle is the TITLE column of a -list row, if the login shell set
// one: a shell's own rc files may set the title at each prompt
// (bootstrap.md §9.4).
const anyTitle = `(\s{2}.*)?`

var detachedHere = regexp.MustCompile(`detached from session ([A-Za-z0-9._-]+); resume it with: mosey -s ([A-Za-z0-9._-]+)\r?\n`)

// mosey localhost is this machine, with no ssh at all (no sshd is
// started; bootstrap.md §2.2), and is the same session life as over
// ssh: a plain client starts a session and runs its shell, with the
// prediction path drawing typing ahead of the echo; closing its terminal
// detaches and names the session with a hint that names localhost; -list
// shows it detached; -s NAME reattaches it, the shell's state intact;
// -kill ends another; and exit ends the session and leaves nothing.
func TestALocalSessionStartsDetachesListsAndReattachesWithNoSSH(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")

	first := startLocal(t, "the first local client", mosey, m, "", []string{"-predict", "always"})
	first.shows("$")
	first.typeLine("mkdir proj; cd proj; M=kept-$((40+2)); echo set-$((1+1))")
	first.shows("set-2")
	// The first line may come before the engine has a base: the
	// client's first event is its size, and a screen that does not
	// change carries no new EchoApplied (prediction.md §3.1 rule 5), so
	// the engine waits for a frame that counts it (§8). The screen that
	// shows set-2 counts the first line, so this line is predicted.
	first.typeLine("echo again-$((2+3))")
	first.shows("again-5")
	name := first.name()
	// mosey localhost is this machine: the tab is not marked remote
	// (screen.md §8.8).
	if strings.Contains(first.screen.String(), "vte.ext.mosey") {
		t.Errorf("a local session marked the tab:\n%q", first.screen.String())
	}

	first.cmd.Process.Signal(syscall.SIGHUP)
	if status := first.exits(); status != 0 {
		t.Fatalf("the first client exited %d after SIGHUP, not 0", status)
	}
	if m := detachedHere.FindStringSubmatch(first.screen.String()); m == nil || m[1] != name || m[2] != name {
		t.Errorf("the first client did not say how to come back to %s here:\n%q", name, first.screen.String())
	}
	if n := predictedIn(t, first.log()); n == 0 {
		t.Errorf("the local client predicted nothing; log:\n%s", first.log())
	}

	// -list shows what runs in it and where (bootstrap.md §9.4): the
	// shell, at its prompt, in the directory it went to.
	out, status := localCmd(t, mosey, m, "-list")
	if status != 0 || !regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(name)+`\s+detached\s+\d{4}-\S+\s+sh\s+~/proj`+anyTitle+`$`).MatchString(out) ||
		!strings.Contains(out, "attach to one with: mosey -s NAME\n") {
		t.Fatalf("mosey -list exited %d:\n%s", status, out)
	}

	second := startLocal(t, "the second local client", mosey, m, "", []string{"-s", name})
	second.shows("set-2") // the screen as the shell left it
	second.typeLine("echo got-$M")
	second.shows("got-kept-42")
	if got := second.name(); got != name {
		t.Errorf("-s %s attached %s", name, got)
	}

	// -dir names no directory yet: nothing is started, and the client
	// says where it looked.
	none := startLocal(t, "a client given no directory", mosey, m, "", []string{"-new", "-dir", "work"})
	if status := none.exits(); status != 1 || !strings.Contains(none.screen.String(), "work is not a directory on localhost") {
		t.Errorf("-dir of no directory exited %d:\n%s", status, none.screen.String())
	}
	if err := os.Mkdir(filepath.Join(m.home, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	// The shell says where it is relative to its home: the home's own
	// path, under a TMPDIR as long as CI's, is wider than the screen.
	third := startLocal(t, "the third local client", mosey, m, "", []string{"-new", "-dir", "work", "-type", `echo typed-$((6*7)); echo "in ~${PWD#"$HOME"}"`})
	third.shows("typed-42")
	third.showsLine("in ~/work")
	fresh := third.name()
	// A job the shell runs is what -list shows of it.
	third.typeLine("sleep 1000")
	waitFor(t, "-list to show the sleep", func() bool {
		out, _ := localCmd(t, mosey, m, "-list")
		return regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(fresh) + `\s+attached\s+\S+\s+` + peerHere + `\s+sleep\s+~/work` + anyTitle + `$`).MatchString(out)
	})
	if out, status := localCmd(t, mosey, m, "-kill", fresh); status != 0 || !strings.Contains(out, "ended session "+fresh+" on localhost") {
		t.Errorf("mosey -kill %s exited %d:\n%s", fresh, status, out)
	}
	if status := third.exits(); status != 0 {
		t.Errorf("the killed session's client exited %d, not 0", status)
	}

	second.typeLine("exit")
	if status := second.exits(); status != 0 {
		t.Errorf("the second client exited %d after exit, not 0", status)
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
	if out, _ := localCmd(t, mosey, m, "-list"); !strings.Contains(out, "no sessions on localhost") {
		t.Errorf("mosey -list after the end:\n%s", out)
	}
}

// A terminal that opens a new window "here" starts the client in the
// directory of the tab it came from (bootstrap.md §9.2.4). A new local
// session with no -dir starts its shell there, as tmux's new-session
// does; a -dir still wins, relative to home.
func TestANewLocalSessionStartsInTheClientsDirectory(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")
	for _, d := range []string{"proj/sub", "other"} {
		if err := os.MkdirAll(filepath.Join(m.home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	here := startLocalAt(t, true, filepath.Join(m.home, "proj", "sub"), "a client started in ~/proj/sub", mosey, m, "", []string{"-new"})
	here.shows("$")
	here.typeLine(`echo "at ~${PWD#"$HOME"}"`)
	here.showsLine("at ~/proj/sub")

	told := startLocalAt(t, true, filepath.Join(m.home, "proj", "sub"), "a client given -dir other", mosey, m, "", []string{"-new", "-dir", "other"})
	told.shows("$")
	told.typeLine(`echo "at ~${PWD#"$HOME"}"`)
	told.showsLine("at ~/other")

	for _, c := range []*realClient{here, told} {
		c.typeLine("exit")
		if status := c.exits(); status != 0 {
			t.Errorf("%s exited %d after exit, not 0", c.label, status)
		}
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
}

// A local start gives the shell a login's environment, as sshd does, not
// the terminal's it started from (server.md §2.5) [D: Dan, 2026-12-14]:
// the terminal's, the multiplexer's and the project's variables would be
// false for every later client. The desktop session's variables stay.
// The bus is one that does not exist, so no test session reaches the
// user's systemd manager.
func TestALocalSessionsShellHasALoginsEnvironmentNotTheTerminals(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	m := newMachine(t)
	m.terminal = []string{
		"TERM_PROGRAM=kitty", "KITTY_WINDOW_ID=7", "TMUX=/tmp/tmux-1/default,1,0", "STY=1.pts-0",
		"VIRTUAL_ENV=/proj/.venv", "IN_NIX_SHELL=impure", "OLDPWD=/proj",
		"WAYLAND_DISPLAY=wayland-9", "XDG_SESSION_TYPE=wayland",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(m.runtime, "no-bus"),
	}
	mosey := buildMosey(t, "e2e")

	c := startLocal(t, "a client in a kitty tab", mosey, m, "", []string{"-new"})
	c.shows("$")
	c.typeLine(`echo "env:${TERM_PROGRAM-}:${KITTY_WINDOW_ID-}:${TMUX-}:${STY-}:${VIRTUAL_ENV-}:${IN_NIX_SHELL-}:${OLDPWD-}:${WAYLAND_DISPLAY-}:${XDG_SESSION_TYPE-}"`)
	c.showsLine("env::::::::wayland-9:wayland")
	c.typeLine("exit")
	if status := c.exits(); status != 0 {
		t.Errorf("the client exited %d after exit, not 0", status)
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
}

// A client started with no VTE_VERSION, as moseygui is from the desktop,
// still gets the shell's directory: the server gives the shell its own
// VTE_VERSION (server.md §2.5), so a vte.sh-style guard passes, and the
// OSC 7 the shell writes reaches the user's terminal (screen.md §4.7).
// The guard is vte.sh's [M: VTE 0.84.1 etc/profile.d/vte.sh, line 23].
func TestAShellUnderAClientWithNoVTEVersionStillReportsItsDirectory(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	t.Setenv("VTE_VERSION", "")
	os.Unsetenv("VTE_VERSION")
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")
	if err := os.Mkdir(filepath.Join(m.home, "proj"), 0o700); err != nil {
		t.Fatal(err)
	}

	c := startLocal(t, "a client with no VTE_VERSION", mosey, m, "", []string{"-new"})
	c.shows("$")
	c.typeLine(`cd proj; [ "${VTE_VERSION:-0}" -ge 3405 ] && printf '\033]7;file://far%s\033\\' "$PWD"; echo guard-$?`)
	c.showsLine("guard-0")
	// The host is "far" from the line's printf, or this machine's name
	// where the login shell runs the real vte.sh at its prompt (NixOS's
	// /etc/bashrc does). The emulator keeps only the last directory, so
	// either can be the one the client draws.
	want := regexp.MustCompile(`\x1b]7;file://[^/\x1b]*` + regexp.QuoteMeta(filepath.Join(m.home, "proj")) + `\x1b\\`)
	waitFor(t, "the shell's OSC 7 on the user's terminal", func() bool {
		return want.MatchString(c.screen.String())
	})
	c.typeLine("exit")
	if status := c.exits(); status != 0 {
		t.Errorf("the client exited %d after exit, not 0", status)
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
}

// A local session's shell has the client's own agent, through the
// session's agent socket, as a shell in that terminal would; -a gives it
// none (bootstrap.md §2.2). The agent is a throwaway one.
func TestALocalSessionHasTheTerminalsAgentUnlessToldNot(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	keys := startAgent(t)
	keys.add(keys.key)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")

	c := startLocal(t, "the local client", mosey, m, keys.sock, nil)
	c.shows("$")
	c.typeLine("printenv SSH_AUTH_SOCK; ssh-add -l")
	c.shows(agentKeyComment)
	if strings.Contains(c.screen.String(), keys.sock) {
		t.Error("the shell has the client's agent socket itself, not the session's")
	}
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}

	off := startLocal(t, "the local client with -a", mosey, m, keys.sock, []string{"-a"})
	off.shows("$")
	off.typeLine("echo agent-${SSH_AUTH_SOCK:-none}")
	off.shows("agent-none")
	off.typeLine("exit")
	if st := off.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}

// A session started here with no ssh is one of this user's sessions on
// this host like any other (bootstrap.md §2.2): mosey -list over ssh to
// this host shows it, and mosey -s NAME HOST takes it from "another
// device", whose taking the local client is told of.
func TestALocalSessionCanBeTakenOverSSHFromElsewhere(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	s := startSSHD(t)
	m := &thisMachine{home: s.home, runtime: s.runtime}
	mosey := buildMosey(t, "e2e")

	local := startLocal(t, "the local client", mosey, m, "", nil)
	local.shows("$")
	local.typeLine("M=here-$((40+2))")
	name := local.name()

	out, status := moseyCmd(t, mosey, s, "-list")
	if status != 0 || !regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(name)+`\s+attached\s`).MatchString(out) {
		t.Fatalf("mosey -list over ssh exited %d:\n%s", status, out)
	}

	far := startClient(t, "the client over ssh", mosey, s, "-s", name)
	far.typeLine("echo far-$M")
	far.shows("far-here-42")
	if status := local.exits(); status != 3 {
		t.Errorf("the local client exited %d, not 3", status)
	}
	local.shows(takenOverFromHere())
	far.typeLine("exit")
	if st := far.exits(); st != 0 {
		t.Errorf("exit status %d", st)
	}
}
