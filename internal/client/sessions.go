package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// sessionsOffer is a sessions connection's hello (transport.md §3.6,
// ui.md §3.7): ui alone, no terminal and no forwarding type [D: Dan,
// 2026-12-13].
var sessionsOffer = transport.Offer{Channels: []handshake.ChannelType{handshake.ChannelUI}}

// DialSessions opens the sessions list of the host o.SSH and runs it
// until ctx is done or the connection ends (ui.md §3.7, §7.1). The host
// is bootstrapped over SSH as for a session, with the probe and the line
// !attach=sessions; its launcher starts a sessions session, whose proto
// sends the list on the UI channel (server.md §2.16). paint shows the
// list and gives the presses back. The agent is never forwarded: a
// sessions session has no shell to use it. A host with no mosey is not
// copied to: a click on a list cannot give D7's consent, so the error
// says to open a session there first [D: Claude, 2026-12-13, Dan's
// standing call]. When ctx is done the client ends the connection with
// END, so the session ends at once (server.md §2.12).
func DialSessions(ctx context.Context, o Options, paint SurfacePainter) error {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	a := o.SSH
	a.Protocol = probeProtocol
	a.ForwardAgent = false
	if err := a.Check(); err != nil {
		return err
	}
	key, err := handshake.NewOneShotKey()
	if err != nil {
		return fail(err, "making a key: %v", err)
	}
	defer key.Wipe()
	b := &spawn{
		ssh: a,
		line: bootstrap.ClientLine{
			Attach: bootstrap.AttachSessions,
			// A sessions session has no pty, but the line's size is
			// mandatory (bootstrap.md §6.2): the default size, which
			// nothing reads.
			Cols:   uint16(defaultSize.Cols),
			Rows:   uint16(defaultSize.Rows),
			Host:   o.Host,
			Public: key.PublicKey(),
		},
		stderr: o.Stderr,
		log:    o.Log,
		agent:  o.Agent,
	}
	line, cfg, err := b.run(ctx)
	var ns *bootstrap.NoServerError
	if errors.As(err, &ns) {
		return fail(err, "no mosey on %s: open a session there first, which offers to copy it", where(a))
	}
	if err != nil {
		return err
	}
	defer clear(line.PSK[:])
	server, pc, err := udpTo(ctx, line, cfg, o.Log)
	if err != nil {
		return fail(err, "%s: %v", where(a), err)
	}
	cred := credentialFrom(line)
	conn, err := dial(ctx, o.Log, pc, server, a.Destination, &cred, key, sessionsOffer)
	if err != nil {
		if errors.Is(err, handshake.ErrNoSessions) {
			return fail(err, "%s's mosey does not send a sessions list", where(a))
		}
		return err
	}
	defer conn.Close()
	return runSessions(ctx, conn, paint, o.Log)
}

// runSessions runs the UI channel of conn, a sessions connection, with
// paint, until ctx is done or the connection ends. The UI's endpoint is
// the only one on the chaff grid (ui.md §3.3). There is no terminal and
// so no first screen: the list shows as it comes, because its frame
// takes the server from the client's own path (ui.md §3.7, §3.8).
func runSessions(ctx context.Context, conn *transport.Conn, paint SurfacePainter, log *slog.Logger) error {
	local := !conn.Jumped() && conn.Peer().Addr().Unmap().IsLoopback()
	grid := ssp.NewGrid(conn, ssp.Client, local)
	events := a2ui.NewEvents()
	ep := ssp.NewEndpoint(conn.UI(), ssp.Config{
		Role:           ssp.Client,
		MaxPayload:     conn.MaxPayload(),
		FrameOverhead:  transport.FrameOverhead,
		MaxRemoteBytes: a2ui.MaxUIDiff,
		Local:          local,
		Grid:           grid,
		Channel:        ssp.UI,
	}, events.Clone(), a2ui.NewSurfaces())
	shown := make(chan struct{})
	close(shown)
	u := &uiChannel{ep: ep, events: events, paint: paint, screen: shown, log: log}

	parent := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		for {
			select {
			case ev := <-conn.Events():
				if e, ok := ev.(transport.Ended); ok {
					cancel(fmt.Errorf("%w: %v", transport.ErrEnded, e.Reason))
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	err := u.Run(ctx)
	if parent.Err() != nil {
		// The user closed the list: END tells the server at once.
		conn.End(transport.EndDetached)
		return parent.Err()
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return fmt.Errorf("ssp on the UI channel: %w", err)
}
