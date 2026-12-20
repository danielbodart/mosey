package client

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// fakeUI is the UI's SSP endpoint: the test gives it the server's states
// and acknowledges what the client set.
type fakeUI struct {
	mu      sync.Mutex
	set     *a2ui.Events
	acked   *a2ui.Events
	remote  *a2ui.Surfaces
	changed chan struct{}
	ackedCh chan struct{}
}

func newFakeUI() *fakeUI {
	return &fakeUI{set: a2ui.NewEvents(), acked: a2ui.NewEvents(), remote: a2ui.NewSurfaces(),
		changed: make(chan struct{}, 1), ackedCh: make(chan struct{}, 1)}
}

func (f *fakeUI) Run(ctx context.Context) error { <-ctx.Done(); return nil }
func (f *fakeUI) Set(e *a2ui.Events) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set = e.Clone()
}
func (f *fakeUI) Remote() (*a2ui.Surfaces, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.remote, 0
}
func (f *fakeUI) RemoteChanged() <-chan struct{} { return f.changed }
func (f *fakeUI) Acked() (*a2ui.Events, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acked.Clone(), 0
}
func (f *fakeUI) AckedChanged() <-chan struct{} { return f.ackedCh }

// arrive is a new UI state from the server.
func (f *fakeUI) arrive(s *a2ui.Surfaces) {
	f.mu.Lock()
	f.remote = s
	f.mu.Unlock()
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

// ackAll is the server's ack of everything the client set.
func (f *fakeUI) ackAll() {
	f.mu.Lock()
	f.acked = f.set.Clone()
	f.mu.Unlock()
	select {
	case f.ackedCh <- struct{}{}:
	default:
	}
}

// sent is how many events the client has set.
func (f *fakeUI) sent() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.set.Len()
}

// fakeSurfaces records the states it is given and holds the presses.
type fakeSurfaces struct {
	mu      sync.Mutex
	shown   []*a2ui.Surfaces
	actions chan a2ui.ActionEvent
}

func (p *fakeSurfaces) Surfaces(s *a2ui.Surfaces) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shown = append(p.shown, s)
}
func (p *fakeSurfaces) Actions() <-chan a2ui.ActionEvent { return p.actions }
func (p *fakeSurfaces) got() []*a2ui.Surfaces {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.shown)
}

// runUI runs a uiChannel over ep and paint until the test ends.
func runUI(t *testing.T, ep *fakeUI, paint *fakeSurfaces, screen <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	u := &uiChannel{ep: ep, events: a2ui.NewEvents(), paint: paint, screen: screen, log: slog.New(slog.DiscardHandler)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// No surface before the screen (ui.md §3.8): a UI state that comes
// first is held, and the newest one shows when the first screen comes.
// After that each new state shows.
func TestASurfaceWaitsForTheFirstScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ep := newFakeUI()
		paint := &fakeSurfaces{}
		screen := make(chan struct{})
		runUI(t, ep, paint, screen)

		first, second, third := a2ui.NewSurfaces(), a2ui.NewSurfaces(), a2ui.NewSurfaces()
		ep.arrive(first)
		synctest.Wait()
		ep.arrive(second)
		synctest.Wait()
		if got := paint.got(); len(got) != 0 {
			t.Fatalf("before the first screen the painter got %d states, want none", len(got))
		}
		close(screen)
		synctest.Wait()
		if got := paint.got(); len(got) != 1 || got[0] != second {
			t.Fatalf("at the first screen the painter got %v, want the newest state only", got)
		}
		ep.arrive(third)
		synctest.Wait()
		if got := paint.got(); len(got) != 2 || got[1] != third {
			t.Fatalf("after the first screen the painter got %v, want each new state", got)
		}
	})
}

// The first screen is the first drawn grid that holds HOST, which comes
// with ROOT (screen.md §5.8). The empty version 0 is not one.
func TestTheFirstScreenIsTheFirstGridWithItsHost(t *testing.T) {
	f := newFirstScreen()
	f.drew(screen.FromServer())
	select {
	case <-f.ready:
		t.Fatal("version 0, which has no HOST, counted as the first screen")
	default:
	}
	g := screen.NewGrid(80, 24)
	g.Host = "far"
	f.drew(g)
	select {
	case <-f.ready:
	default:
		t.Fatal("a grid with its HOST did not count as the first screen")
	}
	f.drew(g) // once only: a second close would panic
}

