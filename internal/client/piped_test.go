package client

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
)

// fakeRun is a bootstrap.Cmd with no process, as mosey's own SSH is
// (ssh.md §2.3): it copies stdin to stdout in this process, writes one
// line on stderr, and ends when stdin does.
type fakeRun struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	done           chan struct{}
	waits          int
}

func (f *fakeRun) SetStdio(in io.Reader, out, errw io.Writer) {
	f.stdin, f.stdout, f.stderr = in, out, errw
}
func (f *fakeRun) Start() error {
	f.done = make(chan struct{})
	go func() {
		io.Copy(f.stdout, f.stdin)
		io.WriteString(f.stderr, "said\n")
		close(f.done)
	}()
	return nil
}
func (f *fakeRun) Wait() error {
	f.waits++
	<-f.done
	return &exitCode{7}
}
func (f *fakeRun) Run() error             { return errors.New("not used") }
func (f *fakeRun) Signal(os.Signal) error { return nil }
func (f *fakeRun) Pid() int               { return 0 }
func (f *fakeRun) Name() string           { return "fake" }

type exitCode struct{ code int }

func (e *exitCode) Error() string { return "exit" }
func (e *exitCode) ExitCode() int { return e.code }

// A run with no process writes to the pipes in this process, so the
// parent's stdout and stderr read EOF when the run ends, as they do when
// ssh exits, and its exit status reaches reap.
func TestAnInProcessRunsPipesEndWhenTheRunEnds(t *testing.T) {
	f := &fakeRun{}
	p, err := startPiped(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.stdin.Write([]byte("line\n")); err != nil {
		t.Fatal(err)
	}
	p.stdin.Close()
	out, err := io.ReadAll(p.stdout)
	if err != nil || string(out) != "line\n" {
		t.Errorf("stdout %q, %v", out, err)
	}
	said, err := io.ReadAll(p.stderr)
	if err != nil || string(said) != "said\n" {
		t.Errorf("stderr %q, %v", said, err)
	}
	if status := reap(p.cmd, slog.New(slog.DiscardHandler)); status != 7 {
		t.Errorf("status %d", status)
	}
	if f.waits != 1 {
		t.Errorf("the run was waited for %d times", f.waits)
	}
}
