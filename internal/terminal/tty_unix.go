//go:build unix

package terminal

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

// platform is the Unix part of TTY: the termios that Raw saved, and the
// signals that say the size may have changed.
type platform struct {
	saved *term.State // non-nil while raw
	sigs  chan os.Signal
}

// start watches SIGWINCH and SIGCONT for Resized.
func (t *TTY) start() error {
	t.sigs = make(chan os.Signal, 1)
	signal.Notify(t.sigs, syscall.SIGWINCH, syscall.SIGCONT)
	go t.watch()
	return nil
}

// watch turns signals into Resized.
func (t *TTY) watch() {
	for {
		select {
		case <-t.sigs:
			t.signalResized()
		case <-t.done:
			return
		}
	}
}

// Raw puts the input side in raw mode: no echo, no line editing, and no
// signals from the keyboard, so Ctrl-C and Ctrl-Z go to the remote shell
// as bytes.
func (t *TTY) Raw() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.saved != nil {
		return nil
	}
	s, err := term.MakeRaw(int(t.in.Fd()))
	if err != nil {
		return err
	}
	t.saved = s
	return nil
}

// Restore puts the terminal back as Raw found it.
func (t *TTY) Restore() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.saved == nil {
		return nil
	}
	err := term.Restore(int(t.in.Fd()), t.saved)
	t.saved = nil
	return err
}

// isRaw says whether Raw is in effect.
func (t *TTY) isRaw() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.saved != nil
}

// Close restores the terminal and stops watching signals. It does not
// close in or out.
func (t *TTY) Close() error {
	signal.Stop(t.sigs)
	select {
	case <-t.done:
	default:
		close(t.done)
	}
	return t.Restore()
}
