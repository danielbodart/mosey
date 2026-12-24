//go:build linux || darwin

package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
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
