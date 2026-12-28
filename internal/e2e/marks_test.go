//go:build linux

package e2e

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// mosey's own termprops, exactly as docs/spec/screen.md §8.8 gives them.
const (
	markRemote  = "\x1b]666;vte.ext.mosey.remote=dan@blade\x1b\\"
	markRoot    = "\x1b]666;vte.ext.mosey.root=1\x1b\\"
	unmarkRoot  = "\x1b]666;vte.ext.mosey.root\x1b\\"
	unmarkMosey = "\x1b]666;vte.ext.mosey.\x1b\\"
)

// startMarkedSession is startSimSession with the client marking the
// terminal remote with remote ("" for a session on this machine), and the
// server's Session handed back, so the test can play the spawner's root
// measurement (server.md §2.9) without being root.
func startMarkedSession(t *testing.T, remote string) (*simSession, *server.Session) {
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
	var sess *server.Session
	s.server = n.serveWith(t, ctx, sh, func(ss *server.Session) { sess = ss })
	s.client = n.connectWith(cctx, s.user, func(c *client.Session) { c.Remote = remote })
	t.Cleanup(s.end)
	return s, sess
}

// The tab's marks end to end over a lossy network (screen.md §8.8): the
// remote mark is the client's own, set on the first frame; root follows
// the server's measurement or a printed claim; a far-side program
// printing mosey's termprops, or a container mark, never hides a
// measured root; and the client's exit unsets both.
func TestTheTabIsMarkedRemoteAndRootOnlyFromWhatMoseyKnows(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		s, sess := startMarkedSession(t, "dan@blade")
		s.wait("prompt and the remote mark", func() bool {
			b := s.user.bytes()
			return bytes.Contains(b, []byte("$")) && bytes.Contains(b, []byte(markRemote))
		})
		say := func(b string) {
			s.prog.mu.Lock()
			s.prog.print(b)
			s.prog.mu.Unlock()
		}
		// A program printing the root mark is a claim: it can only add
		// red, and its own clear takes the red away again
		// [D: Dan, 2026-12-28].
		say("\x1b]666;vte.ext.mosey.root=1\x1b\\forged$ ")
		s.wait("the claimed root mark", func() bool { return bytes.Contains(s.user.bytes(), []byte(markRoot)) })
		claimed := len(s.user.bytes())
		say("\x1b]666;vte.ext.mosey.root\x1b\\cleared$ ")
		s.wait("the claim cleared", func() bool { return bytes.Contains(s.user.bytes()[claimed:], []byte(unmarkRoot)) })
		// sudo: the spawner measures root, and the tab goes red.
		sess.SetRoot(true)
		s.wait("the root mark", func() bool { return bytes.Contains(s.user.bytes(), []byte(markRoot)) })
		rooted := len(s.user.bytes())
		// The far side tries to hide it, by unsetting mosey's marks and by
		// setting a container mark: the container mark arrives, and root
		// is still set.
		say("\x1b]666;vte.ext.mosey.root;vte.ext.mosey.\x1b\\\x1b]666;vte.container.name=box\x1b\\hidden$ ")
		s.wait("the container mark", func() bool {
			return bytes.Contains(s.user.bytes()[rooted:], []byte("vte.container.name=box"))
		})
		if after := s.user.bytes()[rooted:]; bytes.Contains(after, []byte(unmarkRoot)) || bytes.Contains(after, []byte(unmarkMosey)) {
			t.Fatalf("printed output unset the root mark: %q", after)
		}
		// sudo ended.
		sess.SetRoot(false)
		s.wait("root unset", func() bool { return bytes.Contains(s.user.bytes()[rooted:], []byte(unmarkRoot)) })
		s.exit()
		b := s.user.bytes()
		if bytes.Count(b, []byte(markRemote)) != 1 {
			t.Errorf("the remote mark was written %d times", bytes.Count(b, []byte(markRemote)))
		}
		if last := bytes.LastIndex(b, []byte(unmarkMosey)); last < bytes.LastIndex(b, []byte(markRemote)) {
			t.Fatalf("the client left its remote mark on the terminal: %q", b[max(0, len(b)-200):])
		}
	})
}

// In a local session, a mosey client nested in it writes its remote mark,
// and the far side carries it to the tab (screen.md §4.6, §8.8): the tab
// turns remote with the nested client's host, back to local when the
// nested client writes its clear. A root mark printed beside it is a
// claim, so it reaches the tab too, and the clear unsets it
// [D: Dan, 2026-12-28].
func TestANestedMoseysRemoteMarkReachesTheTabOverALossyNetwork(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		s, _ := startMarkedSession(t, "")
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		say := func(b string) {
			s.prog.mu.Lock()
			s.prog.print(b)
			s.prog.mu.Unlock()
		}
		nested := "\x1b]666;vte.ext.mosey.remote=dan-desktop\x1b\\"
		say(nested + "\x1b]666;vte.ext.mosey.root=1\x1b\\inner$ ")
		s.wait("the nested client's marks", func() bool {
			return bytes.Contains(s.user.bytes(), []byte(nested)) && bytes.Contains(s.user.bytes(), []byte(markRoot))
		})
		in := len(s.user.bytes())
		say(unmarkMosey + "outer$ ")
		unset := []byte("\x1b]666;vte.ext.mosey.remote\x1b\\")
		unsetRoot := []byte("\x1b]666;vte.ext.mosey.root\x1b\\")
		s.wait("the marks unset", func() bool {
			return bytes.Contains(s.user.bytes()[in:], unset) && bytes.Contains(s.user.bytes()[in:], unsetRoot)
		})
		s.exit()
		if after := s.user.bytes()[in:]; bytes.Contains(after, []byte(unmarkMosey)) {
			t.Fatalf("the client cleared a mark it no longer showed: %q", after)
		}
	})
}

