package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/nocore"
	"github.com/danielbodart/mosey/internal/pty"
	"github.com/danielbodart/mosey/internal/sandbox"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/terminal"
)

// roleChildren are the roles a test can run in a copy of the test binary
// (main_unix_test.go).
var roleChildren = map[string]func() error{
	"emu":           childEmu,
	"proto-restart": childProtoRestart,
	"proto-forward": childProtoForward,
}

// childAction is the sandbox action a child runs under: Kill unless the
// test says otherwise, because Kill is what finds a missing syscall.
func childAction() sandbox.Action {
	if os.Getenv("MOSEY_SERVER_TEST_ACTION") == "errno" {
		return sandbox.Errno
	}
	return sandbox.Kill
}

// childEmu is RunEmu with the action and the runtime churn chosen by the
// test rather than by the build. SIGTERM cancels its context, as
// cmd/mosey's does.
func childEmu() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	if err := nocore.Process(); err != nil {
		return err
	}
	conn, err := wrapRoleSocket(os.NewFile(3, "ipc"), ipc.Emu, ipc.Proto)
	if err != nil {
		return err
	}
	settleLazyInit()
	if err := sandbox.Enter(sandbox.Emu, childAction(), sandbox.Params{}, nil); err != nil {
		return fmt.Errorf("entering the sandbox: %w", err)
	}
	if os.Getenv("MOSEY_SERVER_TEST_CHURN") != "" {
		churnLoop()
	}
	return serveEmu(ctx, conn, newEmulator, childLog())
}

// childProtoRestart is proto's side of an emu restart after its sandbox is
// on (server.md §3.6, §12 TestRestartUnderKill): the EmuLink's fd arrives
// by recvmsg, is wrapped with fcntl alone, gets a read deadline, and
// carries Init and an Output. It also drives the two ioctls proto keeps on
// its pty master. It reports success with Exit, which is what the parent
// waits for.
func childProtoRestart() error {
	if err := nocore.Process(); err != nil {
		return err
	}
	ctl, err := wrapRoleSocket(os.NewFile(3, "ipc"), ipc.Proto, ipc.Spawner)
	if err != nil {
		return err
	}
	master, slave, err := pty.Open(pty.Size{Cols: 80, Rows: 24})
	if err != nil {
		return err
	}
	defer slave.Close()
	var ptyFD int
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	raw.Control(func(fd uintptr) { ptyFD = int(fd) })
	udpFD, err := childUDPSocket()
	if err != nil {
		return err
	}
	settleLazyInit()
	if err := sandbox.Enter(sandbox.Proto, childAction(), sandbox.Params{PTY: ptyFD, UDP: udpFD}, nil); err != nil {
		return fmt.Errorf("entering the sandbox: %w", err)
	}

	m, err := ctl.Recv()
	if err != nil {
		return fmt.Errorf("waiting for EmuLink: %w", err)
	}
	link, ok := m.(ipc.EmuLink)
	if !ok {
		return fmt.Errorf("got %T, not EmuLink", m)
	}
	killed := make(chan ipc.KillReason, 1)
	e := newIPCEmulator(80, 24, defaultInit(), func(_ uint32, why ipc.KillReason) { killed <- why }, childLog())
	if err := e.attach(link); err != nil {
		return fmt.Errorf("attaching emu: %w", err)
	}
	e.Write([]byte("after the restart"))
	select {
	case why := <-killed:
		return fmt.Errorf("the restarted emu was killed: %d", why)
	default:
	}
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	if g.Rebuilt.Seq != 1 {
		return fmt.Errorf("Rebuilt.Seq %d after one restart", g.Rebuilt.Seq)
	}
	term := ptyTerminal{master}
	if err := term.Resize(100, 30); err != nil {
		return fmt.Errorf("TIOCSWINSZ under the sandbox: %w", err)
	}
	if _, err := term.EchoOff(); err != nil {
		return fmt.Errorf("TCGETS under the sandbox: %w", err)
	}
	return ctl.Send(ipc.Exit{Code: ipc.ShellExited, Reason: "restarted"})
}

func requireSeccomp(t *testing.T) {
	t.Helper()
	if raceEnabled {
		t.Skip("the race detector's runtime makes syscalls the policies leave out")
	}
	if err := unix.Prctl(unix.PR_GET_SECCOMP, 0, 0, 0, 0); err != nil {
		t.Skipf("no seccomp here: %v", err)
	}
}

// roleChild is a role running in a copy of the test binary, with sock as
// its fd 3.
type roleChild struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	done   chan error
}

