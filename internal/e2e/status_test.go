//go:build linux

package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/netsim"
)

// startStatusSession is startSimSession over a lossy network with a client
// whose terminal did or did not answer the program-status probe
// (bootstrap.md §6.2.1).
func startStatusSession(t *testing.T, takesStatus bool) *simSession {
	sh := newShell()
	n := newSimNet(t, netsim.HotelWifi())
	ctx, cancel := context.WithCancel(context.Background())
	cctx, quit := context.WithCancel(ctx)
	s := &simSession{
		t:       t,
		profile: "hotel-wifi",
		user:    &userTerminal{keys: make(chan []byte), resized: make(chan struct{})},
		term:    sh,
		prog:    sh,
		cc:      n.cc,
		quit:    quit,
		cancel:  cancel,
	}
	s.server = n.serveWith(t, ctx, sh, nil)
	s.client = n.connectWith(cctx, s.user, func(c *client.Session) { c.Capabilities.ProgramStatus = takesStatus })
	t.Cleanup(s.end)
	return s
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// A program in the session reports its status with OSC 7501, and the
// user's terminal, which answered the probe, receives the same record,
// written again by the client from the fields, over a lossy network
// (screen.md §4.11, §8.4 item 7a). A forged report and an oversized one
// change nothing; bidi controls are dropped; the client's exit clears
// what it wrote.
func TestAProgramsStatusReachesATerminalThatAnsweredTheProbe(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		s := startStatusSession(t, true)
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		say := func(b string) {
			s.prog.mu.Lock()
			s.prog.print(b)
			s.prog.mu.Unlock()
		}
		// BEL-terminated, pairs out of order, a key the protocol does not
		// know, and a bidi override in the title.
		say("\x1b]7501;app=cargo:progress=42:state=working:future=1:title=" + b64("Bu‮ild") + "\a" + "one$ ")
		want := "\x1b]7501;state=working:progress=42:app=cargo:title=" + b64("Build") + "\x1b\\"
		s.wait("the working record", func() bool { return bytes.Contains(s.user.bytes(), []byte(want)) })
		at := len(s.user.bytes())

		// A control character in the message, and a message over the
		// protocol's 2048 bytes: each is discarded whole, and the record
		// stays as it was.
		say("\x1b]7501;state=error:msg=" + b64("a\x1b[2Jb") + "\x1b\\")
		say("\x1b]7501;state=error:msg=" + b64(strings.Repeat("m", 2049)) + "\x1b\\")
		say("\x1b]7501;state=blocked:id=build:kind=permission:msg=" + b64("May I?") + "\x1b\\two$ ")
		blocked := "\x1b]7501;state=blocked:id=build:kind=permission:msg=" + b64("May I?") + "\x1b\\"
		s.wait("the blocked record", func() bool { return bytes.Contains(s.user.bytes()[at:], []byte(blocked)) })
		if after := s.user.bytes()[at:]; bytes.Contains(after, []byte("state=error")) {
			t.Fatalf("a discarded report reached the user's terminal: %q", after)
		}

		// The program clears its own record.
		at = len(s.user.bytes())
		say("\x1b]7501;state=clear:id=build\x1b\\three$ ")
		s.wait("the clear", func() bool {
			return bytes.Contains(s.user.bytes()[at:], []byte("\x1b]7501;state=clear:id=build\x1b\\"))
		})

		s.exit()
		b := s.user.bytes()
		if last := bytes.LastIndex(b, []byte("\x1b]7501;state=clear\x1b\\")); last < bytes.LastIndex(b, []byte(want)) {
			t.Fatalf("the client left the program's status on the terminal: %q", b[max(0, len(b)-200):])
		}
	})
}

// A terminal that did not answer the probe receives no program status at
// all, on any frame or on exit (screen.md §8.4 item 7a).
func TestATerminalThatDidNotAnswerTheProbeReceivesNoStatus(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		s := startStatusSession(t, false)
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		s.prog.mu.Lock()
		s.prog.print("\x1b]7501;state=working:app=cargo\x1b\\done$ ")
		s.prog.mu.Unlock()
		s.wait("the next prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("done$")) })
		s.exit()
		if b := s.user.bytes(); bytes.Contains(b, []byte("7501")) {
			t.Fatalf("a terminal without the protocol received %q", b)
		}
	})
}

// The real client asks the user's terminal for program status with its
// colour query, and a program in the session that reports its status
// reaches a terminal that answered, and is cleared when the client exits;
// a terminal that did not answer receives none (bootstrap.md §6.2.1,
// screen.md §8.4 item 7a). The whole path, with no sshd: the line, the
// spawner, proto and the emu role.
func TestTheRealClientPassesStatusOnlyToATerminalThatAnsweredTheProbe(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")
	report := []string{"printf", "'\\033]7501;state=working:app=cargo:progress=7\\007';", "echo", "reported-$((6*7))"}
	record := "\x1b]7501;state=working:progress=7:app=cargo\x1b\\"

	takes := &screenLog{colors: "\x1b]7501;?\x1b\\"}
	c := startLocalOn(t, takes, true, m.home, "a client on a terminal with program status", mosey, m, "", nil, report...)
	c.shows("reported-42")
	if st := c.exits(); st != 0 {
		t.Errorf("the client exited %d", st)
	}
	out := takes.String()
	at := strings.Index(out, record)
	if at < 0 {
		t.Fatalf("the program's status did not reach the terminal: %q", out[max(0, len(out)-400):])
	}
	if !strings.Contains(out[at:], "\x1b]7501;state=clear\x1b\\") {
		t.Fatalf("the client left the program's status on the terminal: %q", out[at:])
	}

	silent := &screenLog{}
	c = startLocalOn(t, silent, true, m.home, "a client on a terminal without program status", mosey, m, "", nil, report...)
	c.shows("reported-42")
	if st := c.exits(); st != 0 {
		t.Errorf("the client exited %d", st)
	}
	if out := silent.String(); strings.Contains(out, "7501;state") {
		t.Fatalf("a terminal that did not answer the probe received program status: %q", out)
	}
}
