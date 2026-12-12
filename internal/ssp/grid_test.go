package ssp

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userinput"
)

// These run two SSP endpoints, the terminal's and the UI's, on one chaff
// grid at each side of a connection (ssp.md §9.1.1, §9.1.4; ui.md §3.3),
// over netsim in synctest (D18), and look at the wire as an observer at
// both ends would: every datagram's time and sealed size, of any channel.

// kindUI mirrors the transport's UI frame kind (transport.md §4.2).
const kindUI = 0x0C

// muxed is one datagram a side sent, as the observer sees it, plus what
// only the test knows: its frame kind and whether it carried a fragment.
type muxed struct {
	at     time.Time
	kind   byte
	sealed int
	data   bool
}

// muxSim is one side of a connection over a bare netsim socket, with the
// transport's frame kind in front of each payload: it routes TERMINAL and
// UI frames to their own Datagrams, as transport.Conn does with Recv and
// RecvUI, and it is the side's Chaffer.
type muxSim struct {
	conn     *netsim.Conn
	mu       sync.Mutex
	peer     netip.AddrPort
	log      []muxed
	term, ui chan []byte
	dead     chan struct{}
	done     chan struct{}
	chaffed  chan struct{}
}

func newMuxSim(conn *netsim.Conn, peer netip.AddrPort) *muxSim {
	m := &muxSim{conn: conn, peer: peer,
		// Room enough that an endpoint whose Run has ended never holds
		// up the other channel.
		term: make(chan []byte, 4096), ui: make(chan []byte, 4096),
		dead: make(chan struct{}), done: make(chan struct{}), chaffed: make(chan struct{}, 1)}
	go func() {
		defer close(m.dead)
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromAddrPort(buf)
			if err != nil {
				return
			}
			m.mu.Lock()
			m.peer = from
			m.mu.Unlock()
			if n == 0 {
				continue
			}
			var to chan []byte
			switch buf[0] {
			case kindChaff:
				select {
				case m.chaffed <- struct{}{}:
				default:
				}
				continue
			case kindTerminal:
				to = m.term
			case kindUI:
				to = m.ui
			default:
				continue
			}
			select {
			case to <- append([]byte(nil), buf[1:n]...):
			case <-m.done:
				return
			default:
			}
		}
	}()
	return m
}

func (m *muxSim) write(kind byte, p []byte) error {
	b := append([]byte{kind}, p...)
	m.mu.Lock()
	peer := m.peer
	m.log = append(m.log, muxed{at: time.Now(), kind: kind, sealed: len(b), data: kind != kindChaff && len(p) > 0 && p[0]&flagFragment != 0})
	m.mu.Unlock()
	_, err := m.conn.WriteToAddrPort(b, peer)
	return err
}

func (m *muxSim) SendChaff(size int) error      { return m.write(kindChaff, make([]byte, size-1)) }
func (m *muxSim) ChaffArrived() <-chan struct{} { return m.chaffed }

func (m *muxSim) sent() []muxed {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.log)
}

// muxChannel is one SSP channel's Datagrams on a muxSim. It is not a
// Chaffer: the grid has the side's.
type muxChannel struct {
	m    *muxSim
	kind byte
	in   chan []byte
}

func (c muxChannel) Send(p []byte) error { return c.m.write(c.kind, p) }

func (c muxChannel) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-c.in:
		return p, nil
	case <-c.m.dead:
		return nil, errors.New("the netsim socket closed")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// gridPair is a connection with two SSP channels, the terminal and the
// UI, each side's two endpoints on one grid.
// The UI's endpoints: the client sends the real UI event stream
// (ui.md §6), so its action events reach the grid as a renderer's would
// (§9.1.1); the server sends a board, which stands in for the UI state.
type (
	uiClientEnd = Endpoint[*a2ui.Events, *board]
	uiServerEnd = Endpoint[*board, *a2ui.Events]
)

