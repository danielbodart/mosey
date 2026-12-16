package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/addrwatch"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/hostlist"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Options is what Run needs from cmd/mosey.
type Options struct {
	SSH bootstrap.SSH
	// Version is this build's: which release asset to fetch for a host
	// of another platform (D7, bootstrap.md §4.7.4), and nothing else.
	// No line carries it (D8 V1).
	Version  string
	Terminal terminal.Terminal
	// Painter, if set, is the Session's (Session.Painter): a GUI draws
	// the session in its window. Nil draws on Terminal.
	Painter Painter
	// Surfaces, if set, is the Session's (Session.Surfaces): the frontend
	// draws the UI's surfaces, so the client offers ui (ui.md §9). Nil,
	// the terminal client's, offers no ui.
	Surfaces SurfacePainter
	// Stderr is where the user reads what happens before raw mode: ssh's
	// filtered stderr and the notices of bootstrap.md §7.2. Never written
	// once the session's screen is up.
	Stderr io.Writer
	// Log is the client's log file (bootstrap.md §7.4), never the
	// terminal.
	Log *slog.Logger
	// What app parsed from the environment main read, once: what the
	// local terminal can draw (render.ParseCapabilities; Run asks the
	// terminal itself for KittyKeys), the variables the ClientLine
	// carries (bootstrap.ClientEnv), the agent at SSH_AUTH_SOCK, and the
	// directories, for where the remembered hosts are (D7).
	Capabilities render.Capabilities
	LineEnv      map[string]string
	Agent        userenv.Agent
	Dirs         userenv.Dirs
	// Host is the name this client claims for its machine, a
	// hostname.ValidClaim, or "" to claim none: app gives
	// hostname.Claim of the name main read. The server shows it beside this client's address, in
	// -list and to a client this one takes the session from
	// (bootstrap.md §6.2, §9.1).
	Host string
	// Attach and Name say which session (D8 R1, R2; bootstrap.md §9.2):
	// AttachAuto for a plain `mosey host`, AttachName with Name for -s,
	// AttachNew for -new.
	Attach bootstrap.Attach
	Name   string
	// Dir and Type are -dir and -type (bootstrap.md §9.2.3): where a
	// session this command creates starts its shell, and what is typed
	// into it. A session that is resumed ignores them; R3's reconnect
	// never sends them.
	Dir, Type string
	// DirImplicit says that Dir is the client's own choice, not the
	// user's -dir (bootstrap.md §9.2.4): if the launcher finds no such
	// directory, Run starts once more with none, so the shell starts in
	// home instead of the command failing.
	DirImplicit bool
	// Command is the command after the host (bootstrap.md §2, §9.2.3), run
	// in place of the interactive shell of a session this command
	// creates; "" is none. With AttachAuto it also picks the detached
	// session to return to: only one started with this very command (PLAN
	// D8, option C). A session -s NAME takes that runs something else
	// does not run it, and Run says so on Stderr.
	Command string

	// D7's auto-upload (bootstrap.md §4.7), when SSH.Server is "".
	//
	// Upload is -upload; "" is UploadAsk.
	Upload UploadMode
	// Ask puts a question to the user and returns the line they answer
	// with, while the terminal is still cooked. nil means there is no one
	// to ask, and UploadAsk then refuses unless the host is remembered.
	Ask func(question string) (string, error)
	// Releases is where release assets are fetched from; "" is
	// bootstrap.ReleaseBase. Tests point it at their own HTTPS server,
	// with HTTP the client that trusts it.
	Releases string
	HTTP     *http.Client
	// Self reads this client's own file; nil reads the running image.
	Self func() ([]byte, error)
	// Predict is -predict: when predictive local echo is drawn (D12).
	Predict predict.Mode
	// CloseIfIdle, if set, is called when the client detaches cleanly on
	// SIGHUP, SIGTERM or terminal EOF (local -close-if-idle, bootstrap.md §2.2),
	// with the session id and the client's current credential id.
	CloseIfIdle func(sid [16]byte, cred [8]byte)
}

