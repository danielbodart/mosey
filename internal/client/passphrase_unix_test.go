//go:build linux || darwin

package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/danielbodart/mosey/internal/pty"
)

// ttyPair is a throwaway pty for a prompt: open opens its slave again, on
// the poller and with no controlling terminal taken, as /dev/tty would be
// opened; the test types on the master.
func ttyPair(t *testing.T) (master *os.File, open func() (*os.File, error)) {
	t.Helper()
	m, s, err := pty.Open(pty.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Skip("no pty:", err)
	}
	t.Cleanup(func() { m.Close(); s.Close() })
	raw, err := s.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var fd uintptr
	raw.Control(func(f uintptr) { fd = f })
	// /dev/fd/N opens the slave again on Linux, and dups it on macOS.
	name := fmt.Sprintf("/dev/fd/%d", fd)
	return m, func() (*os.File, error) { return os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0) }
}

// readUntil reads the master until its output holds want, and gives all of
// it.
func readUntil(t *testing.T, m *os.File, want string) string {
	t.Helper()
	var out []byte
	buf := make([]byte, 256)
	for !bytes.Contains(out, []byte(want)) {
		n, err := m.Read(buf)
		if err != nil {
			t.Fatalf("reading the terminal: %v, after %q", err, out)
		}
		out = append(out, buf[:n]...)
	}
	return string(out)
}

type answer struct {
	pass []byte
	err  error
}

func TestThePassphrasePromptTurnsOffTheEchoAndPutsItBack(t *testing.T) {
	m, open := ttyPair(t)
	got := make(chan answer, 1)
	go func() {
		p, err := ttyPassphrase(context.Background(), fileOpener(open), "Enter passphrase for key 'k': ")
		got <- answer{p, err}
	}()
	readUntil(t, m, "Enter passphrase for key 'k': ")
	if on, err := pty.Echoes(m); err != nil || on {
		t.Fatalf("the echo is on while the prompt reads: %v %v", on, err)
	}
	m.Write([]byte("s3cret\n"))
	a := <-got
	if a.err != nil || string(a.pass) != "s3cret" {
		t.Fatalf("got %q, %v", a.pass, a.err)
	}
	if on, err := pty.Echoes(m); err != nil || !on {
		t.Errorf("the echo is not back: %v %v", on, err)
	}
	if out := readUntil(t, m, "\n"); strings.Contains(out, "s3cret") {
		t.Errorf("the terminal showed the passphrase: %q", out)
	}
}

func TestTheTTYPromptStopsWhenTheContextEndsAndPutsTheEchoBack(t *testing.T) {
	m, open := ttyPair(t)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan answer, 1)
	go func() {
		p, err := ttyPassphrase(ctx, fileOpener(open), "p: ")
		got <- answer{p, err}
	}()
	readUntil(t, m, "p: ")
	cancel()
	if a := <-got; !errors.Is(a.err, context.Canceled) || a.pass != nil {
		t.Fatalf("got %q, %v", a.pass, a.err)
	}
	if on, err := pty.Echoes(m); err != nil || !on {
		t.Errorf("the echo is not back: %v %v", on, err)
	}
}

// Ctrl+D on an empty line is an end of input: an empty passphrase, which
// declines the key (ssh.md §4.3.1).
func TestAnEndOfInputGivesAnEmptyPassphrase(t *testing.T) {
	m, open := ttyPair(t)
	got := make(chan answer, 1)
	go func() {
		p, err := ttyPassphrase(context.Background(), fileOpener(open), "p: ")
		got <- answer{p, err}
	}()
	readUntil(t, m, "p: ")
	m.Write([]byte{4})
	if a := <-got; a.err != nil || a.pass == nil || len(a.pass) != 0 {
		t.Fatalf("got %q, %v", a.pass, a.err)
	}
}

func TestAPassphraseOverMaxSecretIsRefused(t *testing.T) {
	if runtime.GOOS == "darwin" {
		// macOS holds a canonical line to MAX_CANON, 1024 bytes, and drops
		// the rest, its newline too, so no line over MaxSecret reaches a
		// read there [M: macOS CI, 2026-12-19: the read waited for ever].
		// TestReadLineGivesTheLineWithoutItsEnd holds the bound on any OS.
		t.Skip("a terminal line on macOS is at most 1024 bytes")
	}
	m, open := ttyPair(t)
	got := make(chan answer, 1)
	go func() {
		p, err := ttyPassphrase(context.Background(), fileOpener(open), "p: ")
		got <- answer{p, err}
	}()
	readUntil(t, m, "p: ")
	long := strings.Repeat("x", MaxSecret+10)
	m.Write([]byte(long + "\n"))
	if a := <-got; !errors.Is(a.err, errTooLong) || a.pass != nil {
		t.Fatalf("got %d bytes, %v", len(a.pass), a.err)
	}
}