// press is an action whose event body is a little over size bytes.
func press(size int) a2ui.ActionEvent {
	return a2ui.ActionEvent{Name: "go", Source: "b", Context: a2ui.ObjectOf(a2ui.M("k", a2ui.StringValue(strings.Repeat("x", size))))}
}

// The client takes a press only while the events that wait are under
// MaxPendingInput (ui.md §6, ssp.md §10.1). The rest wait in the
// painter's channel, and go when the server acknowledges.
func TestAPressWaitsWhileTheUIEventsAreFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ep := newFakeUI()
		const n = 64
		paint := &fakeSurfaces{actions: make(chan a2ui.ActionEvent, n)}
		runUI(t, ep, paint, make(chan struct{}))
		for range n {
			paint.actions <- press(2000)
		}
		synctest.Wait()
		taken := ep.sent()
		if taken == 0 || taken >= n {
			t.Fatalf("the client took %d of %d presses of about 2 KB, want it to stop near %d bytes", taken, n, a2ui.MaxPendingInput)
		}
		if left := uint64(len(paint.actions)); taken+left != n {
			t.Fatalf("%d taken and %d waiting, want %d in all", taken, left, n)
		}
		ep.ackAll()
		synctest.Wait()
		if got := ep.sent(); got <= taken {
			t.Fatalf("after the ack the client has taken %d presses, want more than %d", got, taken)
		}
	})
}

// A press whose event breaks a bound of ui.md §6 is logged and not sent;
// the stream is as it was, and the next press goes.
func TestARefusedPressIsDroppedAndTheNextGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ep := newFakeUI()
		paint := &fakeSurfaces{actions: make(chan a2ui.ActionEvent, 2)}
		runUI(t, ep, paint, make(chan struct{}))
		paint.actions <- press(a2ui.MaxKeyEvent)
		paint.actions <- press(10)
		synctest.Wait()
		if got := ep.sent(); got != 1 {
			t.Fatalf("the stream holds %d events, want only the press within the bound", got)
		}
	})
}

// The terminal client has no SurfacePainter, so it never offers ui
// (ui.md §3.4, §9); a client with one does.
func TestTheTerminalClientNeverOffersUI(t *testing.T) {
	for _, agent := range []bool{false, true} {
		if o := (&Session{}).offer(agent); slices.Contains(o.Channels, handshake.ChannelUI) {
			t.Errorf("with agent %v the terminal client offers %v, want no ui", agent, o.Channels)
		}
		if o := (&Session{Surfaces: &fakeSurfaces{}}).offer(agent); !slices.Contains(o.Channels, handshake.ChannelUI) {
			t.Errorf("with agent %v a client with a SurfacePainter offers %v, want ui", agent, o.Channels)
		}
	}
}

// ui.md §5.6: a marked press's own array is zeroed once the stream holds
// the event, and the stream's body once the server acknowledges it, in
// every SSP state that the endpoint keeps.
func TestTheClientKeepsNoMarkedEventPastTheAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ep := newFakeUI()
		paint := &fakeSurfaces{actions: make(chan a2ui.ActionEvent, 1)}
		runUI(t, ep, paint, make(chan struct{}))
		field := []byte("hunter2")
		press := a2ui.ActionEvent{Seq: 1, Name: "ok", Source: "ok", Secret: true,
			Context: a2ui.ObjectOf(a2ui.M("pass", a2ui.SharedString(field)))}.Detach()
		paint.actions <- press
		synctest.Wait()
		if v := press.Context.O[0].V.S; v != string(make([]byte, 7)) {
			t.Errorf("the press keeps its value: %q", v)
		}
		if string(field) != "hunter2" {
			t.Error("the pump zeroed the renderer's field, not the press's own copy")
		}
		ep.mu.Lock()
		set := ep.set
		ep.mu.Unlock()
		if !bytes.Contains(set.Diff(a2ui.NewEvents()), []byte("hunter2")) {
			t.Fatal("the stream does not send the value")
		}
		ep.ackAll()
		synctest.Wait()
		if bytes.Contains(set.Diff(a2ui.NewEvents()), []byte("hunter2")) {
			t.Error("a state keeps the value after the ack")
		}
	})
}
