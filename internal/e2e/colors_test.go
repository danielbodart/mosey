//go:build linux

package e2e

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// asker is a program that asks its terminal for colours, as vim does to
// choose a light or a dark scheme, and keeps what it reads. It never
// echoes: an echoed answer would be a colour set, not a colour asked.
type asker struct {
	out  chan []byte
	once sync.Once
	mu   sync.Mutex
	in   []byte
}

func newAsker() *asker {
	a := &asker{out: make(chan []byte, 16)}
	a.out <- []byte("ready ")
	return a
}

func (a *asker) Read(p []byte) (int, error) {
	b, ok := <-a.out
	if !ok {
		return 0, io.EOF
	}
	return copy(p, b), nil
}

func (a *asker) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.in = append(a.in, p...)
	return len(p), nil
}

func (a *asker) Resize(cols, rows int) error { return nil }
func (a *asker) EchoOff() (bool, error)      { return false, nil }
func (a *asker) Close() error {
	a.once.Do(func() { close(a.out) })
	return nil
}

// background asks for the background colour (OSC 11) and returns the
// answer, once everything the question set going has settled.
func (a *asker) background(t *testing.T) string {
	t.Helper()
	a.mu.Lock()
	a.in = nil
	a.mu.Unlock()
	a.out <- []byte("\x1b]11;?\x1b\\")
	for deadline := time.Now().Add(time.Minute); ; {
		synctest.Wait()
		a.mu.Lock()
		got := string(a.in)
		a.mu.Unlock()
		if strings.HasSuffix(got, "\x1b\\") {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("no answer to OSC 11 after a virtual minute: %q", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A session has one client at a time, and a program asking for the
// terminal's colours is told the attached client's (G7, server.md §3.6):
//   - the first client's colours, from its credential;
//   - a resume that is minted but never connects changes nothing;
//   - a client that takes the session over brings its own colours, and the
//     next question is answered with them.
func TestAProgramIsToldTheColoursOfTheClientAttachedNow(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		dark := screen.Colors{Background: screen.RGB(0x1e, 0x1e, 0x1e)}
		light := screen.Colors{Background: screen.RGB(0xfa, 0xfa, 0xfa)}
		var mu sync.Mutex
		colors := map[[8]byte]screen.Colors{}
		set := func(id [8]byte, c screen.Colors) {
			mu.Lock()
			defer mu.Unlock()
			colors[id] = c
		}

		n := newSimNet(t, netsim.LAN())
		set(n.cred.ID, dark)
		prog := newAsker()
		ctx, cancel := context.WithCancel(context.Background())
		served := n.serveWith(t, ctx, prog, func(s *server.Session) {
			s.Colors = func(id [8]byte) (screen.Colors, bool) {
				mu.Lock()
				defer mu.Unlock()
				c, ok := colors[id]
				return c, ok
			}
		})

		first := &party{t: t, name: "first", user: newUser()}
		fctx, leave := context.WithCancel(context.Background())
		first.leave = leave
		first.done = n.connect(fctx, first.user)
		first.sees("ready")
		if got := prog.background(t); got != "\x1b]11;rgb:1e1e/1e1e/1e1e\x1b\\" {
			t.Fatalf("with the first client attached, OSC 11 answered %q", got)
		}

		phone := n.device(t, "phone", phoneAddr)
		set(phone.cred.ID, light)
		if got := prog.background(t); got != "\x1b]11;rgb:1e1e/1e1e/1e1e\x1b\\" {
			t.Fatalf("a resume that never connected changed the answer to %q", got)
		}

		laptop := n.device(t, "laptop", laptopAddr)
		set(laptop.cred.ID, light)
		lctx, lleave := context.WithCancel(context.Background())
		second := &party{t: t, name: "laptop", user: newUser(), leave: lleave}
		second.done = n.resume(lctx, laptop, second.user)
		var taken *client.TakenOverError
		if err := first.ends(); !errors.As(err, &taken) {
			t.Fatalf("the first client ended with %v, not taken over", err)
		}
		second.sees("ready")
		if got := prog.background(t); got != "\x1b]11;rgb:fafa/fafa/fafa\x1b\\" {
			t.Fatalf("after the laptop took the session over, OSC 11 answered %q", got)
		}
		second.leave()
		second.ends()
		cancel()
		prog.Close()
		<-served
		leave()
		close(first.user.keys)
		close(second.user.keys)
	})
}
