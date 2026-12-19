//go:build linux || darwin

package client

import (
	"os"

	"golang.org/x/sys/unix"
)

// echoOff turns off the echo of the terminal f, as a passphrase prompt
// does, and gives the function that puts the old settings back. The
// change discards what was typed before the prompt (the flush form of the
// set), so text typed ahead never becomes the passphrase.
func echoOff(f *os.File) (restore func(), err error) {
	raw, err := f.SyscallConn()
	if err != nil {
		return nil, err
	}
	var old *unix.Termios
	var ferr error
	// Control, not Fd: Fd would take the file off the poller, and a
	// deadline could then not stop its read.
	if err := raw.Control(func(fd uintptr) {
		if old, ferr = unix.IoctlGetTermios(int(fd), ioctlGetTermios); ferr != nil {
			return
		}
		t := *old
		t.Lflag &^= unix.ECHO | unix.ECHOE | unix.ECHOK | unix.ECHONL
		t.Lflag |= unix.ICANON
		ferr = unix.IoctlSetTermios(int(fd), ioctlSetTermiosFlush, &t)
	}); err != nil {
		return nil, err
	}
	if ferr != nil {
		return nil, ferr
	}
	return func() {
		raw.Control(func(fd uintptr) { unix.IoctlSetTermios(int(fd), ioctlSetTermios, old) })
	}, nil
}
