package app

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/uisock"
	"github.com/danielbodart/mosey/internal/userenv"
)

// sessionSocket is a fake proto on a session socket: it reads one request
// and writes the capabilities line and the answers in order, then
// closes, as proto's first line is the capabilities line (ui.md §5.4).
// The requests it read come on the channel. The directory is short, as a
// unix socket's path must be.
func sessionSocket(t *testing.T, answers ...handup.Answer) (userenv.UI, <-chan handup.Request) {
	t.Helper()
	caps, err := uisock.MarshalCapabilities([]string{"https://example.com/catalog"})
	if err != nil {
		t.Fatal(err)
	}
	lines := [][]byte{caps}
	for _, a := range answers {
		b, err := handup.MarshalAnswer(a)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, b)
	}
	dir, err := os.MkdirTemp("", "hu")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "ui.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan handup.Request, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line, err := uisock.NewLineReader(c).Next()
		if err != nil {
			return
		}
		r, err := handup.ParseLine(line)
		if err != nil {
			return
		}
		got <- r
		for _, b := range lines {
			if _, err := c.Write(b); err != nil {
				return
			}
		}
	}()
	return userenv.UI{Socket: path}, got
}

// tryHandUp parses args and runs handUp with ui, as runClient does, with
// a log at debug level. It returns what handUp returned, stderr, and the
// log.
func tryHandUp(t *testing.T, ui userenv.UI, args ...string) (status int, done bool, stderr, log string) {
	t.Helper()
	return tryHandUpCtx(t, context.Background(), ui, args...)
}

// tryHandUpCtx is tryHandUp with ctx.
func tryHandUpCtx(t *testing.T, ctx context.Context, ui userenv.UI, args ...string) (status int, done bool, stderr, log string) {
	t.Helper()
	c, err := parseArgs(args, origin{wd: "/home/u"})
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	var errOut, logOut bytes.Buffer
	l := slog.New(slog.NewTextHandler(&logOut, &slog.HandlerOptions{Level: slog.LevelDebug}))
	status, done = handUp(ctx, c, ui, &errOut, l)
	return status, done, errOut.String(), logOut.String()
}

// bootstrap.md's exit table: a signal while the command waits ends it
// with 0 and nothing on stderr, as a client that detaches on a signal
// does. Here the signal comes after started, and the socket stays open.
func TestASignalWhileWaitingExitsZeroAndPrintsNothing(t *testing.T) {
	dir, err := os.MkdirTemp("", "hu")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "ui.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan struct{})
	go func() {
		defer close(served)
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if _, err := uisock.NewLineReader(c).Next(); err != nil {
			return
		}
		b, err := handup.MarshalAnswer(handup.Answer{State: handup.StateStarted})
		if err != nil {
			return
		}
		if _, err := c.Write(b); err != nil {
			return
		}
		// The signal comes now. The command closes the socket, which
		// ends this read.
		cancel()
		_, _ = c.Read(make([]byte, 1))
	}()
	status, done, stderr, _ := tryHandUpCtx(t, ctx, userenv.UI{Socket: path}, "b")
	if !done || status != 0 || stderr != "" {
		t.Errorf("done %v, status %d, stderr %q", done, status, stderr)
	}
	<-served
}

// jump.md §15, §16 decision 3: hand-up is an optimisation, so a nest
// answer prints nothing. The command runs nested, and the reason goes to
// the debug log.
func TestANestedFallbackPrintsNothingOnStderr(t *testing.T) {
	for _, reason := range []string{handup.ReasonNoClient, "unknown-host-key", "reason-99"} {
		ui, _ := sessionSocket(t, handup.Answer{State: handup.StateNest, Reason: reason})
		_, done, stderr, log := tryHandUp(t, ui, "b.example")
		if done || stderr != "" {
			t.Errorf("%s: done %v, stderr %q", reason, done, stderr)
		}
		if !strings.Contains(log, "level=DEBUG") || !strings.Contains(log, "reason="+reason) {
			t.Errorf("%s: the debug log has %q", reason, log)
		}
	}
}

// jump.md §12.1: the command waits through started, then exits with B's
// status, and prints nothing.
func TestTheCommandExitsWithTheStatusInExit(t *testing.T) {
	ui, got := sessionSocket(t,
		handup.Answer{State: handup.StateStarted},
		handup.Answer{State: handup.StateExit, Status: 130})
	status, done, stderr, _ := tryHandUp(t, ui, "-s", "work", "-dir", "src", "dan@b.example", "htop", "-d", "5")
	if !done || status != 130 || stderr != "" {
		t.Errorf("done %v, status %d, stderr %q", done, status, stderr)
	}
	want := handup.Request{Destination: "dan@b.example", Session: "work", Dir: "src", Command: "htop -d 5"}
	if r := <-got; r != want {
		t.Errorf("the request is %+v, want %+v", r, want)
	}
}