// probeProtocol is what D7's probe needs ~/.local/bin/mosey's --serve=protocol
// to say: this build's bootstrap line version and handshake protocol
// (bootstrap.md §4.7.2).
var probeProtocol = bootstrap.ProtocolAnswer(handshake.ProtocolVersion)

// Run is `mosey host` (and -s and -new): the SSH bootstrap, then a Session
// over a real UDP socket, until the session ends, this client detaches
// (*DetachedError), another client takes the session over
// (*TakenOverError), or R3's reconnect finds it gone (*GoneError). Its
// errors are for the user: *Failure, *bootstrap.UsageError, or ctx's.
func Run(ctx context.Context, o Options) error {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	// The probe asks ~/.local/bin/mosey for this build's protocol numbers
	// (bootstrap.md §4.7.2); its version does not matter.
	o.SSH.Protocol = probeProtocol
	if err := o.SSH.Check(); err != nil {
		return err
	}
	// Through a jump host (G21, jump.md §7), every SSH run to the
	// destination goes on a stream through A, and its UDP on a flow.
	ssh, route, err := throughJump(ctx, o, o.SSH)
	if err != nil {
		return err
	}
	o.SSH = ssh
	if route != nil {
		defer route.close()
	}
	// The terminal's colours, asked once, before ssh can need the
	// terminal: every attach of this process sends them, R3's reconnects
	// too, which cannot ask while the session reads the terminal (G7,
	// bootstrap.md §6.2.1). A hand-up's session takes the same, since the
	// terminal is then the session's below it.
	var colors screen.Colors
	if c, ok := o.Terminal.(terminal.Colorer); ok {
		colors = c.Colors()
	}
	// The same query asks if the terminal has kitty keys (G17): the
	// renderer then sets the program's flags in it, and otherwise the
	// client translates its keys.
	caps := o.Capabilities
	if k, ok := o.Terminal.(terminal.KittyProber); ok {
		caps.KittyKeys = k.KittyKeys()
	}
	// And if it takes program status (OSC 7501): only then are the
	// session's records written to it (docs/spec/screen.md §8.4 item 7a).
	if p, ok := o.Terminal.(terminal.StatusProber); ok {
		caps.ProgramStatus = p.ProgramStatus()
	}
	s, err := connect(ctx, o, route, colors, caps)
	if err != nil {
		return err
	}
	// Wiped on every way out; Session.Run wipes it as soon as the
	// handshake is over.
	defer s.Key.Wipe()
	// D21: a roam is told to the server at once (transport.md §7.4).
	// Where there is no watcher the session goes on without one.
	wctx, unwatch := context.WithCancel(ctx)
	defer unwatch()
	changes, err := addrwatch.Watch(wctx, o.Log)
	switch {
	case err != nil:
		o.Log.Info("not watching for address changes; a roam is found on the next send", "err", err)
	case route != nil:
		// B sees only A's flow socket, so a new address of the client's
		// is told to A alone; B hears of a path change only when its
		// flow moves to a new carrier (jump.md §7.4, §7.5).
		go func() {
			for range changes {
				route.localAddressChanged()
			}
		}()
	default:
		s.AddressChanged = changes
	}
	if route != nil {
		s.AddressChanged = route.moved
		route.keep(ctx)
	}
	if _, layered := o.Painter.(Layered); o.Painter == nil || layered {
		// The client runs its session at the bottom of a stack, which a
		// hand-up pushes B onto (jump.md §14.3). The terminal client's
		// sessions share the terminal; a window gives each its own layer.
		// A painter with no layers has no place to draw B, so it offers
		// no hand-up and a `mosey B` on A nests.
		st := newStack(o.Terminal, o.Log)
		s.handUps = newHandUps(st, o, colors, caps)
		err = st.run(ctx, sessionOnStack{s})
	} else {
		err = s.Run(ctx)
	}
	var d *DetachedError
	var g *GoneError
	switch {
	case errors.As(err, &d):
		d.Destination, d.Local, d.Jump = o.SSH.Destination, o.SSH.Local(), o.SSH.Options.Jump
		if route != nil && d.Jump {
			d.Hops = route.hops
		}
	case errors.As(err, &g):
		g.Destination = where(o.SSH)
	}
	return err
}