func startRoleChild(t *testing.T, role string, sock *os.File, env ...string) *roleChild {
	t.Helper()
	c := &roleChild{stderr: &bytes.Buffer{}, done: make(chan error, 1)}
	c.cmd = exec.Command(os.Args[0], "-test.run=^$")
	c.cmd.Env = append(append(os.Environ(), roleChildEnv+"="+role), env...)
	c.cmd.Stderr = c.stderr
	c.cmd.ExtraFiles = []*os.File{sock}
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sock.Close()
	go func() { c.done <- c.cmd.Wait() }()
	t.Cleanup(func() {
		c.cmd.Process.Kill()
		<-c.done
	})
	return c
}

// wait waits for the child to exit and fails unless it exited 0: a
// SIGSYS here is a syscall missing from the role's policy.
func (c *roleChild) wait(t *testing.T) {
	t.Helper()
	select {
	case err := <-c.done:
		c.done <- err
		if err != nil {
			t.Fatalf("the role ended with %v (a signal: bad system call is a syscall missing from its policy)\n%s", err, c.stderr)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the role did not exit\n%s", c.stderr)
	}
}

// guard runs f, which waits on the role, and fails the test if the role
// dies or f takes longer than a minute: the IPC emulator waits for a new emu
// when one dies, and here there is no spawner to start it.
func (c *roleChild) guard(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case err := <-c.done:
		c.done <- err
		t.Fatalf("the role died: %v\n%s", err, c.stderr)
	case <-time.After(time.Minute):
		t.Fatalf("the role did not answer\n%s", c.stderr)
	}
}

// alive fails if the child has already exited.
func (c *roleChild) alive(t *testing.T) {
	t.Helper()
	select {
	case err := <-c.done:
		c.done <- err
		t.Fatalf("the role died: %v\n%s", err, c.stderr)
	default:
	}
}

// emuUnderTest starts the real emu role under the sandbox and attaches
// proto's IPC emulator to it, as the spawner's first EmuLink would.
func emuUnderTest(t *testing.T, cols, rows int, env ...string) (*ipcEmulator, *roleChild, chan killCall) {
	t.Helper()
	requireSeccomp(t)
	needs(t, "screen", func() { screen.NewGrid(1, 1) })
	needs(t, "emu", func() { emu.New(1, 1, emu.Options{}) })
	ours, theirs, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	child := startRoleChild(t, "emu", theirs, env...)
	kills := make(chan killCall, 16)
	e := newIPCEmulator(cols, rows, defaultInit(), func(gen uint32, why ipc.KillReason) {
		kills <- killCall{gen, why}
	}, discardLog())
	t.Cleanup(func() { e.Close() })
	child.guard(t, func() {
		if err := e.attach(ipc.EmuLink{Generation: 1, Reason: ipc.EmuFirst, Conn: ours}); err != nil {
			t.Error(err)
		}
	})
	return e, child, kills
}

func noKill(t *testing.T, kills chan killCall, child *roleChild) {
	t.Helper()
	select {
	case k := <-kills:
		t.Fatalf("proto asked for emu to be killed: %+v\n%s", k, child.stderr)
	default:
	}
}

// What a session's output looks like to emu: text, colours, a title, a
// link, wide characters, the alternate screen, synchronised output, and the
// queries whose answers proto passes back to the program.
var sessionOutput = []string{
	"$ ls\r\nREADME.md  cmd  internal\r\n",
	"\x1b[1;31mred\x1b[0m \x1b[38;2;10;20;30mtruecolor\x1b[0m\r\n",
	"\x1b]0;a title\x07\x1b]8;;https://example.com/\x1b\\a link\x1b]8;;\x1b\\\r\n",
	"wide: 日本語 ✓\r\n",
	"\x1b[?1049h\x1b[H\x1b[2Jfull screen\x1b[?1049l",
	"\x1b[?2026hheld\x1b[?2026l\r\n",
	"\x1b[6n\x1b[c",
}

