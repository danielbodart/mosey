package client

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/jump"
)

// dialJump makes a jump connection to A, the carrier of -J (jump.md §5.1):
// A is bootstrapped over SSH as for a session (D6, D7), with the probe,
// the upload if needed and the launcher, and a line of !attach=jump. A's
// launcher starts a jump session, which has no terminal, and the client
// dials it with a hello of direct-tcp and direct-udp only. The agent is
// never forwarded to A (§5.2): a jump session has no shell to use it. a is
// A's SSH, resolved with A's own config (ssh.md §3.10).
//
// The carrier then sends its own keepalives (§5.3). Its errors are for
// the user, as Run's are.
func dialJump(ctx context.Context, o Options, a bootstrap.SSH) (*jump.Carrier, error) {
	a.Protocol = probeProtocol
	a.ForwardAgent = false
	if err := a.Check(); err != nil {
		return nil, err
	}
	key, err := handshake.NewOneShotKey()
	if err != nil {
		return nil, fail(err, "making a key: %v", err)
	}
	defer key.Wipe()
	b := &spawn{
		ssh: a,
		line: bootstrap.ClientLine{
			Attach: bootstrap.AttachJump,
			// A jump session has no pty, but the line's size is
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
	if errors.As(err, &ns) && a.Probes() {
		// D7, as for a session: copy mosey to A with the user's consent,
		// and run the same line once more (bootstrap.md §4.7.8).
		if err := newCopier(o, a, b.cfg).copy(ctx, ns.Probe); err != nil {
			return nil, err
		}
		line, cfg, err = b.run(ctx)
		if errors.As(err, &ns) {
			return nil, fail(err, "copied mosey to %s, but it is still not found there", a.Destination)
		}
	}
	if err != nil {
		return nil, err
	}
	defer clear(line.PSK[:])
	server, pc, err := udpTo(ctx, line, cfg, o.Log)
	if err != nil {
		return nil, fail(err, "%s: %v", where(a), err)
	}
	return connectJump(ctx, pc, server, line, key, where(a), o.Log)
}

// connectJump is the second half of dialJump: the handshake with A's jump
// session at server, over pc, from the credential line A's bootstrap gave.
// Its errors are in the user's words for A, which is name (jump.md §9).
func connectJump(ctx context.Context, pc net.PacketConn, server netip.AddrPort, line bootstrap.CredentialLine, key *handshake.OneShotKey, name string, log *slog.Logger) (*jump.Carrier, error) {
	c, err := jump.Connect(ctx, pc, server, credentialFrom(line), key, name, log)
	if err != nil {
		return nil, jumpConnectError(ctx, err, name)
	}
	return c, nil
}

// jumpConnectError words a failed connect to A, which is name, for the
// user (jump.md §9). A connect the user gave up on is only that.
func jumpConnectError(ctx context.Context, err error, name string) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, handshake.ErrNoForwarding):
		return fail(err, "%s's mosey does not offer forwarding", name)
	}
	return fail(err, "connecting to %s as a jump host: %v", name, err)
}
