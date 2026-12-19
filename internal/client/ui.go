package client

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// SurfacePainter shows a session's UI state and gives the user's presses
// back (ui.md §3.8, §9). A frontend that has one is a renderer of
// surfaces, and only such a client offers the channel type ui
// [G20 (10)]. moseygui has one; the terminal client never does.
type SurfacePainter interface {
	// Surfaces is the whole UI state, each time it changes, once the
	// connection's first screen has come (ui.md §3.8). s is never changed
	// in place, so the painter may keep it. A new link (R3) starts from
	// its own state, which replaces what the painter shows.
	Surfaces(s *a2ui.Surfaces)
	// Actions is the presses, each resolved from the client's copy of
	// the data model (ui.md §6). The client takes one only while the
	// events that wait are under a2ui.MaxPendingInput; until then a press
	// waits in the channel, as keys wait in the terminal. Nil is no
	// presses.
	Actions() <-chan a2ui.ActionEvent
}

// runner is an SSP endpoint as withUI runs it.
type runner interface {
	Run(ctx context.Context) error
}

// withUI is the terminal's endpoint with the UI's beside it, on one
// connection (ui.md §3.8). The loop sees the terminal's endpoint only:
// prediction, the renderer and the white bar stay on it. Run runs both,
// because each endpoint is on the connection's chaff grid until its Run
// ends (ssp.md §9.1.4).
type withUI[L, R any] struct {
	syncer[L, R]
	ui runner
}

// Run runs both endpoints until either ends, and gives that one's error.
// A UI endpoint that fails, for a server that broke SSP on the UI
// channel, ends the link as the terminal's does: both are the one
// connection's (ui.md §3.2).
func (w withUI[L, R]) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 2)
	go func() { errs <- w.syncer.Run(ctx) }()
	go func() {
		if err := w.ui.Run(ctx); err != nil {
			errs <- fmt.Errorf("on the UI channel: %w", err)
			return
		}
		errs <- nil
	}()
	first := <-errs
	cancel()
	<-errs
	return first
}

// firstScreen closes ready once the loop has drawn a screen of the link
// that holds ROOT and HOST (screen.md §5.8). The surfaces then show after
// the first screen, never before it (ui.md §3.8).
type firstScreen struct {
	ready chan struct{}
	once  sync.Once
}

func newFirstScreen() *firstScreen { return &firstScreen{ready: make(chan struct{})} }

// drew is the loop's report of a screen it drew. A grid with a HOST is a
// first screen that the client took: HOST is never cleared, and the
// client refuses a first screen that lacks ROOT or HOST (screen.md §4.10,
// §5.8). ROOT is a flag, so only HOST can show that the facts came.
func (f *firstScreen) drew(g *screen.Grid) {
	if g.Host != "" {
		f.once.Do(func() { close(f.ready) })
	}
}

// uiEndpoint is the part of the UI's SSP endpoint that uiChannel drives
// (ui.md §3.1): the client's event stream out, the server's surfaces in.
type uiEndpoint interface {
	Run(ctx context.Context) error
	Set(local *a2ui.Events)
	Remote() (*a2ui.Surfaces, uint64)
	RemoteChanged() <-chan struct{}
	Acked() (*a2ui.Events, uint64)
	AckedChanged() <-chan struct{}
}

// uiChannel is the client's side of the UI channel on one link: its SSP
// endpoint, the event stream the client appends to, and the painter that
// shows the surfaces and gives the presses (ui.md §3.8, §6).
type uiChannel struct {
	ep     uiEndpoint
	events *a2ui.Events
	paint  SurfacePainter
	// screen closes when the link's first screen is drawn (firstScreen):
	// until then the surfaces are held (ui.md §3.8).
	screen <-chan struct{}
	log    *slog.Logger
}

// Run runs the endpoint, and beside it the pump that shows the surfaces
// and appends the presses, until the endpoint ends. Its error is the
// endpoint's: the pump only logs.
func (u *uiChannel) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.pump(ctx)
	}()
	err := u.ep.Run(ctx)
	cancel()
	<-done
	return err
}

// pump shows each new UI state once the first screen has come, and
// appends each press to the event stream while it has room.
//
// No surface before the screen (ui.md §3.8): a surface's frame needs the
// screen's ROOT and HOST (§13), and the two channels have no common
// order, so a UI state can come first. The endpoint applies it and keeps
// the newest; the pump shows that one when the screen comes.
func (u *uiChannel) pump(ctx context.Context) {
	// The link ends: no state of it is sent again, so no secret stays in
	// its stream (ui.md §5.6 rule 2).
	defer func() { u.events.WipeSecrets(u.events.Len()) }()
	screen := u.screen
	actions := u.paint.Actions()
	for {
		in := actions
		if u.full() {
			// The events that wait are at the bound (ui.md §6, ssp.md
			// §10.1): take no press until the server acknowledges more.
			in = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-screen:
			screen = nil
			u.show()
		case <-u.ep.RemoteChanged():
			if screen == nil {
				u.show()
			}
		case <-u.ep.AckedChanged():
			// Room may have come: the loop looks again. The server has
			// the events it acknowledged, so their secrets go (ui.md
			// §5.6 rule 2): no diff reads them again.
			acked, _ := u.ep.Acked()
			u.events.WipeSecrets(acked.Len())
		case a, ok := <-in:
			if !ok {
				actions = nil
				continue
			}
			if ctx.Err() != nil {
				// The link ends, and select chose the press over ctx.Done
				// at random. A press put in this link's stream would go
				// with it, so the pump says so: the press is lost, as a
				// key that waits unacknowledged at a reconnect is.
				u.log.Warn("a press lost: the link ended", "action", a.Name)
				a.Secret.Wipe()
				return
			}
			err := u.events.Act(a)
			// Act made the stream's own copy: the press's secret goes
			// (ui.md §5.6 rule 2).
			a.Secret.Wipe()
			if err != nil {
				// The renderer sends no action that breaks a bound of
				// ui.md §6; it logs it, and the stream is as it was.
				u.log.Warn("an action not sent", "err", err)
				continue
			}
			u.ep.Set(u.events)
		}
	}
}

// show gives the painter the endpoint's newest UI state.
func (u *uiChannel) show() {
	s, _ := u.ep.Remote()
	u.paint.Surfaces(s)
}

// full says whether the events past the acknowledged ones are at
// a2ui.MaxPendingInput. proto consumes an action as it reads it, so what
// it acknowledged is what it consumed (ui.md §6).
func (u *uiChannel) full() bool {
	acked, _ := u.ep.Acked()
	return u.events.EncodedSince(acked.Len()) >= a2ui.MaxPendingInput
}