type gridPair struct {
	cTerm      *clientEnd
	cUI        *uiClientEnd
	sTerm      *serverEnd
	sUI        *uiServerEnd
	cMux, sMux *muxSim
	// keys and events are the client's terminal and UI objects.
	keys   *userinput.Stream
	events *a2ui.Events
	// acts counts the client's action events.
	acts int
	// stopUI ends the client's UI endpoint alone.
	stopUI context.CancelFunc
}

// overGrid runs f with a gridPair over netsim paths of delay each way.
// The server's terminal echoes keys, as a shell does at a prompt.
func overGrid(t *testing.T, delay time.Duration, f func(g *gridPair)) {
	t.Helper()
	n := netsim.New(1)
	defer n.Close()
	ch, sh := n.NewHost("client"), n.NewHost("server")
	n.Connect(ch, sh, netsim.LinkParams{Delay: delay})
	n.Connect(sh, ch, netsim.LinkParams{Delay: delay})
	cc, err := ch.Listen(clientAddr)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := sh.Listen(serverAddr)
	if err != nil {
		t.Fatal(err)
	}
	cm, sm := newMuxSim(cc, serverAddr), newMuxSim(sc, clientAddr)
	defer close(cm.done)
	defer close(sm.done)
	cGrid, sGrid := NewGrid(cm, Client, false), NewGrid(sm, Server, false)
	client := func(c Channel, d Datagrams) *clientEnd {
		return NewEndpoint(d, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit, Grid: cGrid, Channel: c},
			userinput.NewStream(), newBoard(""))
	}
	server := func(c Channel, d Datagrams) *serverEnd {
		return NewEndpoint(d, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes, Grid: sGrid, Channel: c},
			newBoard(""), userinput.NewStream())
	}
	g := &gridPair{
		// The UI's endpoints are made first, so the order on a tick
		// comes from Channel, not from the order they joined.
		cUI: NewEndpoint(muxChannel{cm, kindUI, cm.ui}, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit, Grid: cGrid, Channel: UI},
			a2ui.NewEvents(), newBoard("")),
		sUI: NewEndpoint(muxChannel{sm, kindUI, sm.ui}, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: a2ui.MaxDiffBytes, Grid: sGrid, Channel: UI},
			newBoard(""), a2ui.NewEvents()),
		cMux:   cm,
		sMux:   sm,
		keys:   userinput.NewStream(),
		events: a2ui.NewEvents(),
	}
	g.cTerm = client(Terminal, muxChannel{cm, kindTerminal, cm.term})
	g.sTerm = server(Terminal, muxChannel{sm, kindTerminal, sm.term})

	ctx, cancel := context.WithCancel(t.Context())
	uiCtx, stopUI := context.WithCancel(ctx)
	g.stopUI = stopUI
	errs := make(chan error, 4)
	go func() { errs <- g.cTerm.Run(ctx) }()
	go func() { errs <- g.cUI.Run(uiCtx) }()
	go func() { errs <- g.sTerm.Run(ctx) }()
	go func() { errs <- g.sUI.Run(ctx) }()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-g.sTerm.RemoteChanged():
			}
			s, _ := g.sTerm.Remote()
			var typed []byte
			for _, e := range s.Since(0) {
				typed = append(typed, e.Keys...)
			}
			g.sTerm.Set(newBoard(string(typed[max(0, len(typed)-8):])))
		}
	}()
	f(g)
	cancel()
	for range 4 {
		if err := <-errs; !errors.Is(err, context.Canceled) {
			t.Errorf("Run: %v", err)
		}
	}
}

// typeKey types one key on the client's terminal.
func (g *gridPair) typeKey(k string) {
	g.keys.Type([]byte(k))
	g.cTerm.Set(g.keys)
}

// act sends one action event from the client, as a press of the button
// e would (ui.md §6).
func (g *gridPair) act(e string) {
	g.acts++
	err := g.events.Act(a2ui.ActionEvent{Seq: 1, Name: "press", Source: e,
		Context: a2ui.ObjectOf(a2ui.M("n", a2ui.NumberValue(float64(g.acts))))})
	if err != nil {
		panic(err)
	}
	g.cUI.Set(g.events)
}

