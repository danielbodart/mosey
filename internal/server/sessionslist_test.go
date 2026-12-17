package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/sessionsui"
)

// rowsOf is each session's row of the sessions list, as the renderer
// draws it: its two texts, and the session that its press names. The
// fixed "New session" row comes first, over the list (newRowOf).
func rowsOf(t *testing.T, s *a2ui.Surface) (labels [][2]string, sessions []string) {
	t.Helper()
	_, list := partsOf(t, s)
	for _, b := range list.Children {
		if b.Type != "Button" || len(b.Children) != 1 || len(b.Children[0].Children) != 2 {
			t.Fatalf("a row is %s, not a Button with a name and a state", b.Type)
		}
		name, ok := SessionOf(b.Action)
		if !ok {
			t.Fatalf("a row's press is %+v, not an attach of a session", b.Action)
		}
		row := b.Children[0].Children
		labels = append(labels, [2]string{row[0].Text, row[1].Text})
		sessions = append(sessions, name)
	}
	return labels, sessions
}

// partsOf is the two parts of the sessions list as the renderer builds
// it: the fixed "New session" row, and the List of the sessions.
func partsOf(t *testing.T, s *a2ui.Surface) (newRow, list *uiview.Node) {
	t.Helper()
	root, full := uiview.Build(s, false)
	if root == nil || !full {
		t.Fatal("the sessions list builds no full tree")
	}
	if root.Type != "Column" || len(root.Children) != 2 || root.Children[1].Type != "List" {
		t.Fatalf("the sessions list is a %s of %d, not a Column of a row and a List", root.Type, len(root.Children))
	}
	return root.Children[0], root.Children[1]
}

// newRowOf checks that s has the fixed "New session" row, a Button whose
// press is SessionsNew with no context, and gives its press.
func newRowOf(t *testing.T, s *a2ui.Surface) a2ui.ActionEvent {
	t.Helper()
	b, _ := partsOf(t, s)
	if b.Type != "Button" || len(b.Children) != 1 || b.Children[0].Text != "New session" {
		t.Fatalf("the first row is %s, not the New session Button", b.Type)
	}
	if b.Action.Name != SessionsNew || b.Action.Context.Kind == a2ui.Object && len(b.Action.Context.O) > 0 {
		t.Fatalf("the New session press is %+v", b.Action)
	}
	if _, ok := SessionOf(b.Action); ok {
		t.Fatal("the New session press names a session")
	}
	return b.Action
}

var someRecords = []ipc.SessionRecord{
	{Name: "work", State: ipc.SessionDetached, Started: 100},
	{Name: "build", State: ipc.SessionAttached, Started: 200},
}

func TestEachSessionIsARowWhosePressNamesItInTheRecordsOrder(t *testing.T) {
	s, n, err := sessionsSurface(someRecords, "blade")
	if err != nil || n != 2 {
		t.Fatalf("sessionsSurface = %d rows, %v", n, err)
	}
	labels, names := rowsOf(t, s)
	if want := [][2]string{{"work", "detached"}, {"build", "attached"}}; !slices.Equal(labels, want) {
		t.Errorf("rows %q; want %q", labels, want)
	}
	if !slices.Equal(names, []string{"work", "build"}) {
		t.Errorf("presses name %q", names)
	}
	if s.Group != SessionsGroup || s.Seq != sessionsSeq || s.FrameOff {
		t.Errorf("group %q seq %d frame off %v", s.Group, s.Seq, s.FrameOff)
	}
	// proto writes the one hop, this host, measured (ui.md §8).
	if !s.Hops.Equal(hop.Chain{{Role: hop.Host, Name: "blade"}}) {
		t.Errorf("hops %+v", s.Hops)
	}
}

