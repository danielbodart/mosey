package client

import (
	"context"
	"errors"
	"testing"
)

// uiRunner is a UI endpoint whose Run ends with fail's error, or when
// its context is done; stopped closes when it returns.
type uiRunner struct {
	fail    chan error
	stopped chan struct{}
}

func (u *uiRunner) Run(ctx context.Context) error {
	defer close(u.stopped)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-u.fail:
		return err
	}
}

// A UI endpoint that fails ends the link, as the terminal's does: both
// are the one connection's (ui.md §3.2). The terminal's endpoint stops
// too, so that it leaves the grid.
func TestAUIEndpointThatFailsEndsTheLink(t *testing.T) {
	term := newFakeSync()
	ui := &uiRunner{fail: make(chan error, 1), stopped: make(chan struct{})}
	broke := errors.New("a UI diff of 3 bytes")
	ui.fail <- broke
	err := withUI[*fakeInput, *fakeScreen]{syncer: term, ui: ui}.Run(context.Background())
	if !errors.Is(err, broke) {
		t.Fatalf("Run = %v, want the UI endpoint's error", err)
	}
}

// The terminal's endpoint that fails ends the link with its own error,
// unwrapped, so the loop still tells an END from a failure; the UI's
// endpoint has returned when Run does.
func TestATerminalEndpointThatFailsEndsTheLinkAndStopsTheUIEndpoint(t *testing.T) {
	term := newFakeSync()
	ui := &uiRunner{fail: make(chan error), stopped: make(chan struct{})}
	broke := errors.New("the transport ended")
	go func() { term.fail <- broke }()
	err := withUI[*fakeInput, *fakeScreen]{syncer: term, ui: ui}.Run(context.Background())
	if err != broke {
		t.Fatalf("Run = %v, want the terminal endpoint's error", err)
	}
	select {
	case <-ui.stopped:
	default:
		t.Fatal("Run returned while the UI endpoint still ran")
	}
}
