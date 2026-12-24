package agent

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// testPipe is a pipe name of this test alone.
func testPipe(t *testing.T) string {
	return `\\.\pipe\mosey-agent-test-` + strconv.Itoa(windows.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// A missing pipe is no agent, as ssh-add takes it
// [M: OpenSSH_for_Windows_9.5p2, 2026-12-24].
func TestAMissingPipeIsNotExist(t *testing.T) {
	_, err := DialPath(context.Background(), testPipe(t))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v", err)
	}
}

// The connection carries bytes both ways, and a read deadline ends a
// blocked Read, which the overlapped handle allows.
func TestAPipeIsAConnWithDeadlines(t *testing.T) {
	name := testPipe(t)
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := windows.CreateNamedPipe(p, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(srv)
	done := make(chan error, 1)
	go func() {
		if err := windows.ConnectNamedPipe(srv, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			done <- err
			return
		}
		buf := make([]byte, 4)
		var n uint32
		if err := windows.ReadFile(srv, buf, &n, nil); err != nil {
			done <- err
			return
		}
		done <- windows.WriteFile(srv, buf[:n], &n, nil)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialPath(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := c.Read(buf); err != nil || string(buf) != "ping" {
		t.Fatalf("read %q, %v", buf, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := c.Read(buf); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("a read past the deadline gave %v", err)
	}
}

// A pipe with no free instance is tried again until ctx ends.
func TestABusyPipeIsTriedUntilTheContextEnds(t *testing.T) {
	name := testPipe(t)
	p, _ := windows.UTF16PtrFromString(name)
	srv, err := windows.CreateNamedPipe(p, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(srv)
	first, err := DialPath(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := DialPath(ctx, name); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}
