// Command fakegalley stands in for galley in the GUI harness
// (scripts/gui-smoke.sh), for the UI grant (docs/spec/ui.md §3.4): it
// listens on the socket that its first argument names, makes the
// socket's directory 0700 as galley's is, and answers each question with
// its second argument, a galley answer such as ok or cancel. It prints
// each question's line on stdout, so the harness sees what moseygui
// asked. It runs until it is killed.
//
// It is under internal/testkit, so no binary that ships contains it
// (testkit's guard test). It is a program, not a package, because the
// harness starts it beside the real window.
package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: fakegalley SOCKET ANSWER")
		os.Exit(2)
	}
	l, err := listen(os.Args[1])
	if err == nil {
		err = serve(l, os.Args[2])
	}
	fmt.Fprintln(os.Stderr, "fakegalley:", err)
	os.Exit(1)
}

// listen listens on path, in a directory that only this user can open.
func listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("making the socket's directory: %w", err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("making the socket's directory private: %w", err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listening: %w", err)
	}
	return l, nil
}

// serve answers each question on l with answer until l closes.
func serve(l net.Listener, answer string) error {
	var out sync.Mutex
	for {
		c, err := l.Accept()
		if err != nil {
			return fmt.Errorf("accepting: %w", err)
		}
		go func() {
			defer c.Close()
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				return
			}
			out.Lock()
			fmt.Print(line)
			out.Unlock()
			fmt.Fprintf(c, "{\"answer\":%q}\n", answer)
		}()
	}
}
