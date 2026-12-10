package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/sshconfig"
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
	if cfg.ProxyCommand != "" {
		// A's own UDP cannot follow A's ssh proxy (jump.md §7.6,
		// bootstrap.md §7.2), so say where it goes, as for a session.
		fmt.Fprintf(o.Stderr, "mosey: UDP goes straight to %s, not through the ssh proxy\n", server)
		o.Log.Info("ssh to the jump host went through a proxy; UDP does not", "server", server)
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

// oneHop is the line for a chain of more than one jump host (jump.md §3,
// §9): B's handshake does not fit through two jump connections (§8), so
// mosey allows one hop (§16, decision 1).
const oneHop = "ProxyJump through more than one host is not supported yet"

var errOneHop = errors.New("more than one jump host")

// route is B's way through the jump host A for one command (jump.md §7):
// the carrier, which is replaced when it goes (§7.5), the SSH runs to B,
// each on a direct-tcp stream on the carrier of the moment (§7.1), and
// B's flows, which move to each new carrier.
type route struct {
	// a is A's SSH, and o what a new carrier is dialled with.
	a bootstrap.SSH
	o Options
	// hops is the jump host in normal form, for the detach hint.
	hops string
	log  *slog.Logger
	// moved says that a flow moved to a new carrier: B's connection then
	// calls LocalAddressChanged, so B validates the new path (§7.5 step
	// 3, D21). The Session reads it as AddressChanged.
	moved chan struct{}

	// next, if set, is the next carrier after old, for a hand-up (§7.5
	// step 1): the connection that R3 gives to A's session. It is false
	// once A's session has ended, and keep then makes a jump connection
	// to A, as for -J. Only keep reads it.
	next func(ctx context.Context, old *jump.Carrier) (*jump.Carrier, bool)

	mu      sync.Mutex
	carrier *jump.Carrier
	flows   []*jump.Flow
	// dialErr is why the last stream to B failed, in the user's words.
	// mosey's own SSH prints nothing for it (sshclient), so the client
	// says it in one line (jump.md §9).
	dialErr error
	stop    context.CancelFunc
	kept    sync.WaitGroup
}

// throughJump connects to the jump host of b's config, if it names one
// (jump.md §3, §5), and returns b with every SSH run carried through it,
// and the route. With no jump host it returns b as it is and a nil route.
// A config that does not read is left for the bootstrap, which reads it
// again and says what is wrong in the usual words.
func throughJump(ctx context.Context, o Options, b bootstrap.SSH) (bootstrap.SSH, *route, error) {
	if b.Local() {
		return b, nil, nil
	}
	cfg, err := b.Resolve(ctx)
	if err != nil || cfg.ProxyJump == nil {
		return b, nil, nil
	}
	if len(cfg.ProxyJump) > 1 {
		return b, nil, fail(errOneHop, oneHop)
	}
	j, ok := b.Transport.(bootstrap.Jumper)
	if !ok {
		return b, nil, fail(errors.ErrUnsupported, "this SSH cannot go through a jump host")
	}
	a := hopSSH(b, cfg.ProxyJump[0])
	if acfg, err := a.Resolve(ctx); err == nil && acfg.ProxyJump != nil {
		// A's own ProxyJump makes a chain of two hops, which is the same
		// case (jump.md §3).
		return b, nil, fail(errOneHop, oneHop)
	}
	o.Log.Info("through a jump host", "jump", a.Destination, "destination", b.Destination)
	c, err := dialJump(ctx, o, a)
	if err != nil {
		return b, nil, err
	}
	r := &route{a: a, o: o, hops: cfg.ProxyJumpText, log: o.Log, carrier: c, moved: make(chan struct{}, 1)}
	b.Transport = j.Through(r.dialTCP)
	return b, r, nil
}

// hopSSH is the SSH to the jump host h, resolved as a destination of its
// own (ssh.md §3.10): with only -F of b's options, and h's user and port
// over A's own User and Port. -remote and -upload apply to A as to B:
// they say which mosey the far hosts run. A's SSH never forwards the
// agent (jump.md §5.2).
func hopSSH(b bootstrap.SSH, h sshconfig.Hop) bootstrap.SSH {
	name := h.String()
	opts := bootstrap.SSHOptions{Args: sshconfig.Request{Args: b.Options.Args}.ForHop(h).Args}
	// The word localhost alone is this machine with no ssh (bootstrap.md
	// §2.2); a jump host is an SSH login, as in OpenSSH. Jump is what
	// makes Local false: it is read only by Local for A, and the name
	// stays as the user typed it for every line about A (jump.md §9).
	opts.Jump = strings.EqualFold(name, bootstrap.LocalDestination)
	return bootstrap.SSH{
		Destination: name,
		Options:     opts,
		Self:        b.Self,
		Server:      b.Server,
		Batch:       b.Batch,
		Environ:     b.Environ,
		Transport:   hopTransport{Transport: b.Transport, hop: h},
	}
}

// hopTransport resolves the jump host as ssh does (sshconfig.ForHop):
// ssh://[user@]host[:port], so a user and a port in the hop come first.
type hopTransport struct {
	bootstrap.Transport
	hop sshconfig.Hop
}

func (t hopTransport) Resolve(ctx context.Context, _ string, o bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	return t.Transport.Resolve(ctx, "ssh://"+t.hop.String(), o)
}

// current is the carrier of the moment.
func (r *route) current() *jump.Carrier {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.carrier
}

// dialTCP is the dial of each SSH run to B (jump.md §7.1): a direct-tcp
// stream on the current carrier. A failure is kept for dialFailure.
func (r *route) dialTCP(ctx context.Context, host string, port uint16) (net.Conn, error) {
	conn, err := r.current().DialTCP(ctx, host, port)
	if err == nil {
		return conn, nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// ConnectTimeout, which bounds A's connect as it bounds a TCP
		// connect (ssh.md §4.1).
		err = fmt.Errorf("%s did not connect to %s in time: %w", where(r.a), net.JoinHostPort(host, strconv.Itoa(int(port))), err)
	}
	r.log.Info("no stream to the destination", "jump", where(r.a), "err", err)
	r.mu.Lock()
	r.dialErr = err
	r.mu.Unlock()
	return nil, err
}

// dialFailure is why the last stream to B failed, once, or nil.
func (r *route) dialFailure() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.dialErr
	r.dialErr = nil
	return err
}

