//go:build !windows

package client

import (
	"context"
	"fmt"
	"os"
	"time"
)

// filePrompt is a prompt on a terminal file: /dev/tty, in the cooked
// mode the user's shell left it in, so the terminal edits the line.
type filePrompt struct{ *os.File }

// openPrompt opens the controlling terminal.
func openPrompt() (promptTTY, error) { return fileOpener(openTTY)() }

func openTTY() (*os.File, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoTerminal, err)
	}
	return f, nil
}

// fileOpener makes a prompt of each file that open gives.
func fileOpener(open func() (*os.File, error)) func() (promptTTY, error) {
	return func() (promptTTY, error) {
		f, err := open()
		if err != nil {
			return nil, err
		}
		return filePrompt{f}, nil
	}
}

func (f filePrompt) NoEcho() (restore func(), err error) { return echoOff(f.File) }

// Interrupt sets a deadline in the past when ctx ends, which a terminal
// on the poller takes.
func (f filePrompt) Interrupt(ctx context.Context) (stop func() bool) {
	return context.AfterFunc(ctx, func() { f.SetReadDeadline(time.Unix(1, 0)) })
}