// TestTheEmuRoleRunsTuiosUnderKill runs the real emu role, tuios and all,
// under its seccomp Kill policy and Landlock, and drives it the way proto
// does: output with queries, a resize, a flush. A syscall missing from emu's
// policy kills it with SIGSYS, which the test sees as the role dying.
func TestTheEmuRoleRunsTuiosUnderKill(t *testing.T) {
	e, child, kills := emuUnderTest(t, 80, 24)
	child.guard(t, func() {
		for _, out := range sessionOutput {
			e.Write([]byte(out))
		}
	})
	replies := e.TakeReplies()
	tokens, err := SplitReplies(replies)
	if err != nil || len(tokens) < 2 {
		t.Fatalf("replies %q (%v): want the answers to a CPR and a DA1", replies, err)
	}
	for _, tok := range tokens {
		if !ValidReply(tok) {
			t.Errorf("reply %q is not on the list", tok)
		}
	}
	child.guard(t, func() {
		e.Resize(100, 30)
		e.Flush()
	})
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	if c, r := g.Size(); c != 100 || r != 30 {
		t.Errorf("the screen is %dx%d after a resize to 100x30", c, r)
	}
	if g.Title != "a title" {
		t.Errorf("title %q", g.Title)
	}
	// A new client's colours (G7): Recolor, under the same policy, and the
	// next question is answered with them.
	child.guard(t, func() {
		e.SetColors(screen.Colors{Background: screen.RGB(0xfa, 0xfa, 0xfa)})
		e.Write([]byte("\x1b]11;?\x1b\\"))
	})
	if r := string(e.TakeReplies()); r != "\x1b]11;rgb:fafa/fafa/fafa\x1b\\" {
		t.Errorf("after Recolor, OSC 11 answered %q", r)
	}
	noKill(t, kills, child)
	child.alive(t)
	e.Close()
	child.wait(t)
}

// A mosey client nested in a session asks 22 questions in one write
// (internal/terminal/colors.go). Through the real emu role and the
// IPC emulator's allowance, every answer reaches the reply queue: the
// program-status answer and the DA1 that ends the probe too (server.md
// §4.1).
func TestANestedClientsStartProbeIsAnsweredWhole(t *testing.T) {
	e, child, kills := emuUnderTest(t, 80, 24)
	child.guard(t, func() { e.Write(terminal.StartQuery()) })
	tokens, err := SplitReplies(e.TakeReplies())
	if err != nil || len(tokens) != 22 {
		t.Fatalf("%d answers %q (%v), want 22", len(tokens), tokens, err)
	}
	if s, da1 := string(tokens[20]), string(tokens[21]); s != "\x1b]7501;?\x1b\\" || !strings.HasSuffix(da1, "c") {
		t.Errorf("the last answers are %q and %q, want the program status and DA1", s, da1)
	}
	noKill(t, kills, child)
	e.Close()
	child.wait(t)
}

// TestEmuEndsAtOnceOnSIGTERM (server.md §2.4, "Every wait gives way to
// SIGTERM"): at reboot systemd stops emu's scope with SIGTERM, and an emu
// blocked reading its socket used to sit out the stop timeout until the
// SIGKILL. Both waits are covered, for Init and between requests, under
// Kill, so closing the socket from the signal is shown to be in policy.
func TestEmuEndsAtOnceOnSIGTERM(t *testing.T) {
	t.Run("waiting for Init", func(t *testing.T) {
		requireSeccomp(t)
		_, theirs, err := ipc.Pair()
		if err != nil {
			t.Fatal(err)
		}
		child := startRoleChild(t, "emu", theirs)
		sigtermWhenWaiting(t, child)
	})
	t.Run("between requests", func(t *testing.T) {
		_, child, _ := emuUnderTest(t, 80, 24)
		sigtermWhenWaiting(t, child)
	})
}

// sigtermWhenWaiting sends child SIGTERM once it is blocked in a read, and
// fails unless it exits 0 well inside a stop timeout.
func sigtermWhenWaiting(t *testing.T, child *roleChild) {
	t.Helper()
	waitForState(t, child.cmd.Process.Pid, 'S')
	start := time.Now()
	child.cmd.Process.Signal(syscall.SIGTERM)
	child.wait(t)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("emu took %v to end on SIGTERM", took)
	}
}

// waitForState waits for every thread of pid to be in state, from
// /proc/PID/task/*/stat: 'S' is every thread asleep, so a read is blocked
// and the signal is not won by a race with the role's start-up.
func waitForState(t *testing.T, pid int, state byte) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if allThreadsIn(pid, state) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pid %d never settled in state %c", pid, state)
}

func allThreadsIn(pid int, state byte) bool {
	tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	if err != nil || len(tasks) == 0 {
		return false
	}
	for _, task := range tasks {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/stat", pid, task.Name()))
		if err != nil {
			return false
		}
		// The state follows the command, which is in parentheses and may
		// itself hold spaces or parentheses.
		i := bytes.LastIndexByte(b, ')')
		if i < 0 || i+2 >= len(b) || b[i+2] != state {
			return false
		}
	}
	return true
}

