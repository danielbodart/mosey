package server

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// closedUnanswered says whether proto closed o's connection with no
// line. Only a connection that the test uses no more is asked: the read
// that looks stays in its goroutine until the connection closes.
func closedUnanswered(o *owner) bool {
	read := make(chan error, 1)
	go func() {
		_, err := o.r.ReadByte()
		read <- err
	}()
	synctest.Wait()
	select {
	case err := <-read:
		return errors.Is(err, io.EOF)
	default:
		return false
	}
}

// originListener is the listener of origin id (slice D gives them;
// ui.md §14.2).
func originListener(id uint8) uiListener { return uiListener{kind: ipc.OriginUser, id: id} }

// ui.md §5.1: an origin must not use up the session's limits. Each
// origin has at most MaxOriginConns connections and MaxOriginSurfaces
// surfaces, and all origins together at most half of the session's; the
// session's own listener keeps the rest.
func TestAnOriginCannotUseTheSessionsOwnLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		origins := maxOriginsConns / MaxOriginConns
		conns := map[uint8][]*owner{}
		for id := uint8(1); id <= uint8(origins); id++ {
			for range MaxOriginConns {
				conns[id] = append(conns[id], connect(t, s, originListener(id)))
			}
			if id == 1 {
				if o := connect(t, s, originListener(1)); !closedUnanswered(o) {
					t.Errorf("origin 1's connection %d was served", MaxOriginConns+1)
				}
			}
		}
		if o := connect(t, s, originListener(uint8(origins+1))); !closedUnanswered(o) {
			t.Errorf("an origin's connection past the origins' share of %d was served", maxOriginsConns)
		}
		var own []*owner
		for range MaxUIConns - maxOriginsConns {
			own = append(own, connect(t, s, ownListener))
		}
		if o := connect(t, s, ownListener); !closedUnanswered(o) {
			t.Errorf("connection %d was served", MaxUIConns+1)
		}

		// Origin 1's surfaces, over its connections.
		for i := range MaxOriginSurfaces {
			conns[1][i%MaxOriginConns].send(create(fmt.Sprintf("s%d", i)))
		}
		// Lines on different connections are served in no set order:
		// each connection's probe says that its own were.
		for _, o := range conns[1] {
			o.served()
		}
		conns[1][0].send(create("over"))
		if got := conns[1][0].next(); got != errorLine("limit", "over", "limit reached") {
			t.Errorf("origin 1's surface %d: %q", MaxOriginSurfaces+1, got)
		}
		// Origin 2 takes the rest of the origins' share; then origin 3,
		// which has none, gets none.
		for i := range maxOriginsSurfaces - MaxOriginSurfaces {
			conns[2][i%MaxOriginConns].send(create(fmt.Sprintf("s%d", i)))
		}
		for _, o := range conns[2] {
			o.served()
		}
		conns[3][0].send(create("over"))
		if got := conns[3][0].next(); got != errorLine("limit", "over", "limit reached") {
			t.Errorf("an origin's surface past the origins' share of %d: %q", maxOriginsSurfaces, got)
		}
		if n := state(s).Len(); n != maxOriginsSurfaces {
			t.Fatalf("%d surfaces from the origins; want %d", n, maxOriginsSurfaces)
		}
		// The session's own listener keeps the rest of MaxSurfaces.
		for i := range a2ui.MaxSurfaces - maxOriginsSurfaces {
			own[i/MaxConnSurfaces].send(create(fmt.Sprintf("u%d", i)))
		}
		for _, o := range own[:(a2ui.MaxSurfaces-maxOriginsSurfaces)/MaxConnSurfaces] {
			o.served()
		}
		if n := state(s).Len(); n != a2ui.MaxSurfaces {
			t.Errorf("%d surfaces; want the session's own %d beside the origins' %d", n, a2ui.MaxSurfaces-maxOriginsSurfaces, maxOriginsSurfaces)
		}
		// An origin's connection that goes gives its room back.
		for _, o := range conns[1] {
			o.c.Close()
		}
		synctest.Wait()
		if o := connect(t, s, originListener(uint8(origins+1))); closedUnanswered(o) {
			t.Error("an origin's connection was refused after origin 1's went")
		}
	})
}