// changesWhereHostLeads says whether the command line has an option that
// can make the typed host lead to a machine other than the one a click on
// the bare name reaches (ui.md §7.1, "The add"): -F, -J, or any -o, such
// as ProxyJump, ProxyCommand or HostName. -l, -p and -i only change the
// user, the port or the key, which the list drops as it drops them from
// user@host:port.
func changesWhereHostLeads(o bootstrap.SSHOptions) bool {
	if o.Jump {
		return true
	}
	for i := 0; i < len(o.Args); i += 2 {
		switch o.Args[i] {
		case "-F", "-J", "-o":
			return true
		}
	}
	return false
}

// recordHost adds the host that the session connected to to the hosts
// file, which the hosts list of moseygui shows (ui.md §7.1). mosey
// localhost is not added: localhost is always first in the list. A
// session whose command line changes where the host leads is not added
// either: a click resolves the bare name from here, with the default
// config, and would reach another machine (ui.md §7.1). A failure is only logged:
// the list is a convenience, and the session goes on.
func recordHost(o Options) {
	if o.SSH.Local() || o.Dirs.State == "" || changesWhereHostLeads(o.SSH.Options) {
		return
	}
	host, err := sshconfig.DestinationHost(o.SSH.Destination)
	if err == nil {
		err = hostlist.Add(o.Dirs.State, host)
	}
	if err != nil {
		o.Log.Info("not added to the hosts list", "err", err)
	}
}

// connect is the bootstrap of a session and what it gives (bootstrap.md
// §3–§7): the SSH run with its line, D7's copy when there is no mosey,
// and the UDP that the session then dials, through route when there is
// one. It does not dial: the Session it returns runs the handshake. Its
// errors are for the user, as Run's are. colors and caps are the
// terminal's, asked once by Run: a hand-up cannot ask while the session
// below it reads the terminal.
func connect(ctx context.Context, o Options, route *route, colors screen.Colors, caps render.Capabilities) (*Session, error) {
	key, err := handshake.NewOneShotKey()
	if err != nil {
		return nil, fail(err, "making a key: %v", err)
	}
	ok := false
	defer func() {
		if !ok {
			key.Wipe()
		}
	}()
	cols, rows, err := o.Terminal.Size()
	if err != nil {
		o.Log.Debug("terminal size", "err", err)
	}
	size := clampSize(cols, rows)
	b := &spawn{
		ssh: o.SSH,
		line: bootstrap.ClientLine{
			Attach:  o.Attach,
			Name:    o.Name,
			Dir:     o.Dir,
			Type:    o.Type,
			Command: o.Command,
			Cols:    uint16(size.Cols),
			Rows:    uint16(size.Rows),
			Env:     o.LineEnv,
			Host:    o.Host,
			Colors:  colors,
			Public:  key.PublicKey(),
		},
		stderr: o.Stderr,
		log:    o.Log,
		agent:  o.Agent,
	}
	// Through a jump host the upload goes on a stream through A too, so
	// a refused stream is said in A's words (jump.md §9): route.explain
	// below.
	line, cfg, err := b.runOrCopy(ctx, o)
	var re *bootstrap.RemoteError
	if o.DirImplicit && errors.As(err, &re) && re.Code == bootstrap.CodeDir {
		// A directory the client chose is not there (bootstrap.md
		// §9.2.4). The launcher started nothing, so nothing was sealed to
		// the one-shot key, and the same line less its dir goes once more.
		o.Log.Info("the implicit directory is not there; starting in home", "dir", b.line.Dir)
		b.line.Dir = ""
		line, cfg, err = b.run(ctx)
	}
	if err != nil {
		return nil, route.explain(ctx, err)
	}
	// The Session has its own copy, which dial wipes once msg1 is built
	// (threat-model.md §4.10).
	defer clear(line.PSK[:])
	if b.forward != nil {
		b.forward.Log = o.Log
	}

	server, pc, err := route.udpTo(ctx, line, cfg, b.reached, o.Log)
	if err != nil {
		return nil, fail(err, "%s: %v", where(o.SSH), err)
	}
	if cfg.ProxyCommand != "" && route == nil {
		// UDP cannot follow an ssh proxy, so say where it goes instead.
		fmt.Fprintf(o.Stderr, "mosey: UDP goes straight to %s, not through the ssh proxy\n", server)
		o.Log.Info("ssh went through a proxy; UDP does not", "server", server)
	}
	o.Log.Info("session", "name", line.Name, "existing", line.Existing)
	recordHost(o)
	if o.Command != "" && line.Existing {
		// -s NAME found NAME running something else: it is taken as it
		// is (bootstrap.md §9.2.3). Said while the terminal is still
		// cooked.
		fmt.Fprintf(o.Stderr, "mosey: session %s was already running, so the command was not run\n", line.Name)
	}
	// The host's MoseyForwardUI says whether the hello offers ui (ui.md
	// §3.4, ssh.md §3.11) [D: Dan, 2026-12-16, step 26 (3)].
	host, _ := sshconfig.DestinationHost(o.SSH.Destination)
	surfaces := surfacesFor(o.Surfaces, cfg, host, o.Log)
	ok = true
	return &Session{
		Conn:         pc,
		Server:       server,
		Credential:   credentialFrom(line),
		Key:          key,
		Terminal:     o.Terminal,
		Painter:      o.Painter,
		Surfaces:     surfaces,
		Log:          o.Log,
		Capabilities: caps,
		Agent:        b.forward,
		Predict:      o.Predict,
		Name:         line.Name,
		Destination:  where(o.SSH),
		Remote:       remoteMark(o.SSH),
		Jump:         route.jump(ctx, o.SSH),
		Reconnect:    reconnector(o, route, line.SessionID, colors),
		CloseIfIdle:  o.CloseIfIdle,
		Jumped:       route != nil,
	}, nil
}

