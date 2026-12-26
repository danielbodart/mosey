package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// MaxSecret bounds one passphrase and one askpass line (ui.md §15,
// ssh.md §4.3.4): the bound of a TextField's value, so a passphrase
// from any prompt fits the same bound.
const MaxSecret = a2ui.MaxFieldText

// ErrNoTerminal is a prompt with no terminal to ask on: this process has
// no controlling terminal (ssh.md §4.3.2).
var ErrNoTerminal = errors.New("there is no terminal to ask on")

// errTooLong is a line over MaxSecret bytes. Its bytes are dropped, not
// cut: a cut passphrase is a wrong one.
var errTooLong = fmt.Errorf("the line is over %d bytes", MaxSecret)

// TTYPassphrase asks for a key file's passphrase on the controlling
// terminal, as ssh does (ssh.md §4.3.2): it writes prompt to /dev/tty
// (the console, CONIN$ and CONOUT$, on Windows), turns echo off, reads
// one line, and puts the echo back. ssh asks there and not on stdin
// [ssh: checked black-box, OpenSSH 10.6p2: with stdin from /dev/null,
// ssh still asks on the terminal]. The read buffer is
// zeroed before it returns; the caller zeroes the passphrase. An end of
// input gives an empty passphrase, which declines the key. When ctx ends,
// the read stops.
func TTYPassphrase(ctx context.Context, prompt string) ([]byte, error) {
	return ttyPassphrase(ctx, openPrompt, prompt)
}

// promptTTY is the terminal a prompt asks on: /dev/tty on Unix
// (prompt_file.go), the console on Windows (prompt_windows.go). Read
// gives whole lines, each ended by '\n', as a cooked terminal does.
type promptTTY interface {
	io.ReadWriteCloser
	// NoEcho turns off the echo of what is typed, and drops what was
	// typed before it, so text typed ahead never becomes the
	// passphrase. restore puts the echo back.
	NoEcho() (restore func(), err error)
	// Interrupt makes a pending or later Read stop with an error when
	// ctx ends. The terminal stays open, so the echo can still be put
	// back.
	Interrupt(ctx context.Context) (stop func() bool)
}

// TTYAsk puts a question on the controlling terminal and reads one line
// with echo, at most maxAnswer bytes of it counted: AddKeysToAgent's ask
// (ssh.md §4.3.3). It reads /dev/tty (the console on Windows), not
// stdin, so it never takes the data that a pipe gives a remote command.
func TTYAsk(ctx context.Context, question string) (string, error) {
	f, err := openPrompt()
	if err != nil {
		return "", err
	}
	defer f.Close()
	stop := f.Interrupt(ctx)
	defer stop()
	if _, err := io.WriteString(f, question); err != nil {
		return "", err
	}
	line, err := readLine(f, maxAnswer)
	defer clear(line)
	if errors.Is(err, errTooLong) {
		err = nil // as AskLine: the bytes past the bound are not counted
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", ctxErr(ctx, err)
	}
	return string(line), nil
}

func ttyPassphrase(ctx context.Context, open func() (promptTTY, error), prompt string) ([]byte, error) {
	f, err := open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	g := &echoGuard{f: f}
	if err := g.off(); err != nil {
		return nil, fmt.Errorf("turning off the echo of the terminal: %w", err)
	}
	// After the read stops, and before the close: the user's terminal
	// gets its echo back on every path.
	defer g.on()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := f.Interrupt(ctx)
	defer stop()
	// A signal puts the echo back before it acts, as readpassphrase(3)
	// does (guardSignals). It runs before g.on above, so no turn of the
	// echo comes after the last restore.
	defer guardSignals(g, func() error {
		_, err := io.WriteString(f, prompt)
		return err
	}, cancel)()
	if _, err := io.WriteString(f, prompt); err != nil {
		return nil, err
	}
	line, err := readLine(f, MaxSecret)
	// The newline that the user typed was not echoed.
	io.WriteString(f, "\n")
	if errors.Is(err, io.EOF) {
		clear(line)
		return []byte{}, nil
	}
	if err != nil {
		clear(line)
		return nil, ctxErr(ctx, err)
	}
	return line, nil
}

// echoGuard turns the echo of a prompt's terminal off and on, from the
// goroutine that prompts and from guardSignals'.
type echoGuard struct {
	f       promptTTY
	mu      sync.Mutex
	restore func()
}

// off turns the echo off, unless it is off.
func (g *echoGuard) off() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.restore != nil {
		return nil
	}
	restore, err := g.f.NoEcho()
	if err != nil {
		return err
	}
	g.restore = restore
	return nil
}

// on puts the echo back, unless it is on.
func (g *echoGuard) on() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.restore != nil {
		g.restore()
		g.restore = nil
	}
}

func ctxErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// readLine reads one line from r into a buffer of max+1 bytes, and gives a
// copy of the line without its end: \n, or \r\n. The buffer is zeroed
// before it returns, so the only copy is the one the caller gets. A line
// over max bytes is read to its end and gives errTooLong with the first
// max bytes. An end of input gives what was read with io.EOF.
func readLine(r io.Reader, max int) ([]byte, error) {
	buf := make([]byte, max+1)
	defer clear(buf)
	n, long := 0, false
	for {
		if n == len(buf) {
			// Over the bound: drop the rest of the line.
			long, n = true, max
		}
		m, err := r.Read(buf[n:])
		if i := bytes.IndexByte(buf[n:n+m], '\n'); i >= 0 {
			line := bytes.TrimSuffix(buf[:n+i], []byte{'\r'})
			if long {
				return bytes.Clone(buf[:max]), errTooLong
			}
			return bytes.Clone(line), nil
		}
		n += m
		if err != nil {
			if long {
				return bytes.Clone(buf[:max]), errTooLong
			}
			return bytes.Clone(buf[:n]), err
		}
	}
}
