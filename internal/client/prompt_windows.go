package client

import (
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// conTTY is a prompt on the Windows console: CONIN$ and CONOUT$, which
// are the console even when stdin and stdout are pipes, as /dev/tty is on
// Unix (learn.microsoft.com, "Console Handles").
//
// It reads key records, not ReadFile's cooked line, for two reasons: a
// stop event can end the wait when the context ends, which a pending
// ReadFile on the console cannot have; and the bound on the line holds
// as the user types. So it edits the line itself (lineEditor), and Read
// gives whole lines, as a cooked Unix terminal does.
type conTTY struct {
	in    windows.Handle
	out   *os.File
	input *winconsole.Input
	dec   winconsole.Decoder
	ed    *lineEditor
	echo  bool

	recs    []winconsole.Record
	typed   []byte // decoded bytes; rest is the part not fed to ed yet
	rest    []byte
	pending []byte // a finished line, with its '\n', that Read gives
	line    []byte // pending's storage, zeroed after each line
}

// openPrompt opens the console. A process with no console (a service,
// or one started detached) cannot open CONIN$.
func openPrompt() (promptTTY, error) {
	in, err := openConsole("CONIN$")
	if err != nil {
		return nil, err
	}
	out, err := openConsole("CONOUT$")
	if err != nil {
		windows.CloseHandle(in)
		return nil, err
	}
	input, err := winconsole.NewInput(in)
	if err != nil {
		windows.CloseHandle(in)
		windows.CloseHandle(out)
		return nil, err
	}
	return &conTTY{
		in:    in,
		out:   os.NewFile(uintptr(out), "CONOUT$"),
		input: input,
		ed:    newLineEditor(promptLineMax),
		echo:  true,
		recs:  make([]winconsole.Record, 64),
		typed: make([]byte, 0, 64*winconsole.MaxBytesPerRecord),
		line:  make([]byte, 0, promptLineMax+1),
	}, nil
}

func openConsole(name string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	// Read and write on both: GetConsoleMode and SetConsoleMode need
	// both on an input handle (learn.microsoft.com, "SetConsoleMode
	// function").
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, fmt.Errorf("%w: opening %s: %w", ErrNoTerminal, name, err)
	}
	return h, nil
}

// Read gives the next line that the user ends with Enter, and '\n'.
func (c *conTTY) Read(p []byte) (int, error) {
	for len(c.pending) == 0 {
		if len(c.rest) == 0 {
			if err := c.fill(); err != nil {
				return 0, err
			}
			continue
		}
		echo, n, done := c.ed.feed(c.rest, nil)
		c.rest = c.rest[n:]
		if c.echo && len(echo) > 0 {
			c.out.Write(echo)
		}
		if done {
			c.line = append(append(c.line[:0], c.ed.line...), '\n')
			c.pending = c.line
			c.ed.reset()
		}
	}
	n := copy(p, c.pending)
	c.pending = c.pending[n:]
	if len(c.pending) == 0 {
		clear(c.line[:cap(c.line)])
	}
	return n, nil
}

// fill waits for key records and decodes them. The records and the
// bytes hold what the user typed, so they are zeroed once used.
func (c *conTTY) fill() error {
	if err := c.input.Wait(); err != nil {
		return err
	}
	n, err := c.input.Read(c.recs)
	clear(c.typed[:cap(c.typed)])
	c.typed, _ = c.dec.Append(c.typed[:0], c.recs[:n])
	c.rest = c.typed
	clear(c.recs)
	return err
}

func (c *conTTY) Write(p []byte) (int, error) { return c.out.Write(p) }

// NoEcho stops the echo, sets the input mode to processed input alone,
// so Ctrl-C is still a signal, and drops what was typed before, as the
// flush form of the termios set does on Unix.
func (c *conTTY) NoEcho() (restore func(), err error) {
	var old uint32
	if err := windows.GetConsoleMode(c.in, &old); err != nil {
		return nil, fmt.Errorf("reading the console's input mode: %w", err)
	}
	if err := windows.SetConsoleMode(c.in, windows.ENABLE_PROCESSED_INPUT); err != nil {
		return nil, fmt.Errorf("setting the console's input mode: %w", err)
	}
	if err := windows.FlushConsoleInputBuffer(c.in); err != nil {
		windows.SetConsoleMode(c.in, old)
		return nil, fmt.Errorf("dropping what was typed before the prompt: %w", err)
	}
	c.echo = false
	return func() {
		c.echo = true
		windows.SetConsoleMode(c.in, old)
	}, nil
}

// Interrupt sets the input's stop event when ctx ends: Wait then returns
// winconsole.ErrStopped, and the caller gives ctx's error. The stop
// func does not wait for a callback that has started, so the callback
// can run while Close runs: Input.Stop and Input.Close exclude each
// other, and a Stop after Close does nothing.
func (c *conTTY) Interrupt(ctx context.Context) (stop func() bool) {
	return context.AfterFunc(ctx, func() { c.input.Stop() })
}

// Close zeroes what is left of the typed text and closes the console
// handles.
func (c *conTTY) Close() error {
	clear(c.typed[:cap(c.typed)])
	clear(c.line[:cap(c.line)])
	c.ed.reset()
	return errors.Join(c.input.Close(), windows.CloseHandle(c.in), c.out.Close())
}
