package terminal

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// utf8CodePage is CP_UTF8 (learn.microsoft.com, "Code Page
// Identifiers").
const utf8CodePage = 65001

// platform is the Windows part of TTY. Windows has no SIGWINCH: a size
// change comes only as a record in the console's input queue, mixed with
// the keys, so the TTY reads records, not bytes
// (docs/plans/gui-and-platforms.md §6.1) [D: Dan, 2026-12-24]. The pump
// reads them while the terminal is raw, and puts the keys in the stage,
// where Read takes them.
type platform struct {
	hin, hout windows.Handle
	input     *winconsole.Input
	stage     *stage
	dec       winconsole.Decoder
	sizes     sizeWatch
	pump      *pump // non-nil while raw

	// What Raw found, for Restore.
	inMode, outMode uint32
	inCP, outCP     uint32
}

// start makes the console input's stop event and the stage. It starts no
// pump: before Raw, a prompt may read the console itself (CONIN$), and a
// pump would take its keys.
func (t *TTY) start() error {
	t.hin = windows.Handle(t.in.Fd())
	t.hout = windows.Handle(t.out.Fd())
	in, err := winconsole.NewInput(t.hin)
	if err != nil {
		return err
	}
	t.input = in
	t.stage = newStage(stageLimit)
	t.sizes = sizeWatch{size: t.Size, signal: t.signalResized}
	t.sizes.cols, t.sizes.rows, _ = t.Size()
	return nil
}

// Raw sets the console for the session, and starts the pump:
//
//   - Input: no echo, no line editing and no Ctrl-C signal, so Ctrl-C
//     goes to the remote shell as a byte; VT input, so the keys come as
//     the escape sequences a Unix terminal sends; window input, so a
//     size change comes as a record. Every other bit stays as it was.
//     term.MakeRaw is not used: it turns window input off.
//   - Output: VT processing, which render needs; no automatic return
//     after the last column, as a VT terminal wraps.
//   - Both code pages UTF-8.
func (t *TTY) Raw() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pump != nil {
		return nil
	}
	if err := windows.GetConsoleMode(t.hin, &t.inMode); err != nil {
		return fmt.Errorf("reading the console's input mode: %w", err)
	}
	if err := windows.GetConsoleMode(t.hout, &t.outMode); err != nil {
		return fmt.Errorf("reading the console's output mode: %w", err)
	}
	var err error
	if t.inCP, err = windows.GetConsoleCP(); err != nil {
		return fmt.Errorf("reading the console's input code page: %w", err)
	}
	if t.outCP, err = windows.GetConsoleOutputCP(); err != nil {
		return fmt.Errorf("reading the console's output code page: %w", err)
	}
	in := t.inMode&^(windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT|windows.ENABLE_PROCESSED_INPUT) |
		windows.ENABLE_VIRTUAL_TERMINAL_INPUT | windows.ENABLE_WINDOW_INPUT
	if err := windows.SetConsoleMode(t.hin, in); err != nil {
		return fmt.Errorf("setting the console's input mode: %w", err)
	}
	out := t.outMode | windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	// An older console refuses DISABLE_NEWLINE_AUTO_RETURN; it can do
	// without, but not without VT processing (learn.microsoft.com,
	// "SetConsoleMode function").
	if err := windows.SetConsoleMode(t.hout, out|windows.DISABLE_NEWLINE_AUTO_RETURN); err != nil {
		if err := windows.SetConsoleMode(t.hout, out); err != nil {
			windows.SetConsoleMode(t.hin, t.inMode)
			return fmt.Errorf("turning on the console's VT processing: %w", err)
		}
	}
	if err := setCodePages(utf8CodePage, utf8CodePage, t.inCP, t.outCP); err != nil {
		t.restoreModes()
		return err
	}
	if err := t.input.Resume(); err != nil {
		t.restoreModes()
		return err
	}
	t.pump = &pump{
		src:     t.input,
		stopSrc: t.input.Stop,
		hangup:  isHangup,
		stage:   t.stage,
		dec:     &t.dec,
		sizes:   &t.sizes,
	}
	t.pump.start()
	return nil
}

// setCodePages sets the input and output code pages that differ from
// what they are.
func setCodePages(in, out, nowIn, nowOut uint32) error {
	if in != nowIn {
		if err := windows.SetConsoleCP(in); err != nil {
			return fmt.Errorf("setting the console's input code page to %d: %w", in, err)
		}
	}
	if out != nowOut {
		if err := windows.SetConsoleOutputCP(out); err != nil {
			return fmt.Errorf("setting the console's output code page to %d: %w", out, err)
		}
	}
	return nil
}

// restoreModes puts back the modes and code pages that Raw found.
func (t *TTY) restoreModes() error {
	return errors.Join(
		wrap("restoring the console's input mode", windows.SetConsoleMode(t.hin, t.inMode)),
		wrap("restoring the console's output mode", windows.SetConsoleMode(t.hout, t.outMode)),
		setCodePages(t.inCP, t.outCP, utf8CodePage, utf8CodePage),
	)
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}

// Restore stops the pump, then puts the console back as Raw found it.
// Keys that the pump staged stay for Read.
func (t *TTY) Restore() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pump == nil {
		return nil
	}
	err := t.pump.halt()
	t.pump = nil
	return errors.Join(err, t.restoreModes())
}

// isRaw says whether Raw is in effect.
func (t *TTY) isRaw() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pump != nil
}

// Close restores the console, and ends a pending Read with io.EOF. It
// does not close in or out.
func (t *TTY) Close() error {
	select {
	case <-t.done:
		return nil
	default:
		close(t.done)
	}
	err := t.Restore()
	t.stage.close()
	return errors.Join(err, t.input.Close())
}

// isHangup says whether err from the console is the console going away:
// its window closed, or its pipe (ConPTY) broke. Read gives these as
// io.EOF, as Unix gives EOF or EIO for a hung-up tty, so the client's
// loop ends the session in the same way.
func isHangup(err error) bool {
	for _, e := range []windows.Errno{
		windows.ERROR_BROKEN_PIPE,
		windows.ERROR_NO_DATA,
		windows.ERROR_HANDLE_EOF,
		windows.ERROR_PIPE_NOT_CONNECTED,
		windows.ERROR_INVALID_HANDLE,
	} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
