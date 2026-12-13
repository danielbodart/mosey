package client

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// A sessions connection (ui.md §3.7) on netsim (D18), in a synctest
// bubble: a server that offers ui alone and runs the UI's endpoint with
// a surface, as a sessions session's proto does (server.md §2.16), and
// the client's runSessions with a painter.

var (
	sessionsServerAddr = netip.MustParseAddrPort("192.0.2.9:60001")
	sessionsClientAddr = netip.MustParseAddrPort("198.51.100.9:40000")
)

type sessionsWorld struct {
	t     *testing.T
	n     *netsim.Network
	l     *transport.Listener
	creds *handshake.Credentials
	csock *netsim.Conn
}

func newSessionsWorld(t *testing.T) *sessionsWorld {
	t.Helper()
	n := netsim.New(11)
	ch, sh := n.NewHost("client"), n.NewHost("host")
	p := netsim.LinkParams{Delay: 20 * time.Millisecond}
	n.Connect(ch, sh, p)
	n.Connect(sh, ch, p)
	ssock, err := sh.Listen(sessionsServerAddr)
	if err != nil {
		t.Fatal(err)
	}
	csock, err := ch.Listen(sessionsClientAddr)
	if err != nil {
		t.Fatal(err)
	}
	w := &sessionsWorld{t: t, n: n, creds: handshake.NewCredentials(nil), csock: csock}
	w.l = transport.ListenOffering(ssock, w.creds, []handshake.ChannelType{handshake.ChannelUI}, nil)
	t.Cleanup(func() { w.l.Close(); n.Close() })
	return w
}

// dial makes the client's connection, with the client's own offer, and
// the server's endpoint on the connection it accepts, run until the test
// ends.
func (w *sessionsWorld) dial(ctx context.Context) (*transport.Conn, *transport.Conn, *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events]) {
	w.t.Helper()
	session, _ := handshake.NewSessionID()
	key, err := handshake.NewOneShotKey()
	if err != nil {
		w.t.Fatal(err)
	}
	cred, err := w.creds.Mint(session, key.PublicKey(), "")
	if err != nil {
		w.t.Fatal(err)
	}
	accepted := make(chan *transport.Conn, 1)
	go func() {
		c, err := w.l.Accept(ctx)
		if err == nil {
			accepted <- c
		}
	}()
	c, err := dial(ctx, slog.New(slog.DiscardHandler), w.csock, sessionsServerAddr, "host", &cred, key, sessionsOffer)
	if err != nil {
		w.t.Fatalf("dialling: %v", err)
	}
	sc := <-accepted
	ep := ssp.NewEndpoint(sc.UI(), ssp.Config{
		Role: ssp.Server, MaxPayload: sc.MaxPayload(), FrameOverhead: transport.FrameOverhead,
		MaxRemoteBytes: 1 << 16, Grid: ssp.NewGrid(sc, ssp.Server, false), Channel: ssp.UI,
	}, a2ui.NewSurfaces(), a2ui.NewEvents())
	go ep.Run(ctx)
	return c, sc, ep
}

// listOf is a UI state with one surface, a button whose press names
// session.
func listOf(t *testing.T, session string) *a2ui.Surfaces {
	t.Helper()
	line := `{"version":"1.0","createSurface":{"surfaceId":"s",` +
		`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
		`"metadata":{"extensions":{"mosey_group":"sessions"}},"components":[` +
		`{"id":"root","component":"Button","child":"t","action":{"event":{"name":"attach","context":{"session":"` + session + `"}}}},` +
		`{"id":"t","component":"Text","text":"` + session + `"}]}}` + "\n"
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	s.Hops = hop.Chain{{Role: hop.Host, Name: "host"}}
	st, err := a2ui.NewSurfaces().With(s)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// notePainter is a SurfacePainter that sends each state it is given on
// a channel, so a test waits for a state, not for the clock.
type notePainter struct {
	states  chan *a2ui.Surfaces
	actions chan a2ui.ActionEvent
}

func newNotePainter() *notePainter {
	return &notePainter{states: make(chan *a2ui.Surfaces, 16), actions: make(chan a2ui.ActionEvent, 1)}
}
func (p *notePainter) Surfaces(s *a2ui.Surfaces)        { p.states <- s }
func (p *notePainter) Actions() <-chan a2ui.ActionEvent { return p.actions }

// waitText waits for a state whose surface 1 shows text.
func (p *notePainter) waitText(t *testing.T, text string) {
	t.Helper()
	for st := range p.states {
		if s, ok := st.Get(1); ok {
			if c := s.Components["t"]; c != nil {
				if prop, ok := c.Prop(1); ok && prop.Dyn.Lit.S == text {
					return
				}
			}
		}
	}
}

// The client shows each UI state of a sessions connection as it comes:
// there is no terminal, so no first screen to wait for (ui.md §3.7). A
// press goes to the server on the UI event stream, and a later state
// reaches the painter while the connection stays.
func TestASessionsListShowsWithNoScreenAndAPressReachesTheServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newSessionsWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c, _, server := w.dial(ctx)
		if !c.Carries(handshake.ChannelUI) || c.Carries(handshake.ChannelTerminal) {
			t.Fatalf("the connection carries %v", c.Channels())
		}
		server.Set(listOf(t, "work"))
		paint := newNotePainter()
		done := make(chan error, 1)
		go func() { done <- runSessions(ctx, c, paint, slog.New(slog.DiscardHandler)) }()
		paint.waitText(t, "work")
		paint.actions <- a2ui.ActionEvent{Seq: 1, Name: "attach", Source: "root",
			Context: a2ui.ObjectOf(a2ui.M("session", a2ui.StringValue("work")))}
		for {
			ev, _ := server.Remote()
			if ev.Len() == 1 {
				if got := ev.Since(0)[0].Action; got.Name != "attach" || got.Seq != 1 {
					t.Fatalf("the server got %+v", got)
				}
				break
			}
			<-server.RemoteChanged()
		}
		server.Set(listOf(t, "build"))
		paint.waitText(t, "build")
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("runSessions = %v, want the caller's cancel", err)
		}
	})
}

// The server's END ends runSessions with ErrEnded (transport.md §8.4).
func TestTheServersEndEndsTheSessionsList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newSessionsWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c, sc, server := w.dial(ctx)
		server.Set(listOf(t, "work"))
		paint := newNotePainter()
		done := make(chan error, 1)
		go func() { done <- runSessions(ctx, c, paint, slog.New(slog.DiscardHandler)) }()
		paint.waitText(t, "work")
		sc.End(transport.EndDetached)
		if err := <-done; !errors.Is(err, transport.ErrEnded) {
			t.Errorf("runSessions = %v, want ErrEnded", err)
		}
	})
}

// The client's offer is ui alone, so a terminal server refuses it: a
// sessions connection never gets a terminal (transport.md §3.6).
func TestASessionsOfferIsUIAlone(t *testing.T) {
	if len(sessionsOffer.Channels) != 1 || sessionsOffer.Channels[0] != handshake.ChannelUI || sessionsOffer.Jumped {
		t.Errorf("the offer is %+v", sessionsOffer)
	}
}