func TestWithNoTerminalThePromptSaysSo(t *testing.T) {
	_, err := ttyPassphrase(context.Background(), func() (promptTTY, error) {
		return nil, ErrNoTerminal
	}, "p: ")
	if !errors.Is(err, ErrNoTerminal) {
		t.Fatal(err)
	}
}

// promptChildArg makes the test binary promptChild: a process whose
// prompt a test can signal, which it cannot do to itself, because the
// signal comes again with its own action (guardSignals).
const promptChildArg = "--prompt-child"

// promptChild asks on the terminal on fd 3, and prints the answer.
func promptChild() int {
	open := func() (*os.File, error) { return os.OpenFile("/dev/fd/3", os.O_RDWR|syscall.O_NOCTTY, 0) }
	p, err := ttyPassphrase(context.Background(), fileOpener(open), "child: ")
	if err != nil {
		fmt.Println("error:", err)
		return 1
	}
	fmt.Printf("answer: %s\n", p)
	return 0
}

// startPromptChild starts promptChild on a new pty, and waits until its
// prompt is open.
func startPromptChild(t *testing.T) (master *os.File, cmd *exec.Cmd, out *bytes.Buffer) {
	t.Helper()
	m, s, err := pty.Open(pty.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Skip("no pty:", err)
	}
	t.Cleanup(func() { m.Close(); s.Close() })
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out = &bytes.Buffer{}
	cmd = exec.Command(self, promptChildArg)
	cmd.ExtraFiles = []*os.File{s}
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	readUntil(t, m, "child: ")
	if on, err := pty.Echoes(m); err != nil || on {
		t.Fatalf("the echo is on while the prompt reads: %v %v", on, err)
	}
	return m, cmd, out
}

// Ctrl+C at the prompt puts the echo back, then ends mosey as SIGINT
// does without the prompt, as readpassphrase(3) does.
func TestASignalAtThePromptPutsTheEchoBackAndThenActs(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			m, cmd, out := startPromptChild(t)
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
			if !ok || !ws.Signaled() || ws.Signal() != sig {
				t.Errorf("the child ended with %v, not by %v; it printed %q", err, sig, out)
			}
			if on, err := pty.Echoes(m); err != nil || !on {
				t.Errorf("the echo is not back: %v %v", on, err)
			}
		})
	}
}

// Ctrl+Z at the prompt puts the echo back and stops mosey. When it
// continues, the echo goes off again, the prompt comes again, and the
// passphrase typed then is the answer.
func TestAStopAtThePromptPutsTheEchoBackUntilTheProcessContinues(t *testing.T) {
	m, cmd, out := startPromptChild(t)
	pid := cmd.Process.Pid
	if err := syscall.Kill(pid, syscall.SIGTSTP); err != nil {
		t.Fatal(err)
	}
	var ws syscall.WaitStatus
	// WaitStatus.Stopped is false on macOS for a stop by SIGSTOP, so the
	// test reads the status's low byte, 0x7f for any stop (wait(2)).
	if _, err := syscall.Wait4(pid, &ws, syscall.WUNTRACED, nil); err != nil || ws&0xff != 0x7f {
		t.Fatalf("the child did not stop: %#x %v", uint32(ws), err)
	}
	if on, err := pty.Echoes(m); err != nil || !on {
		t.Fatalf("the echo is off while the child is stopped: %v %v", on, err)
	}
	if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	readUntil(t, m, "child: ")
	if on, err := pty.Echoes(m); err != nil || on {
		t.Fatalf("the echo is on after the prompt came again: %v %v", on, err)
	}
	m.Write([]byte("s3cret\n"))
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the child: %v, %q", err, out)
	}
	if got := out.String(); got != "answer: s3cret\n" {
		t.Errorf("the child printed %q", got)
	}
	if on, err := pty.Echoes(m); err != nil || !on {
		t.Errorf("the echo is not back: %v %v", on, err)
	}
}
