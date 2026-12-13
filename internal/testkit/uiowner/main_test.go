package main

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// TestTheOwnerRelaysLinesBothWaysAndClosesWhenItsInputEnds plays proto
// on a socket of its own: it reads the owner's line, answers with an
// action line, and sees the connection end when the owner's input ends.
// Each step waits on the one before it through the pipes, never on time.
func TestTheOwnerRelaysLinesBothWaysAndClosesWhenItsInputEnds(t *testing.T) {
	path := filepath.Join(shortDir(t), "ui.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run(path, inR, outW)
		outW.Close()
	}()

	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	proto := bufio.NewReader(c)

	const create = `{"version":"1.0","createSurface":{"surfaceId":"s"}}` + "\n"
	go inW.Write([]byte(create))
	if got, err := proto.ReadString('\n'); err != nil || got != create {
		t.Fatalf("proto read %q, %v", got, err)
	}

	const action = `{"version":"1.0","action":{"name":"open"}}` + "\n"
	if _, err := c.Write([]byte(action)); err != nil {
		t.Fatal(err)
	}
	if got, err := bufio.NewReader(outR).ReadString('\n'); err != nil || got != action {
		t.Fatalf("the owner printed %q, %v", got, err)
	}

	inW.Close()
	if _, err := proto.ReadString('\n'); err != io.EOF {
		t.Fatalf("after the owner's input ended, proto read %v, not EOF", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestTheOwnerFailsWithNoSocket(t *testing.T) {
	err := run(filepath.Join(t.TempDir(), "none"), nil, io.Discard)
	if err == nil {
		t.Fatal("run connected to a socket that is not there")
	}
}

// shortDir is a private directory under /tmp, not $TMPDIR: on macOS
// $TMPDIR is long enough that the socket's path would not fit in
// sun_path (server.md §10 [M]).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "uio")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}