// ui.md §5.2: a mosey_handup on an origin's listener is refused,
// "not-allowed", so a process in a container cannot pass as the user
// [G21 (6)]; the connection stays open.
func TestAProcessInAnOriginCannotPassAsTheUserInAHandup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, originListener(1))
		o.send(`{"version":"1.0","mosey_handup":{"destination":"B"}}`)
		if got := o.next(); got != errorLine("not-allowed", "", "not allowed on this listener") {
			t.Errorf("a hand-up from an origin: %q", got)
		}
		o.served()
	})
}

// ui.md §5.1: a connection stays open for many lines; a hand-up's answer
// goes on the same connection, which then serves surfaces too.
func TestAHandupConnectionStaysOpenAfterItsAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, ownListener)
		o.send(`{"version":"1.0","mosey_handup":{"destination":"B"}}`)
		if got := o.next(); got != answerLine(`{"state":"nest","reason":"no-client"}`) {
			t.Errorf("the hand-up's answer: %q", got)
		}
		o.send(create("s"))
		o.served()
		if state(s).Len() != 1 {
			t.Error("the connection served no surface after its hand-up")
		}
	})
}

// ui.md §8: proto writes a surface's hops from its owner's connection:
// on the session's own listener one measured hop with the server's host
// name, role host for the user and root for root. The owner writes none.
func TestASurfaceCarriesTheHopOfItsOwnersListener(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		user, root := connect(t, s, ownListener), connect(t, s, rootListener)
		user.send(create("s"))
		user.served()
		root.send(create("s"))
		root.served()
		for seq, want := range map[uint64]hop.Chain{
			1: {{Role: hop.Host, Name: "a"}},
			2: {{Role: hop.Root, Name: "a"}},
		} {
			if x, ok := state(s).Get(seq); !ok || !x.Hops.Equal(want) {
				t.Errorf("surface %d's hops: %v; want %v", seq, x.Hops, want)
			}
		}
	})
}

// ui.md §8 (Dan, 2026-12-12): the hop carries the plain host name,
// decoded from HOST's %XX form, never the %XX form. A host name of 255
// bytes, the most server.md §2.11 allows, fits in MaxHopName and gives a
// surface; bytes outside printable ASCII go into the hop as they are, for
// the client's titlebar.HopName to clean.
func TestAHostNameThatIsNotUTF8StillGivesASurface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		host, ok := screen.HostFact("box\xff\xfe-1")
		if !ok {
			t.Fatal("HostFact refused a host name of any bytes")
		}
		s := &Session{Host: host, Log: discardLog()}
		s.init()
		o := connect(t, s, ownListener)
		o.send(create("s"))
		o.served()
		want := hop.Chain{{Role: hop.Host, Name: "box\uFFFD-1"}}
		if x, ok := state(s).Get(1); !ok || !x.Hops.Equal(want) {
			t.Errorf("surface 1 is there %v; want hops %v", ok, want)
		}
	})
}

func TestTheHopCarriesThePlainHostName(t *testing.T) {
	for _, name := range []string{
		strings.Repeat("n", 255),
		"漢 50%\x1b[2J",
		strings.Repeat("ü", 127) + "x",
	} {
		synctest.Test(t, func(t *testing.T) {
			host, ok := screen.HostFact(name)
			if !ok {
				t.Fatalf("HostFact(%q) refused it", name)
			}
			s := &Session{Host: host, Log: discardLog()}
			s.init()
			o := connect(t, s, ownListener)
			o.send(create("s"))
			o.served()
			want := hop.Chain{{Role: hop.Host, Name: name}}
			if x, ok := state(s).Get(1); !ok || !x.Hops.Equal(want) {
				t.Errorf("host %q: surface 1 is there %v; want hops %v", host, ok, want)
			}
		})
	}
}