// openFlow opens B's UDP on the current carrier (jump.md §7.2): to
// reached, the address the SSH stream that carried B's launcher reached,
// and the line's port. The line's addr is only logged. Flows that B's
// connection has closed are dropped from the list here: each R3 resume
// opens a flow and closes the old link's, and a steady carrier would
// otherwise keep them all.
func (r *route) openFlow(ctx context.Context, reached netip.Addr, line bootstrap.CredentialLine) (*jump.Flow, error) {
	f, err := r.current().OpenFlow(ctx, reached, line.Port, line.Addr)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flows = slices.DeleteFunc(r.flows, (*jump.Flow).Closed)
	r.flows = append(r.flows, f)
	return f, nil
}

// keep replaces the carrier each time it ends (jump.md §7.5), until
// close: a new jump connection to A, in batch mode with nothing asked and
// nothing copied, as R3's reconnect (bootstrap.md §9.2.2), tried again
// after R3's backoff. Each flow then moves to it, and moved tells B's
// connection.
func (r *route) keep(ctx context.Context) {
	ctx, r.stop = context.WithCancel(ctx)
	r.kept.Go(func() {
		for {
			old := r.current()
			select {
			case <-ctx.Done():
				return
			case <-old.Done():
			}
			r.log.Info("the carrier ended", "jump", where(r.a), "err", old.Err())
			c, ok := r.redial(ctx, old)
			if !ok {
				return
			}
			r.mu.Lock()
			r.carrier = c
			flows := r.flows
			r.flows = nil
			r.mu.Unlock()
			moved := false
			var live []*jump.Flow
			for _, f := range flows {
				switch err := f.Move(ctx, c); {
				case err == nil:
					moved = true
					live = append(live, f)
					r.log.Info("a flow moved", "jump", where(r.a), "to", f.To())
				case errors.Is(err, net.ErrClosed):
					// B's connection is gone; R3 makes its own flow.
				default:
					// The new carrier failed too, and the next turn of
					// the loop replaces it; or A refused the flow
					// (limit, forbidden, unreachable) on a healthy
					// carrier, and B is left to R3, which opens a flow
					// of its own. Either way the flow waits.
					r.log.Info("a flow did not move", "err", err)
					live = append(live, f)
				}
			}
			r.mu.Lock()
			r.flows = append(live, r.flows...)
			r.mu.Unlock()
			if moved {
				select {
				case r.moved <- struct{}{}:
				default:
				}
			}
		}
	})
}

