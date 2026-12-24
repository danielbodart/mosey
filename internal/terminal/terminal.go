package terminal

import (
	"errors"
	"io"
	"os"
	"sync"

	"golang.org/x/term"

	"github.com/danielbodart/mosey/internal/screen"
)

// Terminal is the user's terminal as the client uses it, so the client's
// tests can drive a session without one.
type Terminal interface {
	io.Reader
	io.Writer
	// Size is the window size in cells. A terminal that does not know says
	// 0, 0, and the caller picks a default.
	Size() (cols, rows int, err error)
	// Resized is signalled whenever the size may have changed (SIGWINCH,
	// or a resize record from the Windows console), or the screen may
	// have been disturbed behind the client's back (SIGCONT after a
	// stop), so the client redraws in full.
	Resized() <-chan struct{}
	// Raw puts the terminal in raw mode for the session; Restore puts it
	// back as it was. Restore is safe to call more than once, and without
	// Raw.
	Raw() error
	Restore() error
}

// ErrNotATerminal is Open's answer when stdin or stdout is not a terminal:
// mosey is interactive, so there is nothing sensible to do with a pipe.
var ErrNotATerminal = errors.New("not a terminal")

// TTY is the process's real terminal. The fields here are the same on
// every platform; platform holds what differs: the saved termios and the
// signals on Unix, the console modes and the record pump on Windows.
type TTY struct {
	in, out *os.File

	mu sync.Mutex
	// typed are keys the user typed while Colors read the terminal's
	// answers, which Read gives before anything else.
	typed []byte

	// The answers to the query that Colors sends, once.
	probed sync.Once
	colors screen.Colors
	found  features

	resized chan struct{}
	done    chan struct{}

	platform
}

// IsTerminal says whether f is a terminal. A main asks it once, as a
// fact about its process: moseygui puts the copy question on its stdin
// only when that is a terminal (docs/spec/ui.md §7.4).
func IsTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// Open takes in and out, which must both be terminals, and starts watching
// for size changes. It leaves the mode alone: Raw is a separate step.
func Open(in, out *os.File) (*TTY, error) {
	if !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return nil, ErrNotATerminal
	}
	t := &TTY{
		in:      in,
		out:     out,
		resized: make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	if err := t.start(); err != nil {
		return nil, err
	}
	return t, nil
}

// signalResized tells the reader of Resized, coalescing: one pending
// signal stands for any number, since the reader asks for the size afresh
// anyway.
func (t *TTY) signalResized() {
	select {
	case t.resized <- struct{}{}:
	default:
	}
}

// Read gives first any keys typed while Colors read, then the terminal.
func (t *TTY) Read(p []byte) (int, error) {
	t.mu.Lock()
	if len(t.typed) > 0 {
		n := copy(p, t.typed)
		t.typed = t.typed[n:]
		t.mu.Unlock()
		return n, nil
	}
	t.mu.Unlock()
	return t.readSome(p)
}

// giveBack keeps keys for Read to give first.
func (t *TTY) giveBack(keys []byte) {
	if len(keys) == 0 {
		return
	}
	t.mu.Lock()
	t.typed = append(t.typed, keys...)
	t.mu.Unlock()
}

func (t *TTY) Write(p []byte) (int, error) { return t.out.Write(p) }

// Size is the window size, from the output side, which is the one the
// user sees.
func (t *TTY) Size() (cols, rows int, err error) {
	return term.GetSize(int(t.out.Fd()))
}

func (t *TTY) Resized() <-chan struct{} { return t.resized }

var _ Terminal = (*TTY)(nil)