// TestRestartUnderKill (server.md §12): proto, sandboxed under Kill,
// receives a new emu's socket after its sandbox is on, wraps it with the
// syscalls its policy has, puts a deadline on it and completes Init and an
// Output, and keeps TIOCSWINSZ and TCGETS on its pty master.
func TestRestartUnderKill(t *testing.T) {
	requireSeccomp(t)
	needs(t, "screen", func() { screen.NewGrid(1, 1) })
	ctlOurs, ctlTheirs, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	ctl, err := ipc.NewConn(ctlOurs, ipc.Spawner, ipc.Proto)
	if err != nil {
		t.Fatal(err)
	}
	defer ctl.Close()
	child := startRoleChild(t, "proto-restart", ctlTheirs)

	protoEnd, emuEnd, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	fake, err := ipc.NewConn(emuEnd, ipc.Emu, ipc.Proto)
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	go func() {
		// A minimal honest emu: an empty diff for every request, from the
		// blank grid at Init's size.
		for {
			if _, err := fake.Recv(); err != nil {
				return
			}
			if fake.Send(ipc.Update{}) != nil {
				return
			}
		}
	}()
	if err := ctl.Send(ipc.EmuLink{Generation: 2, Reason: ipc.EmuExited, Status: 1, Conn: protoEnd}); err != nil {
		t.Fatal(err)
	}
	protoEnd.Close()

	got := make(chan ipc.Message, 1)
	go func() {
		m, err := ctl.Recv()
		if err != nil {
			close(got)
			return
		}
		got <- m
	}()
	select {
	case m, ok := <-got:
		if exit, isExit := m.(ipc.Exit); !ok || !isExit || exit.Reason != "restarted" {
			child.wait(t)
			t.Fatalf("proto sent %#v\n%s", m, child.stderr)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("proto did not finish\n%s", child.stderr)
	}
	child.wait(t)
}

// TestEmuKillSoak is a local soak of the emu role under Kill, with the
// runtime churned the way the soak build churns it, for as long as
// MOSEY_SOAK says:
//
//	MOSEY_SOAK=150s go test -run TestEmuKillSoak -timeout 10m ./internal/server
//
// Run it inside a scope with a CPU quota (systemd-run --user --scope -p
// CPUQuota=200%) so the runtime re-reads cpu.max (S4 §3.5). It needs no
// transport, so it runs before the whole session can; TestKillSoak is the
// session-wide one of server.md §9. It passes if emu never dies and never
// breaks the protocol.
func TestEmuKillSoak(t *testing.T) {
	d, err := time.ParseDuration(os.Getenv("MOSEY_SOAK"))
	if err != nil {
		t.Skip("set MOSEY_SOAK to a duration to run the emu KILL soak")
	}
	if b, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		t.Logf("cgroup: %s", bytes.TrimSpace(b))
	}
	e, child, kills := emuUnderTest(t, 80, 24, "MOSEY_SERVER_TEST_CHURN=1")
	end := time.Now().Add(d)
	resize := time.NewTicker(5 * time.Second)
	defer resize.Stop()
	rows, writes := 24, 0
	for time.Now().Before(end) {
		child.guard(t, func() {
			e.Write([]byte(sessionOutput[writes%len(sessionOutput)]))
			e.Write([]byte(strings.Repeat(fmt.Sprintf("line %d of the soak ", writes), 50) + "\r\n"))
		})
		e.TakeReplies()
		writes++
		select {
		case <-resize.C:
			rows = 54 - rows // 24, 30, 24, ...
			child.guard(t, func() { e.Resize(80, rows) })
		default:
		}
		noKill(t, kills, child)
		child.alive(t)
		time.Sleep(50 * time.Millisecond)
	}
	e.Close()
	child.wait(t)
	t.Logf("soaked emu for %v under kill: %d writes", d, writes)
}

// A role given something other than a seqpacket socket as fd 3 refuses to
// start, and closes what it was given either way.
func TestARoleRefusesASocketThatIsNotSeqpacket(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := wrapRoleSocket(r, ipc.Emu, ipc.Proto); err == nil {
		t.Fatal("a pipe was taken for the role's socket")
	}
	if _, err := r.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("the pipe was left open: %v", err)
	}
}

// childUDPSocket is a UDP socket for a test child's proto policy, which
// names the one fd it may sendmsg on (server.md §6.3); nothing uses it.
func childUDPSocket() (int, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return 0, fmt.Errorf("making the UDP socket: %w", err)
	}
	return fd, nil
}
