package server

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// hostileEvents is a client's UI event stream that sends a diff the
// server's UI event stream refuses, an event of an unknown critical kind
// (ui.md §3.1, §6): a peer that holds the session's keys and breaks the
// UI channel's object.
type hostileEvents struct{ n int }

func (h *hostileEvents) Clone() *hostileEvents       { c := *h; return &c }
func (h *hostileEvents) Equal(o *hostileEvents) bool { return h.n == o.n }
func (h *hostileEvents) Apply([]byte) error          { return errors.New("not used") }
func (h *hostileEvents) Diff(from *hostileEvents) []byte {
	if h.n == from.n {
		return nil
	}
	return []byte{0x00, 0x01, 0x05, 0x01, 0x00}
}

// wentLog keeps why the session said the client went.
type wentLog struct {
	mu  sync.Mutex
	why []string
}

func (w *wentLog) Enabled(context.Context, slog.Level) bool { return true }
func (w *wentLog) WithAttrs([]slog.Attr) slog.Handler       { return w }
func (w *wentLog) WithGroup(string) slog.Handler            { return w }
func (w *wentLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "the client went" {
		return nil
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "why" {
			w.mu.Lock()
			w.why = append(w.why, a.Value.String())
			w.mu.Unlock()
		}
		return true
	})
	return nil
}

func (w *wentLog) reasons() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.why...)
}

// A client that breaks SSP on the UI channel is dropped, as one that
// breaks it on the terminal's: the UI's endpoint in proto checks the
// client's UI event diffs in full (ui.md §3.2, §3.6, ssp.md §8).
func TestAClientThatBreaksTheUIChannelIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(22)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("a")
		n.Connect(ch, sh, clean)
		n.Connect(sh, ch, clean)
		ssock, err := sh.Listen(fwdServerAddr)
		if err != nil {
			t.Fatal(err)
		}
		csock, err := ch.Listen(fwdClientAddr)
		if err != nil {
			t.Fatal(err)
		}
		creds := handshake.NewCredentials(nil)
		went := &wentLog{}
		term := newIdleTerminal()
		s := &Session{
			Listener: transport.ListenOffering(ssock, creds, []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelUI}, nil),
			Terminal: term,
			Emulator: promptEmu{},
			Host:     "a",
			Log:      slog.New(went),
		}
		ctx, cancel := context.WithCancel(context.Background())
		ran := make(chan struct{})
		go func() {
			defer close(ran)
			s.Run(ctx)
		}()
		defer func() {
			cancel()
			term.Close()
			<-ran
			s.Listener.Close()
		}()

		session, err := handshake.NewSessionID()
		if err != nil {
			t.Fatal(err)
		}
		key, err := handshake.NewOneShotKey()
		if err != nil {
			t.Fatal(err)
		}
		cred, err := creds.Mint(session, key.PublicKey(), "")
		if err != nil {
			t.Fatal(err)
		}
		c, err := transport.DialWith(ctx, csock, fwdServerAddr, cred, key,
			transport.Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelUI}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if !c.Carries(handshake.ChannelUI) {
			t.Fatal("the connection does not carry ui")
		}
		ui := ssp.NewEndpoint(c.UI(), ssp.Config{
			Role:           ssp.Client,
			MaxPayload:     c.MaxPayload(),
			FrameOverhead:  transport.FrameOverhead,
			MaxRemoteBytes: a2ui.MaxUIDiff,
		}, &hostileEvents{}, a2ui.NewSurfaces())
		uctx, ustop := context.WithCancel(ctx)
		defer ustop()
		go ui.Run(uctx)
		time.Sleep(time.Second)
		if r := went.reasons(); len(r) != 0 {
			t.Fatalf("the client went before it broke anything: %q", r)
		}
		ui.Set(&hostileEvents{n: 1})
		time.Sleep(5 * time.Second)
		r := went.reasons()
		if len(r) != 1 || !strings.Contains(r[0], "UI channel") || !strings.Contains(r[0], ssp.ErrProtocol.Error()) {
			t.Fatalf("the session said the client went for %q; want one protocol error on the UI channel", r)
		}
	})
}
