package client

import (
	"context"
	"fmt"
)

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