// A session on this machine (mosey localhost) writes no mark of mosey's
// own at all, so the tab stays local.
func TestALocalSessionLeavesTheTabUnmarked(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		s, _ := startMarkedSession(t, "")
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		s.exit()
		if b := s.user.bytes(); bytes.Contains(b, []byte("vte.ext.mosey")) {
			t.Fatalf("a local session marked the tab: %q", b)
		}
	})
}

// homePainter is the terminal's renderer, as a GUI painter stands in for
// it, that also keeps the Home of each screen it draws.
type homePainter struct {
	client.Painter
	mu   sync.Mutex
	home string
}

func (p *homePainter) Render(g *screen.Grid) error {
	p.mu.Lock()
	p.home = g.Home
	p.mu.Unlock()
	return p.Painter.Render(g)
}

func (p *homePainter) Home() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.home
}

// The far home reaches the client over a lossy network (screen.md §4.9):
// the spawner's measurement sets it, a program cannot, and "" clears it.
func TestTheFarHomeReachesThePainterOnlyFromTheSpawnersMeasurement(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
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
		var sess *server.Session
		s.server = n.serveWith(t, ctx, sh, func(ss *server.Session) { sess = ss })
		p := &homePainter{Painter: render.New(s.user, render.Capabilities{UTF8: true, Colors256: true})}
		s.client = n.connectWith(cctx, s.user, func(c *client.Session) { c.Painter = p })
		t.Cleanup(s.end)
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		s.prog.mu.Lock()
		s.prog.print("\x1b]7;file://far/home/printed/x\x1b\\printed$ ")
		s.prog.mu.Unlock()
		s.wait("the printed prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("printed$")) })
		if h := p.Home(); h != "" {
			t.Fatalf("printed output set the home to %q", h)
		}
		sess.SetHome("/home/far")
		s.wait("the far home", func() bool { return p.Home() == "/home/far" })
		sess.SetHome("")
		s.wait("the far home cleared", func() bool { return p.Home() == "" })
		s.exit()
	})
}

// hostPainter is the terminal's renderer that also keeps the Host of the
// first screen it draws.
type hostPainter struct {
	client.Painter
	mu    sync.Mutex
	first string
	drawn bool
}

func (p *hostPainter) Render(g *screen.Grid) error {
	p.mu.Lock()
	if !p.drawn {
		p.first, p.drawn = g.Host, true
	}
	p.mu.Unlock()
	return p.Painter.Render(g)
}

func (p *hostPainter) First() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.first, p.drawn
}

// The server's host name is in the first screen the client draws
// (screen.md §4.10, §5.8): the client always knows where its session is.
func TestTheClientDrawsNoScreenWithoutTheServersHost(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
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
		s.server = n.serve(t, ctx, sh)
		p := &hostPainter{Painter: render.New(s.user, render.Capabilities{UTF8: true, Colors256: true})}
		s.client = n.connectWith(cctx, s.user, func(c *client.Session) { c.Painter = p })
		t.Cleanup(s.end)
		s.wait("prompt", func() bool { return bytes.Contains(s.user.bytes(), []byte("$")) })
		if host, drawn := p.First(); !drawn || host != simHost {
			t.Fatalf("the first screen drawn has host %q (drawn %v), want %q", host, drawn, simHost)
		}
		s.exit()
	})
}

// A server that sends no HOST, as one from before HOST would, ends the
// session at once with an error that names HOST. The client draws
// nothing from it (versioning.md §3: HOST is mandatory).
func TestAClientRefusesAServerThatSendsNoHost(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		sh := newShell()
		n := newSimNet(t, netsim.HotelWifi())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		user := &userTerminal{keys: make(chan []byte), resized: make(chan struct{})}
		srv := n.serveWith(t, ctx, sh, func(ss *server.Session) { ss.Host = "" })
		p := &hostPainter{Painter: render.New(user, render.Capabilities{UTF8: true, Colors256: true})}
		err := <-n.connectWith(ctx, user, func(c *client.Session) { c.Painter = p })
		if err == nil || !strings.Contains(err.Error(), "no HOST") {
			t.Fatalf("the session ended with %v, want an error that names HOST", err)
		}
		if _, drawn := p.First(); drawn {
			t.Fatal("the client drew a screen with no host")
		}
		cancel()
		close(user.keys)
		sh.Close()
		<-srv
	})
}