// chaffSpan is from a side's first CHAFF frame to its last: inside it the
// side is chaffing throughout, when its input never pauses for longer
// than the linger.
func chaffSpan(t *testing.T, log []muxed) (first, last time.Time) {
	t.Helper()
	for _, d := range log {
		if d.kind == kindChaff {
			if first.IsZero() {
				first = d.at
			}
			last = d.at
		}
	}
	if first.IsZero() {
		t.Fatal("the side never chaffed")
	}
	return first, last
}

// tickOf is the datagrams a side sent at one instant.
type tickOf struct {
	at time.Time
	ds []muxed
}

// ticksIn groups what a side sent from from to to, inclusive, by instant.
func ticksIn(log []muxed, from, to time.Time) []tickOf {
	var out []tickOf
	for _, d := range log {
		if d.at.Before(from) || d.at.After(to) {
			continue
		}
		if len(out) == 0 || !out[len(out)-1].at.Equal(d.at) {
			out = append(out, tickOf{at: d.at})
		}
		out[len(out)-1].ds = append(out[len(out)-1].ds, d)
	}
	return out
}

// checkOneGrid says that, from from to to, the side sent on one tick grid,
// on every tick, exactly one datagram per tick, but for a burst of
// fragments from one channel, which goes whole on its tick (§9.1.1). It
// gives back how many ticks carried a burst.
func checkOneGrid(t *testing.T, side string, log []muxed, from, to time.Time) (bursts int) {
	t.Helper()
	ticks := ticksIn(log, from, to)
	if want := int(to.Sub(from)/chaffTick) + 1; len(ticks) != want {
		t.Errorf("the %s sent on %d instants in %v; one grid has %d ticks there", side, len(ticks), to.Sub(from), want)
	}
	for i, tk := range ticks {
		if i > 0 && tk.at.Sub(ticks[i-1].at) != chaffTick {
			t.Errorf("the %s sent %v after its last send, off the %v grid", side, tk.at.Sub(ticks[i-1].at), chaffTick)
		}
		if len(tk.ds) == 1 {
			continue
		}
		bursts++
		for _, d := range tk.ds {
			if !d.data || d.kind != tk.ds[0].kind {
				t.Errorf("the %s sent %d datagrams on one tick, not all fragments of one channel: %+v", side, len(tk.ds), tk.ds)
				break
			}
		}
	}
	return bursts
}

// busy types irregularly on the terminal, sends UI events on the client
// and, with serverUI, changes the UI on the server, all at seeded times
// that keep both sides chaffing, for about dur.
func (g *gridPair) busy(seed uint64, dur time.Duration, serverUI bool) {
	var wg sync.WaitGroup
	every := func(lo, hi int, f func(i int)) {
		r := rand.New(rand.NewPCG(seed, uint64(lo)))
		wg.Go(func() {
			end := time.Now().Add(dur)
			for i := 0; time.Now().Before(end); i++ {
				f(i)
				time.Sleep(time.Duration(lo+r.IntN(hi-lo))*time.Millisecond + 3*time.Millisecond)
			}
		})
	}
	every(60, 400, func(i int) { g.typeKey(string(rune('a' + i%26))) })
	every(90, 300, func(i int) { g.act(string(rune('A' + i%26))) })
	if serverUI {
		every(50, 200, func(i int) { g.sUI.Set(newBoard(fmt.Sprintf("progress %d", i))) })
	}
	wg.Wait()
}

func TestTwoEndpointsOnOneGridSendOneDatagramPerTick(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			g.busy(1, 8*time.Second, true)
			time.Sleep(5 * time.Second)

			for _, side := range []struct {
				name string
				log  []muxed
			}{{"client", g.cMux.sent()}, {"server", g.sMux.sent()}} {
				from, to := chaffSpan(t, side.log)
				if bursts := checkOneGrid(t, side.name, side.log, from, to); bursts > 0 {
					t.Errorf("the %s sent %d bursts; nothing it had was over one fragment", side.name, bursts)
				}
				kinds := map[byte]int{}
				for _, tk := range ticksIn(side.log, from, to) {
					kinds[tk.ds[0].kind]++
				}
				if kinds[kindTerminal] == 0 || kinds[kindUI] == 0 || kinds[kindChaff] == 0 {
					t.Errorf("the %s's ticks carried %d terminal, %d UI and %d chaff datagrams; want some of each", side.name, kinds[kindTerminal], kinds[kindUI], kinds[kindChaff])
				}
			}
		})
	})
}

