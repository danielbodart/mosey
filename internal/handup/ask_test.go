package handup

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

// fakeProto listens on a session socket and, for each connection, reads
// the request and writes answers in order, then closes. It returns the
// socket's path and a channel of the requests it read. The directory is
// short, as a unix socket's path must be (108 bytes on Linux, 104 on
// macOS), and t.TempDir's can be longer.
func fakeProto(t *testing.T, answers ...[]byte) (string, <-chan Request) {
	t.Helper()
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
	got := make(chan Request, 1)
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
		r, err := ParseLine(line)
		if err != nil {
			return
		}
		got <- r
		for _, a := range answers {
			if _, err := c.Write(a); err != nil {
				return
			}
		}
	}()
	return path, got
}

func answer(t *testing.T, a Answer) []byte {
	t.Helper()
	b, err := MarshalAnswer(a)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// jump.md §12.1: the command sends its request, waits through started,
// and exits with the status in EXIT.
func TestTheCommandGetsTheStatusInExit(t *testing.T) {
	path, got := fakeProto(t, answer(t, Answer{State: StateStarted}), answer(t, Answer{State: StateExit, Status: 42}))
	want := Request{Destination: "b.example", Session: "work", Dir: "src", Command: "htop"}
	o, err := Ask(context.Background(), path, want)
	if err != nil || o != (Outcome{Status: 42}) {
		t.Fatalf("%+v, %v", o, err)
	}
	if r := <-got; r != want {
		t.Errorf("proto read %+v", r)
	}
}

// ui.md §5.4: proto's first line on each connection is the capabilities
// line. The command skips it and reads the answers after it. The same
// line after an answer is not an answer: the command nests.
func TestTheCommandSkipsTheCapabilitiesLine(t *testing.T) {
	caps, err := uisock.MarshalCapabilities([]string{"https://example.com/catalog"})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := fakeProto(t, caps, answer(t, Answer{State: StateStarted}), answer(t, Answer{State: StateExit, Status: 7}))
	if o, err := Ask(context.Background(), path, Request{Destination: "b"}); err != nil || o != (Outcome{Status: 7}) {
		t.Errorf("after the capabilities line: %+v, %v", o, err)
	}
	path, _ = fakeProto(t, caps, caps)
	if o, _ := Ask(context.Background(), path, Request{Destination: "b"}); o != (Outcome{Nest: true, Reason: ReasonSocket}) {
		t.Errorf("a second capabilities line: %+v", o)
	}
}

// jump.md §12.1: a nest answer gives its reason, for the debug log.
func TestANestAnswerGivesItsReason(t *testing.T) {
	path, _ := fakeProto(t, answer(t, Answer{State: StateNest, Reason: "reason-200"}))
	o, err := Ask(context.Background(), path, Request{Destination: "b"})
	if err != nil || o != (Outcome{Nest: true, Reason: "reason-200"}) {
		t.Fatalf("%+v, %v", o, err)
	}
}

// jump.md §12.1, §12.3: gone is its own outcome, after started.
func TestAGoneAnswerIsGone(t *testing.T) {
	path, _ := fakeProto(t, answer(t, Answer{State: StateStarted}), answer(t, Answer{State: StateGone}))
	if o, err := Ask(context.Background(), path, Request{Destination: "b"}); err != nil || o != (Outcome{Gone: true}) {
		t.Fatalf("%+v, %v", o, err)
	}
}

// jump.md §12.1: a socket that cannot be reached, closes before an
// answer, or answers with something that is not an answer, nests with
// the reason socket.
func TestASocketThatDoesNotAnswerNestsWithReasonSocket(t *testing.T) {
	unreachable := filepath.Join(t.TempDir(), "none.sock")
	closes, _ := fakeProto(t)
	refuses, _ := fakeProto(t, []byte(`{"version":"1.0","error":{"code":"invalid","surfaceId":"","message":"invalid message"}}`+"\n"))
	for name, path := range map[string]string{"unreachable": unreachable, "closes": closes, "refuses": refuses} {
		o, err := Ask(context.Background(), path, Request{Destination: "b"})
		if o != (Outcome{Nest: true, Reason: ReasonSocket}) || err == nil {
			t.Errorf("%s: %+v, %v", name, o, err)
		}
	}
}

// Once the client has taken B, a nested session would be a second one:
// a socket that closes after started is gone, not a nest.
func TestASocketThatClosesAfterStartedIsGone(t *testing.T) {
	path, _ := fakeProto(t, answer(t, Answer{State: StateStarted}))
	if o, _ := Ask(context.Background(), path, Request{Destination: "b"}); o != (Outcome{Gone: true}) {
		t.Fatalf("%+v", o)
	}
}

// jump.md §12.3: the command going (Ctrl+C, a SIGHUP) ends the wait and
// closes the socket, which tells proto.
func TestCancellingTheWaitClosesTheSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "hu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := net.Listen("unix", filepath.Join(dir, "ui.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	started := answer(t, Answer{State: StateStarted})
	ctx, cancel := context.WithCancel(context.Background())
	closed := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			closed <- err
			return
		}
		defer c.Close()
		r := uisock.NewLineReader(c)
		if _, err := r.Next(); err != nil {
			closed <- err
			return
		}
		c.Write(started)
		// The request is in: the command now waits, until it goes.
		cancel()
		_, err = r.Next()
		closed <- err
	}()
	if _, err := Ask(ctx, filepath.Join(dir, "ui.sock"), Request{Destination: "b"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Ask: %v", err)
	}
	if err := <-closed; err == nil {
		t.Error("proto read a line after the command went")
	}
}