// The list is built as a Go value, not from JSON, so the client's checks
// are what hold it to the catalog: the longest list passes them.
func TestTheLongestSessionsListIsASurfaceTheClientWouldTake(t *testing.T) {
	var recs []ipc.SessionRecord
	for i := range ipc.MaxSessionRecords {
		recs = append(recs, ipc.SessionRecord{Name: string(rune('a'+i%26)) + "-" + string(rune('a'+i/26)) + "-0123456789012345678901234", State: ipc.SessionAttached})
	}
	s, n, err := sessionsSurface(recs, "blade")
	if err != nil {
		t.Fatal(err)
	}
	if n != len(recs) {
		t.Errorf("%d of %d sessions show", n, len(recs))
	}
	if s.Size() > a2ui.MaxSurface {
		t.Errorf("the list is %d bytes, over %d", s.Size(), a2ui.MaxSurface)
	}
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		t.Fatalf("the client's checks refuse the list: %v", err)
	}
	if _, err := sessionsui.Check(s); err != nil {
		t.Fatalf("moseygui would drop the list: %v", err)
	}
}

func TestNoSessionsIsAnEmptyListNotNoSurface(t *testing.T) {
	s, n, err := sessionsSurface(nil, "blade")
	if err != nil || n != 0 || s == nil {
		t.Fatalf("%v %d %v", s, n, err)
	}
	if labels, _ := rowsOf(t, s); len(labels) != 0 {
		t.Errorf("rows %q", labels)
	}
	// A host with no sessions can start one (ui.md §7.1).
	newRowOf(t, s)
}

// A sessions session (server.md §2.16) in this process, and a client on
// netsim (D18), in a synctest bubble: the rig of a jump session with the
// list set.
func newSessionsRig(t *testing.T) (*jumpRig, *SessionsList) {
	t.Helper()
	n := netsim.New(7)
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
	list := &SessionsList{Host: "blade"}
	r := &jumpRig{t: t, n: n, creds: handshake.NewCredentials(nil), csock: csock,
		ended: make(chan error, 1), ending: make(chan error, 1)}
	r.s = &JumpSession{
		Listener: transport.ListenOffering(ssock, r.creds, sessionsChannels, nil),
		Forward:  refuseEvery,
		Ending:   func(err error) { r.ending <- err },
		List:     list,
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() { r.ended <- r.s.Run(ctx) }()
	return r, list
}

// dialOffering dials the rig's session with a hello of offer.
func (r *jumpRig) dialOffering(ctx context.Context, offer []handshake.ChannelType) (*transport.Conn, error) {
	r.t.Helper()
	session, _ := handshake.NewSessionID()
	key, err := handshake.NewOneShotKey()
	if err != nil {
		r.t.Fatal(err)
	}
	cred, err := r.creds.Mint(session, key.PublicKey(), "")
	if err != nil {
		r.t.Fatal(err)
	}
	return transport.DialWith(ctx, r.csock, fwdServerAddr, cred, key, transport.Offer{Channels: offer}, nil)
}

// uiClient is the client's UI endpoint on c, run until ctx is done.
func uiClient(ctx context.Context, c *transport.Conn) *ssp.Endpoint[*a2ui.Events, *a2ui.Surfaces] {
	ep := ssp.NewEndpoint(c.UI(), ssp.Config{
		Role: ssp.Client, MaxPayload: c.MaxPayload(), FrameOverhead: transport.FrameOverhead,
		MaxRemoteBytes: a2ui.MaxUIDiff, Grid: ssp.NewGrid(c, ssp.Client, false), Channel: ssp.UI,
	}, a2ui.NewEvents(), a2ui.NewSurfaces())
	go ep.Run(ctx)
	return ep
}

// waitList waits for the client's UI state to hold a sessions list whose
// presses name want, in order.
func waitList(t *testing.T, ep *ssp.Endpoint[*a2ui.Events, *a2ui.Surfaces], want []string) {
	t.Helper()
	deadline := time.After(time.Minute)
	for {
		if st, _ := ep.Remote(); st != nil {
			if s, ok := st.Get(sessionsSeq); ok {
				if _, names := rowsOf(t, s); slices.Equal(names, want) {
					// The list as it came over the wire has the shape that
					// moseygui draws (ui.md §7.1).
					if _, err := sessionsui.Check(s); err != nil {
						t.Fatalf("moseygui would drop the list: %v", err)
					}
					return
				}
			}
		}
		select {
		case <-ep.RemoteChanged():
		case <-deadline:
			st, _ := ep.Remote()
			t.Fatalf("the client's list never showed %q: %d surfaces", want, st.Len())
		}
	}
}

// The client gets the list in its first diff, and each new Sessions
// reaches it while it stays connected: the list is live.
func TestASessionsClientGetsTheListAndEachChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, list := newSessionsRig(t)
		defer r.stop()
		list.Set(someRecords)
		c, err := r.dialOffering(context.Background(), sessionsChannels)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if !slices.Equal(c.Channels(), []handshake.ChannelType{handshake.ChannelUI}) {
			t.Fatalf("the connection carries %v", c.Channels())
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ep := uiClient(ctx, c)
		waitList(t, ep, []string{"work", "build"})
		st, _ := ep.Remote()
		s, _ := st.Get(sessionsSeq)
		newRowOf(t, s)
		list.Set(append(slices.Clone(someRecords), ipc.SessionRecord{Name: "new", State: ipc.SessionNew, Started: 300}))
		waitList(t, ep, []string{"work", "build", "new"})
		list.Set(nil)
		waitList(t, ep, nil)
		// With no sessions the client still has the New session row.
		st, _ = ep.Remote()
		s, _ = st.Get(sessionsSeq)
		newRowOf(t, s)
	})
}