// firstMuxedDataAfter is the index of the first datagram at or after at that
// carried a fragment, or -1.
func firstMuxedDataAfter(log []muxed, at time.Time) int {
	for i, d := range log {
		if d.data && !d.at.Before(at) {
			return i
		}
	}
	return -1
}

// checkTerminalThenUI says that the first data the side sent at or after
// at was the terminal's, alone on its tick, and that the UI's went on the
// next tick.
func checkTerminalThenUI(t *testing.T, side string, log []muxed, at time.Time) {
	t.Helper()
	i := firstMuxedDataAfter(log, at)
	if i < 0 || i+1 >= len(log) {
		t.Fatalf("the %s sent no data after both channels had some", side)
	}
	term, next := log[i], log[i+1]
	if term.kind != kindTerminal {
		t.Errorf("the %s's first datagram on the tick was kind %#x; the terminal goes first", side, term.kind)
	}
	if next.at.Equal(term.at) {
		t.Errorf("the %s sent a second datagram (kind %#x) on the terminal's tick", side, next.kind)
	}
	if next.at.Sub(term.at) != chaffTick || next.kind != kindUI || !next.data {
		t.Errorf("after the terminal's tick the %s sent kind %#x (data %v) %v later; want the UI's data on the next tick", side, next.kind, next.data, next.at.Sub(term.at))
	}
}

func TestTheTerminalGoesBeforeTheUIOnATick(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			// The first key starts both grids. Then, between two of the
			// client's ticks, a key and a UI event come at one instant.
			g.typeKey("a")
			time.Sleep(107 * time.Millisecond)
			clientBoth := time.Now()
			g.typeKey("b")
			g.act("A")
			// Then, between two of the server's ticks and long after its
			// last echo, its screen and its UI change at one instant; both
			// wait the same 8 ms to collect more (§6.2).
			time.Sleep(493 * time.Millisecond)
			serverBoth := time.Now()
			g.sTerm.Set(newBoard("output nobody typed"))
			g.sUI.Set(newBoard("progress 1"))
			time.Sleep(3 * time.Second)

			checkTerminalThenUI(t, "client", g.cMux.sent(), clientBoth)
			checkTerminalThenUI(t, "server", g.sMux.sent(), serverBoth)
		})
	})
}

func TestABurstOfFragmentsGoesWholeOnOneTick(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			// About five fragments that do not compress.
			big := randomText(7, 5000)
			var wg sync.WaitGroup
			wg.Go(func() {
				time.Sleep(1503 * time.Millisecond)
				g.sUI.Set(newBoard(big))
			})
			g.busy(2, 4*time.Second, false)
			wg.Wait()
			time.Sleep(5 * time.Second)
			if b, _ := g.cUI.Remote(); b.text != big {
				t.Fatal("the big UI version never reached the client")
			}

			log := g.sMux.sent()
			from, to := chaffSpan(t, log)
			if bursts := checkOneGrid(t, "server", log, from, to); bursts != 1 {
				t.Errorf("the server sent %d bursts; want the one of the big UI version", bursts)
			}
			for _, tk := range ticksIn(log, from, to) {
				if len(tk.ds) > 1 && (tk.ds[0].kind != kindUI || len(tk.ds) < 5) {
					t.Errorf("a burst of %d datagrams of kind %#x; want the UI's version, whole", len(tk.ds), tk.ds[0].kind)
				}
			}
			cLog := g.cMux.sent()
			cFrom, cTo := chaffSpan(t, cLog)
			checkOneGrid(t, "client", cLog, cFrom, cTo)
		})
	})
}