// redial makes a new carrier to A, after old, trying until it has one or
// ctx ends. A hand-up's route takes the next connection to A's session
// while there is one (§7.5 step 1).
func (r *route) redial(ctx context.Context, old *jump.Carrier) (*jump.Carrier, bool) {
	if r.next != nil {
		if c, ok := r.next(ctx, old); ok {
			r.log.Info("a new carrier: the session's connection to A", "jump", where(r.a))
			return c, true
		}
		if ctx.Err() != nil {
			return nil, false
		}
		// A's session has ended: B stays, on a jump connection to A
		// (§12.3, §14.3).
		r.next = nil
	}
	o := r.o
	o.Stderr = &logLines{log: r.log}
	o.Upload, o.Ask = UploadNo, nil
	a := r.a
	a.Batch = true
	for n := 0; ; n++ {
		tctx, cancel := context.WithTimeout(ctx, ReconnectTry)
		c, err := dialJump(tctx, o, a)
		cancel()
		if err == nil {
			r.log.Info("a new carrier", "jump", where(r.a))
			return c, true
		}
		r.log.Info("no new carrier", "jump", where(r.a), "err", err)
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(reconnectBackoff(n)):
		}
	}
}

// localAddressChanged tells A of a new address of this client: only the
// carrier, since B sees only A's flow socket (jump.md §7.4).
func (r *route) localAddressChanged() { r.current().LocalAddressChanged() }

// close stops keep and ends the carrier, so A's jump session ends at once
// (jump.md §5.3).
func (r *route) close() {
	if r.stop != nil {
		r.stop()
	}
	r.kept.Wait()
	r.current().Close()
}

// udpTo is where the session's UDP goes, and what it goes on: through
// the jump host, a flow to reached, the address that the SSH stream of
// the run reached (jump.md §7.2); with no route, a UDP socket to the
// address that udpTo checks (bootstrap.md §7.2).
func (r *route) udpTo(ctx context.Context, line bootstrap.CredentialLine, cfg sshconfig.Resolved, reached netip.Addr, log *slog.Logger) (netip.AddrPort, net.PacketConn, error) {
	if r == nil {
		server, pc, err := udpTo(ctx, line, cfg, log)
		if err != nil {
			return netip.AddrPort{}, nil, err
		}
		return server, pc, nil
	}
	f, err := r.openFlow(ctx, reached, line)
	if err != nil {
		return netip.AddrPort{}, nil, err
	}
	return f.To(), f, nil
}

// mark is the jump host that the bar shows before B (jump.md §7.6,
// §14.3): A as the user typed it, for -J, ProxyJump and a hand-up alike,
// as Session.Remote is B as typed. With no route it is "".
func (r *route) mark() string {
	if r == nil {
		return ""
	}
	return where(r.a)
}

// jump is the chain to b, the session's SSH, through this route: what
// the bar shows, and what a new window goes through (jump.md §14.4).
// A's config is resolved again here, as for the connection to A, for
// A's host as typed and its user and port after -l, -p, user@, :port and
// the config. B keeps its own options, -A and -a included, less the
// ones that say how to reach it: B's own -l, -p, -i and -o still apply
// in the new window. A config that no longer resolves leaves the Hop
// empty, and the window then opens no new window through the chain.
// With no route it is the zero Jump.
func (r *route) jump(ctx context.Context, b bootstrap.SSH) Jump {
	if r == nil {
		return Jump{}
	}
	j := Jump{Mark: r.mark(), Destination: b.Destination, Options: sshconfig.OwnArgs(b.Options.Args)}
	if b.Options.Agent != 0 {
		j.Options = append(j.Options, "-"+string(b.Options.Agent))
	}
	cfg, err := r.a.Resolve(ctx)
	if err != nil {
		r.log.Info("resolving the jump host for a new window", "jump", where(r.a), "err", err)
		return j
	}
	j.Hop = sshconfig.Hop{User: cfg.User, Host: cfg.Host, Port: cfg.Port}
	return j
}

// explain is err, a failed bootstrap, for the user. When a stream to B
// failed, the reason is the whole message, in one line (jump.md §9):
// "A cannot find HOST", not "ssh to B failed". With no route it is err.
func (r *route) explain(ctx context.Context, err error) error {
	if r == nil || ctx.Err() != nil {
		return err
	}
	if derr := r.dialFailure(); derr != nil {
		return fail(derr, "%v", derr)
	}
	return err
}