// jump.md §12.1: -new and -type are carried.
func TestTheRequestCarriesNewAndType(t *testing.T) {
	ui, got := sessionSocket(t, handup.Answer{State: handup.StateExit})
	if status, done, _, _ := tryHandUp(t, ui, "-new", "-type", "make\ttest", "b"); !done || status != 0 {
		t.Errorf("done %v, status %d", done, status)
	}
	if r := <-got; r != (handup.Request{Destination: "b", New: true, Type: "make\ttest"}) {
		t.Errorf("the request is %+v", r)
	}
}

// jump.md §12.1: gone prints its one line and exits 1. It is the only
// line hand-up prints.
func TestGonePrintsOnlyTheGoneLine(t *testing.T) {
	ui, _ := sessionSocket(t, handup.Answer{State: handup.StateStarted}, handup.Answer{State: handup.StateGone})
	status, done, stderr, _ := tryHandUp(t, ui, "b")
	if !done || status != 1 || stderr != goneLine+"\n" {
		t.Errorf("done %v, status %d, stderr %q", done, status, stderr)
	}
}

// jump.md §12.1: a flag or option that hand-up does not carry makes the
// command nest without asking, silently, with the reason option in the
// debug log.
func TestAnOptionThatHandupDoesNotCarryNestsSilently(t *testing.T) {
	for _, args := range [][]string{
		{"-A", "b"},
		{"-a", "b"},
		{"-remote", "/opt/mosey", "b"},
		{"-upload", "no", "b"},
		{"-predict", "adaptive", "b"},
		{"-J", "c", "b"},
		{"--", "-p", "2222", "b"},
		{"--", "-o", "ProxyCommand=nc %h %p", "b"},
	} {
		ui, got := sessionSocket(t, handup.Answer{State: handup.StateExit})
		_, done, stderr, log := tryHandUp(t, ui, args...)
		if done || stderr != "" {
			t.Errorf("%q: done %v, stderr %q", args, done, stderr)
		}
		if !strings.Contains(log, "level=DEBUG") || !strings.Contains(log, "reason="+handup.ReasonOption) {
			t.Errorf("%q: the debug log has %q", args, log)
		}
		select {
		case r := <-got:
			t.Errorf("%q: the client was asked for %+v", args, r)
		default:
		}
	}
}

// jump.md §12.1: a session socket that cannot be reached, or that closes
// before it answers, nests silently with the reason socket in the debug
// log.
func TestAnUnreachableSocketNestsSilentlyWithReasonSocket(t *testing.T) {
	closes, _ := sessionSocket(t)
	for name, ui := range map[string]userenv.UI{
		"unreachable": {Socket: filepath.Join(t.TempDir(), "none.sock")},
		"closes":      closes,
	} {
		_, done, stderr, log := tryHandUp(t, ui, "b")
		if done || stderr != "" {
			t.Errorf("%s: done %v, stderr %q", name, done, stderr)
		}
		if !strings.Contains(log, "level=DEBUG") || !strings.Contains(log, "reason="+handup.ReasonSocket) {
			t.Errorf("%s: the debug log has %q", name, log)
		}
	}
}

// jump.md §12.1: hand-up applies only with MOSEY_UI, to a DESTINATION
// that was typed and is not this machine, and not for -list or -kill.
// Otherwise the command neither asks nor logs a reason.
func TestHandupAppliesOnlyToATypedRemoteDestination(t *testing.T) {
	ui, got := sessionSocket(t, handup.Answer{State: handup.StateExit})
	for _, c := range []struct {
		ui   userenv.UI
		args []string
	}{
		{userenv.UI{}, []string{"b"}},
		{ui, nil},
		{ui, []string{"localhost"}},
		{ui, []string{"-s", "work"}},
		{ui, []string{"-list", "b"}},
		{ui, []string{"-kill", "work", "b"}},
	} {
		_, done, stderr, log := tryHandUp(t, c.ui, c.args...)
		if done || stderr != "" || log != "" {
			t.Errorf("%q: done %v, stderr %q, log %q", c.args, done, stderr, log)
		}
	}
	select {
	case r := <-got:
		t.Errorf("the client was asked for %+v", r)
	default:
	}
	// MOSEY_FROM's host is not typed: a new window opened from a tab
	// does not hand up.
	c, err := parseArgs(nil, origin{wd: "/home/u", from: "file://blade/home/u/x", leader: true, hostname: "desk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := handupRequest(c, ui); ok || c.ssh.Destination != "blade" {
		t.Errorf("MOSEY_FROM's %q is handed up", c.ssh.Destination)
	}
}