func TestInputOnTheUIChannelStartsTheClientsChaff(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			acted := time.Now()
			g.act("A")
			time.Sleep(5 * time.Second)

			log := g.cMux.sent()
			i := firstMuxedDataAfter(log, acted)
			if i < 0 || !log[i].at.Equal(acted) || log[i].kind != kindUI {
				t.Fatal("the UI event did not go at once on the UI channel")
			}
			from, to := chaffSpan(t, log)
			if from.Sub(acted) != chaffTick {
				t.Errorf("the client's chaff began %v after the UI event; want a tick", from.Sub(acted))
			}
			if linger := to.Sub(acted); linger < clientLingerMin-chaffTick || linger > clientLingerMin+clientLingerSpread+chaffTick {
				t.Errorf("the chaff ended %v after the UI event; want 1 to 2 s", linger)
			}
			checkOneGrid(t, "client", log, acted, to)
			// The server chaffs on the client's CHAFF frames, whatever
			// channel the input was on (§9.1.2).
			chaffSpan(t, g.sMux.sent())
			if events, _ := g.sUI.Remote(); events.Len() != 1 || events.Since(0)[0].Action.Source != "A" {
				t.Errorf("the server's UI event stream holds %+v; want the one action", events.Since(0))
			}
		})
	})
}

func TestEveryDatagramOnTheGridIsAtLeastTheChaffSize(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			g.busy(3, 6*time.Second, true)
			time.Sleep(5 * time.Second)
			for _, side := range []struct {
				name string
				log  []muxed
				size int
			}{{"client", g.cMux.sent(), clientChaffSize}, {"server", g.sMux.sent(), serverChaffSize}} {
				from, to := chaffSpan(t, side.log)
				seen := map[byte]bool{}
				for _, tk := range ticksIn(side.log, from, to) {
					for _, d := range tk.ds {
						seen[d.kind] = true
						// Nothing here is over one small fragment, so each
						// is the chaff size exactly, not only at least.
						if d.sealed != side.size {
							t.Errorf("the %s sent a datagram of kind %#x of %d bytes while chaffing; want %d", side.name, d.kind, d.sealed, side.size)
						}
					}
				}
				if !seen[kindTerminal] || !seen[kindUI] {
					t.Errorf("the %s's ticks did not carry both channels", side.name)
				}
			}
		})
	})
}

func TestAnEndpointWhoseRunEndsLeavesTheGrid(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		overGrid(t, 30*time.Millisecond, func(g *gridPair) {
			time.Sleep(time.Second)
			g.stopUI()
			time.Sleep(10 * time.Millisecond)
			stopped := time.Now()
			for i := range 60 {
				g.typeKey(string(rune('a' + i%26)))
				time.Sleep(97 * time.Millisecond)
			}
			time.Sleep(5 * time.Second)
			log := g.cMux.sent()
			for _, d := range log {
				if d.kind == kindUI && d.at.After(stopped) {
					t.Fatalf("the client sent a UI datagram %v after the UI's Run ended", d.at.Sub(stopped))
				}
			}
			from, to := chaffSpan(t, log)
			checkOneGrid(t, "client", log, from, to)
		})
	})
}

func TestAGridTakesOneEndpointOfEachChannelAndOneSide(t *testing.T) {
	cfg := Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit}
	panics := func(what string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", what)
			}
		}()
		f()
	}
	c, _ := symmetric(0)
	g := NewGrid(chaffEnd{c}, Client, false)
	cfg.Grid = g
	NewEndpoint[*userinput.Stream, *board](c, cfg, userinput.NewStream(), newBoard(""))
	panics("a second terminal endpoint", func() {
		NewEndpoint[*userinput.Stream, *board](c, cfg, userinput.NewStream(), newBoard(""))
	})
	server := cfg
	server.Role, server.Channel = Server, UI
	panics("a server endpoint on a client's grid", func() {
		NewEndpoint[*userinput.Stream, *board](c, server, userinput.NewStream(), newBoard(""))
	})
	local := cfg
	local.Local, local.Channel = true, UI
	panics("a local endpoint on a grid that is not", func() {
		NewEndpoint[*userinput.Stream, *board](c, local, userinput.NewStream(), newBoard(""))
	})
	ui := cfg
	ui.Channel = UI
	NewEndpoint[*userinput.Stream, *board](c, ui, userinput.NewStream(), newBoard(""))
}