// runOrCopy is b.run with D7's copy (bootstrap.md §4.7): when the probe
// finds no mosey there that this client can use, it copies one over,
// with the user's consent as o gives it, and starts once more with the
// same line, whose one-shot key no launcher has read (§4.7.8). A session
// and a sessions list both start this way, so a host without mosey gets
// the same copy from each [D: Dan, 2026-12-14].
func (b *spawn) runOrCopy(ctx context.Context, o Options) (bootstrap.CredentialLine, sshconfig.Resolved, error) {
	line, cfg, err := b.run(ctx)
	var ns *bootstrap.NoServerError
	if !errors.As(err, &ns) || !b.ssh.Probes() {
		return line, cfg, err
	}
	if err := newCopier(o, b.ssh, b.cfg).copy(ctx, ns.Probe); err != nil {
		return bootstrap.CredentialLine{}, sshconfig.Resolved{}, err
	}
	line, cfg, err = b.run(ctx)
	if errors.As(err, &ns) {
		return line, cfg, fail(err, "copied mosey to %s, but it is still not found there", b.ssh.Destination)
	}
	return line, cfg, err
}

// udpTo is where the session's UDP goes, checked as bootstrap.md §7.2
// says, and a socket to send it from.
func udpTo(ctx context.Context, line bootstrap.CredentialLine, cfg sshconfig.Resolved, log *slog.Logger) (netip.AddrPort, *net.UDPConn, error) {
	addr, err := bootstrap.ChooseAddr(ctx, line, cfg.HostName, lookupIP)
	if err != nil {
		return netip.AddrPort{}, nil, fmt.Errorf("don't know where to send UDP: %w", err)
	}
	if line.Addr.IsValid() && addr.WithZone("") != line.Addr {
		log.Warn("not sending UDP where the server said", "said", line.Addr, "using", addr)
	}
	pc, err := listenFor(addr)
	if err != nil {
		return netip.AddrPort{}, nil, fmt.Errorf("opening a UDP socket: %w", err)
	}
	return netip.AddrPortFrom(addr, line.Port), pc, nil
}

