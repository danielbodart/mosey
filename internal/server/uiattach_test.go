package server

import (
	"context"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// uiRig is a session that offers ui, on netsim, and the client side's
// socket and credentials to dial it.
type uiRig struct {
	t     *testing.T
	s     *Session
	ch    *netsim.Host
	dials uint16
	creds *handshake.Credentials
	ctx   context.Context
}

func newUIRig(t *testing.T) (*uiRig, func()) {
	n := netsim.New(23)
	ch, sh := n.NewHost("client"), n.NewHost("a")
	n.Connect(ch, sh, clean)
	n.Connect(sh, ch, clean)
	ssock, err := sh.Listen(fwdServerAddr)
	if err != nil {
		t.Fatal(err)
	}
	creds := handshake.NewCredentials(nil)
	term := newIdleTerminal()
	s := &Session{
		Listener: transport.ListenOffering(ssock, creds, []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelUI}, nil),
		Terminal: term,
		Emulator: promptEmu{},
		Host:     "a",
		Log:      discardLog(),
	}
	s.init()
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		s.Run(ctx)
	}()
	return &uiRig{t: t, s: s, ch: ch, creds: creds, ctx: ctx}, func() {
		cancel()
		term.Close()
		<-ran
		s.Listener.Close()
		n.Close()
	}
}

// dial attaches a client that offers the channels; with ui, it runs the
// client's UI endpoint and gives it.
func (r *uiRig) dial(channels ...handshake.ChannelType) (*transport.Conn, *ssp.Endpoint[*a2ui.Events, *a2ui.Surfaces]) {
	t := r.t
	t.Helper()
	session, err := handshake.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	key, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	cred, err := r.creds.Mint(session, key.PublicKey(), "")
	if err != nil {
		t.Fatal(err)
	}
	// Each client has a socket of its own, as a client on another
	// machine or after a restart has.
	r.dials++
	csock, err := r.ch.Listen(netip.AddrPortFrom(fwdClientAddr.Addr(), fwdClientAddr.Port()+r.dials))
	if err != nil {
		t.Fatal(err)
	}
	c, err := transport.DialWith(r.ctx, csock, fwdServerAddr, cred, key, transport.Offer{Channels: channels}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if !c.Carries(handshake.ChannelUI) {
		return c, nil
	}
	ui := ssp.NewEndpoint(c.UI(), ssp.Config{
		Role:           ssp.Client,
		MaxPayload:     c.MaxPayload(),
		FrameOverhead:  transport.FrameOverhead,
		MaxRemoteBytes: a2ui.MaxUIDiff,
	}, a2ui.NewEvents(), a2ui.NewSurfaces())
	uctx, ustop := context.WithCancel(r.ctx)
	t.Cleanup(ustop)
	go ui.Run(uctx)
	return c, ui
}

// holds waits, in virtual time, until the client's UI state equals the
// store's, and fails if it does not within a few seconds.
func holds(t *testing.T, s *Session, ui *ssp.Endpoint[*a2ui.Events, *a2ui.Surfaces]) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		got, _ := ui.Remote()
		want := state(s)
		if got.Equal(want) {
			return
		}
		select {
		case <-ui.RemoteChanged():
		case <-deadline:
			t.Fatalf("the client holds %d surfaces; the store %d", got.Len(), want.Len())
		}
	}
}

// UIStats speaks only for an attached client that carries ui, and then
// says Fragmented while a surface's multi-fragment change is not acked
// (ui.md §3.9).
func TestUIStatsSpeakOnlyForAUIClientAndSayWhenAChangeIsFragmented(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		if _, ok := r.s.UIStats(); ok {
			t.Fatal("UIStats speaks with no client attached")
		}
		r.dial(handshake.ChannelTerminal)
		synctest.Wait()
		if _, ok := r.s.UIStats(); ok {
			t.Fatal("UIStats speaks for a client without ui")
		}
		_, ui := r.dial(handshake.ChannelTerminal, handshake.ChannelUI)
		holds(t, r.s, ui)
		if st, ok := r.s.UIStats(); !ok || st.Fragmented {
			t.Fatalf("UIStats for an idle ui client: %+v, %v; want not Fragmented, true", st, ok)
		}
		// A data model of random text, which DEFLATE barely shrinks, needs
		// several fragments.
		o := connect(t, r.s, ownListener)
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"big","catalogId":"` + a2ui.CatalogID +
			`","components":[{"id":"root","component":"Text","text":"x"}],"dataModel":{"d":"` + printable(4000) + `"}}}`)
		o.served()
		fragmented := false
		for range 50 {
			time.Sleep(time.Millisecond)
			st, _ := r.s.UIStats()
			fragmented = fragmented || st.Fragmented
		}
		if !fragmented {
			t.Error("UIStats never said Fragmented while a surface of 4 KB went")
		}
		holds(t, r.s, ui)
		time.Sleep(time.Second)
		if st, _ := r.s.UIStats(); st.Fragmented {
			t.Errorf("UIStats say Fragmented after the client holds the surface: %+v", st)
		}
	})
}

// printable is n bytes of pseudo-random printable ASCII with no quote or
// backslash, so that it goes in a JSON string as it is.
func printable(n int) string {
	b := make([]byte, n)
	x := uint32(1)
	for i := range b {
		x = x*1664525 + 1013904223
		c := byte(' ' + (x>>24)%95)
		if c == '"' || c == '\\' {
			c = '#'
		}
		b[i] = c
	}
	return string(b)
}

// ui.md §5.5, G20 (10): the surfaces stay while no client is attached, and
// while a client without ui is; a ui client that attaches gets them all,
// and then each change, the going of an owner's surfaces included.
func TestSurfacesStayWhileNoUIClientIsAttached(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o := connect(t, r.s, ownListener)
		o.send(create("one"))
		o.send(create("two"))
		o.served()

		if _, ui := r.dial(handshake.ChannelTerminal); ui != nil {
			t.Fatal("a client that did not offer ui got a UI channel")
		}
		o.send(create("three"))
		o.served()
		if n := state(r.s).Len(); n != 3 {
			t.Fatalf("%d surfaces while a client without ui is attached; want 3", n)
		}

		_, ui := r.dial(handshake.ChannelTerminal, handshake.ChannelUI)
		holds(t, r.s, ui)
		if got, _ := ui.Remote(); got.Len() != 3 {
			t.Fatalf("the ui client holds %d surfaces; want 3", got.Len())
		}
		o.send(`{"version":"1.0","updateDataModel":{"surfaceId":"two","path":"/n","value":7}}`)
		o.served()
		holds(t, r.s, ui)
		o.c.Close()
		synctest.Wait()
		holds(t, r.s, ui)
		if got, _ := ui.Remote(); got.Len() != 0 {
			t.Errorf("the client holds %d surfaces after their owner closed", got.Len())
		}
	})
}