// TestAFailedTurnEndsOnlyItsOwnEndpointsRun is §9.1.4's errors rule: when
// the UI's turn fails on a tick that the terminal's Run does, the UI's own
// Run ends with the error, and the terminal's Run goes on with its ticks.
// The UI's Run starts only after the failed tick, so the terminal's Run is
// the one that did it.
func TestAFailedTurnEndsOnlyItsOwnEndpointsRun(t *testing.T) {
	needNetsim(t)
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(1)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		n.Connect(ch, sh, netsim.LinkParams{Delay: 30 * time.Millisecond})
		n.Connect(sh, ch, netsim.LinkParams{Delay: 30 * time.Millisecond})
		cc, err := ch.Listen(clientAddr)
		if err != nil {
			t.Fatal(err)
		}
		sc, err := sh.Listen(serverAddr)
		if err != nil {
			t.Fatal(err)
		}
		cm, sm := newMuxSim(cc, serverAddr), newMuxSim(sc, clientAddr)
		defer close(cm.done)
		defer close(sm.done)
		cGrid := NewGrid(cm, Client, false)
		cTerm := NewEndpoint(muxChannel{cm, kindTerminal, cm.term},
			Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit, Grid: cGrid, Channel: Terminal},
			userinput.NewStream(), newBoard(""))
		sTerm := NewEndpoint(muxChannel{sm, kindTerminal, sm.term},
			Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes},
			newBoard(""), userinput.NewStream())
		// A one-byte chunk makes a diff of 1<<16 bytes that do not
		// compress more fragments than an instruction may have (§3).
		cUI := NewEndpoint(muxChannel{cm, kindUI, cm.ui},
			Config{Role: Client, MaxPayload: HeaderMax + padTrailer + 1, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit, Grid: cGrid, Channel: UI},
			newBoard(""), newBoard(""))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		termDone, sDone := make(chan error, 1), make(chan error, 1)
		go func() { termDone <- cTerm.Run(ctx) }()
		go func() { sDone <- sTerm.Run(ctx) }()

		keys := userinput.NewStream()
		typeKey := func(k string) {
			keys.Type([]byte(k))
			cTerm.Set(keys)
		}
		time.Sleep(time.Second)
		typeKey("a")
		big := make([]byte, 1<<16)
		rng := rand.New(rand.NewPCG(1, 2))
		for i := range big {
			// Never 0xff, which board refuses.
			big[i] = byte(rng.IntN(0xff))
		}
		cUI.Set(newBoard(string(big)))
		time.Sleep(10 * chaffTick)

		uiDone := make(chan error, 1)
		go func() { uiDone <- cUI.Run(ctx) }()
		select {
		case err := <-uiDone:
			if err == nil || !strings.Contains(err.Error(), "too big to send") {
				t.Fatalf("the UI's Run ended with %v; want the error of its failed turn", err)
			}
		case <-time.After(time.Second):
			t.Fatal("the UI's Run did not end after its turn failed")
		}
		select {
		case err := <-termDone:
			t.Fatalf("the terminal's Run ended with %v when the UI's turn failed", err)
		default:
		}

		failed := time.Now()
		typeKey("b")
		time.Sleep(5 * time.Second)
		s, _ := sTerm.Remote()
		var typed []byte
		for _, e := range s.Since(0) {
			typed = append(typed, e.Keys...)
		}
		if string(typed) != "ab" {
			t.Errorf("the server has the keys %q; want %q", typed, "ab")
		}
		log := cm.sent()
		var ticked bool
		for _, d := range log {
			if d.kind == kindUI {
				t.Errorf("the client sent a UI datagram %v after it was made", d.at.Sub(failed))
			}
			if d.kind == kindChaff && d.at.After(failed) {
				ticked = true
			}
		}
		if !ticked {
			t.Error("the client's grid did not tick after the UI's turn failed")
		}
		cancel()
		for _, done := range []chan error{termDone, sDone} {
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		}
	})
}