// reconnector is R3's try for the binary (bootstrap.md §9.2.2): a fresh
// bootstrap through the user's ssh, in batch mode so nothing is asked,
// its stderr to the log alone (the screen is up), copying nothing over,
// resuming session sid only if it is detached or still held by holder.
//
// Through a jump host the SSH goes on a stream of the current carrier,
// and the UDP on a new flow there (jump.md §7.5).
func reconnector(o Options, route *route, sid [16]byte, colors screen.Colors) func(context.Context, [8]byte) (*Reattach, error) {
	return func(ctx context.Context, holder [8]byte) (*Reattach, error) {
		key, err := handshake.NewOneShotKey()
		if err != nil {
			return nil, err
		}
		ok := false
		defer func() {
			if !ok {
				key.Wipe()
			}
		}()
		cols, rows, _ := o.Terminal.Size()
		size := clampSize(cols, rows)
		ssh := o.SSH
		ssh.Batch = true
		b := &spawn{
			ssh: ssh,
			line: bootstrap.ClientLine{
				Attach:    bootstrap.AttachResume,
				SessionID: sid,
				Holder:    holder,
				HasHolder: true,
				Cols:      uint16(size.Cols),
				Rows:      uint16(size.Rows),
				Env:       o.LineEnv,
				Host:      o.Host,
				Colors:    colors,
				Public:    key.PublicKey(),
			},
			stderr: &logLines{log: o.Log},
			log:    o.Log,
			agent:  o.Agent,
		}
		line, cfg, err := b.run(ctx)
		var remote *bootstrap.RemoteError
		switch {
		case errors.As(err, &remote) && remote.Code == bootstrap.CodeSession:
			return nil, ErrSessionGone
		case errors.As(err, &remote) && remote.Code == bootstrap.CodeTaken:
			at, _ := strconv.ParseInt(remote.Detail, 10, 64)
			return nil, &TakenOverError{At: time.Unix(at, 0)}
		case err != nil:
			return nil, route.explain(ctx, err)
		}
		defer clear(line.PSK[:])
		if line.SessionID != sid {
			return nil, fmt.Errorf("the server resumed another session, %x", line.SessionID)
		}
		server, pc, err := route.udpTo(ctx, line, cfg, b.reached, o.Log)
		if err != nil {
			return nil, err
		}
		if b.forward != nil {
			b.forward.Log = o.Log
		}
		ok = true
		return &Reattach{Conn: pc, Server: server, Credential: credentialFrom(line), Key: key, Agent: b.forward}, nil
	}
}

// credentialFrom is the handshake's view of a CredentialLine: bootstrap
// deals in raw bytes and never imports handshake (architecture.md §1).
func credentialFrom(l bootstrap.CredentialLine) handshake.Credential {
	return handshake.Credential{
		ID:           l.CredentialID,
		SessionID:    l.SessionID,
		PSK:          l.PSK,
		ServerPublic: append([]byte(nil), l.Public...),
	}
}

// listenFor is the client's UDP socket: the wildcard address of the
// server's family, unconnected, so roaming (D21) needs no new socket.
//
// An IPv4 one has SO_BROADCAST cleared. Go sets it on every IPv4 UDP
// socket, and without it the kernel refuses a send to any broadcast
// address it knows, the client's own subnets' included: that refusal is
// what keeps a hostile server's addr from aiming msg1 at the client's
// neighbours (bootstrap.md §7.2).
func listenFor(server netip.Addr) (*net.UDPConn, error) {
	if !server.Is4() {
		return net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6unspecified})
	}
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 0)
		}); err != nil {
			return err
		}
		if serr != nil {
			return fmt.Errorf("clearing SO_BROADCAST: %w", serr)
		}
		return nil
	}}
	pc, err := lc.ListenPacket(context.Background(), "udp4", "0.0.0.0:0")
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// lookupIP resolves a host name with the system's resolver.
func lookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}
