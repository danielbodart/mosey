// Command uiowner is a test owner on the session socket (docs/spec/ui.md
// §5, §16): it connects to the socket that its one argument names, the
// shell's $MOSEY_UI, writes each line of its stdin to it, and prints
// each line that it reads from it: first proto's capabilities line
// (ui.md §5.4), then the answers and the actions. The harness looks for
// its lines by name, so the first line is no problem. When stdin ends it
// closes the connection and exits, so the surfaces that it made go (ui.md §5.5).
//
// The harness (scripts/gui-smoke.sh) builds it and types it into a
// session's shell, with a FIFO as stdin: it writes the A2UI lines into
// the FIFO, waits on stdout for the action lines that a click gives, and
// closes the FIFO to end the owner. It holds no check of its own: a line
// goes as it is, so a test can send a bad line too, and proto's error
// line shows on stdout.
//
// It is under internal/testkit, so no binary that ships contains it
// (testkit's guard test). It is a program, not a package, because the
// harness runs it inside a real session, where the socket is.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/danielbodart/mosey/internal/uisock"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: uiowner SOCKET < LINES")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "uiowner:", err)
		os.Exit(1)
	}
}

// run is the owner on the socket at path: in's lines go to it, and its
// lines go to out, each as it comes, until in ends. Then run closes the
// connection, waits until the copy to out has ended, and returns.
func run(path string, in io.Reader, out io.Writer) error {
	c, err := net.Dial("unix", path)
	if err != nil {
		return fmt.Errorf("connecting to the session socket: %w", err)
	}
	read := make(chan error, 1)
	go func() { read <- copyLines(out, c) }()
	_, werr := io.Copy(c, in)
	// A full close, not a half close: proto ends the connection, and its
	// surfaces with it, only when the owner is gone (ui.md §5.5).
	cerr := c.Close()
	rerr := <-read
	if errors.Is(rerr, net.ErrClosed) {
		rerr = nil
	}
	if werr != nil {
		return fmt.Errorf("writing to the session socket: %w", werr)
	}
	if cerr != nil {
		return fmt.Errorf("closing the session socket: %w", cerr)
	}
	if rerr != nil {
		return fmt.Errorf("reading the session socket: %w", rerr)
	}
	return nil
}

// copyLines copies each whole line of r to w as it comes, so that the
// harness that waits on w sees an action line at once.
func copyLines(w io.Writer, r io.Reader) error {
	lines := uisock.NewLineReader(bufio.NewReader(r))
	for {
		line, err := lines.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if _, err := w.Write(line); err != nil {
			return err
		}
	}
}