// proto only logs a press: the client opens the new window (ui.md §7.1).
// A press on a session or on New session keeps the connection, and the
// list with it.
func TestAPressOnTheSessionsListKeepsTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, list := newSessionsRig(t)
		defer r.stop()
		list.Set(someRecords)
		c, err := r.dialOffering(context.Background(), sessionsChannels)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ep := uiClient(ctx, c)
		waitList(t, ep, []string{"work", "build"})
		st, _ := ep.Remote()
		s, _ := st.Get(sessionsSeq)
		_, rows := partsOf(t, s)
		events := a2ui.NewEvents()
		for _, a := range []a2ui.ActionEvent{rows.Children[0].Action, newRowOf(t, s)} {
			if err := events.Act(a); err != nil {
				t.Fatal(err)
			}
		}
		ep.Set(events)
		for {
			if acked, _ := ep.Acked(); acked.Len() == 2 {
				break
			}
			<-ep.AckedChanged()
		}
		synctest.Wait()
		if !r.running() {
			t.Fatalf("the session ended on a press: %v", r.result())
		}
		list.Set(someRecords[:1])
		waitList(t, ep, []string{"work"})
	})
}

// A sessions session gives no terminal and no forwarding power: a hello
// with either is refused (server.md §2.16).
func TestASessionsSessionRefusesTheTerminalAndForwarding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := newSessionsRig(t)
		defer r.stop()
		for _, offer := range [][]handshake.ChannelType{
			{handshake.ChannelTerminal, handshake.ChannelUI},
			jumpChannels,
			{handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelUI},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			_, err := r.dialOffering(ctx, offer)
			cancel()
			if err == nil {
				t.Errorf("a sessions session took a hello of %v", offer)
			}
		}
	})
}

// The client's END ends the session with JumpEnded, as a jump session's
// does (server.md §2.16).
func TestASessionsClientsEndEndsTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, list := newSessionsRig(t)
		defer r.stop()
		list.Set(someRecords)
		c, err := r.dialOffering(context.Background(), sessionsChannels)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ep := uiClient(ctx, c)
		waitList(t, ep, []string{"work", "build"})
		cancel()
		c.End(transport.EndDetached)
		if err := r.result(); !errors.Is(err, ErrJumpEnded) {
			t.Fatalf("Run = %v, want ErrJumpEnded", err)
		}
	})
}
