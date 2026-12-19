package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/nocore"
	"github.com/danielbodart/mosey/internal/pty"
	"github.com/danielbodart/mosey/internal/sandbox"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/transport"
)

// T3 bounds the bootstrap's inner steps: the spawner waiting for proto's
// Credential, and proto waiting for Start (server.md §8) [derived].
const T3 = 10 * time.Second

// RunProto is the proto role's main (server.md §6.1): it wraps the socket
// it was started with, receives the UDP socket and the pty master, enters
// the sandbox, and only then talks to emu, mints the credential and serves
// the Session. action is the sandbox's (sandbox.ParseAction), and
// hostName this host's name as main read it, "" if unknown.
func RunProto(ctx context.Context, ipcFD *os.File, log *slog.Logger, action sandbox.Action, hostName string) error {
	// First of all, before anything holds a key: with dumpable left at 1 a
	// seccomp kill writes a core holding the keys (S4 §3.5), and the core
	// rlimit goes to 0 as well (threat-model.md §4.10).
	if err := nocore.Process(); err != nil {
		return err
	}
	ctl, err := wrapRoleSocket(ipcFD, ipc.Proto, ipc.Spawner)
	if err != nil {
		return err
	}
	defer ctl.Close()

	// Start and the first EmuLink within T3 together; SIGTERM ends the
	// wait at once.
	startBy := time.Now().Add(T3)
	m, err := ctl.RecvUntil(ctx, startBy)
	if err != nil {
		return fmt.Errorf("waiting for Start: %w", err)
	}
	start, ok := m.(ipc.Start)
	if !ok {
		return fmt.Errorf("the spawner's first message is %T, not Start", m)
	}
	if start.NoPTY() {
		return runJumpProto(ctx, ctl, start, log, action, hostName)
	}
	m, err = ctl.RecvUntil(ctx, startBy)
	if err != nil {
		ipc.CloseFiles(start)
		return fmt.Errorf("waiting for EmuLink: %w", err)
	}
	link, ok := m.(ipc.EmuLink)
	if !ok || link.Generation != 1 {
		return fmt.Errorf("the spawner's second message is %T, not the first EmuLink", m)
	}

	// net.FilePacketConn needs getsockopt, getsockname and getpeername,
	// which the policy does not have: wrap the socket now (S4 §3.3).
	pc, err := net.FilePacketConn(start.UDP)
	start.UDP.Close()
	if err != nil {
		return fmt.Errorf("wrapping the UDP socket: %w", err)
	}
	master := start.PTY
	var ptyFD int
	if raw, err := master.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) { ptyFD = int(fd) })
	}

	udpPort, udpFD := sessionSocket(pc)

	// main measured the host name before the sandbox, which may not let
	// os.Hostname read /proc (screen.md §4.10). It does not change while
	// the session runs: a client sees the name the server started with.
	host, ok := screen.HostFact(hostName)
	if !ok {
		return fmt.Errorf("this host's name %q is unknown, empty or too long", hostName)
	}

	warn := func(w string) { log.Warn(w) }
	settleLazyInit()
	params := sandbox.Params{PTY: ptyFD, UDP: udpFD, UDPPort: udpPort}
	if err := sandbox.Enter(sandbox.Proto, action, params, warn); err != nil {
		return fmt.Errorf("entering the sandbox: %w", err)
	}
	churn()

	cols, rows := int(start.Cols), int(start.Rows)
	init := defaultInit()
	init.Colors = start.Colors
	em := newIPCEmulator(cols, rows, init, func(gen uint32, why ipc.KillReason) {
		if err := ctl.Send(ipc.KillEmu{Generation: gen, Why: why}); err != nil {
			log.Warn("asking for emu to be killed", "err", err)
		}
	}, log)
	em.describe = func(d ipc.Describe) {
		if err := ctl.Send(d); err != nil {
			log.Warn("telling the spawner the title and status", "err", err)
		}
	}
	if err := em.attach(link); err != nil {
		return fmt.Errorf("starting emu: %w", err)
	}

	creds := handshake.NewCredentials(log)
	var colors credentialColors
	// crypto/rand never fails: the runtime crashes instead (Go 1.24). The
	// all-zero id is refused in a resume line, so no session may have it
	// (bootstrap.md §6.2).
	var session [16]byte
	for session == ([16]byte{}) {
		rand.Read(session[:])
	}
	// mint makes a credential for the session, bound to a client's
	// one-shot key, and sends the spawner its line: at the bootstrap, and
	// for each resume (transport.md §8.1). The client's colours wait with
	// the credential until a connection made with it is accepted
	// (server.md §3.6).
	mint := func(clientPublic []byte, clientHost string, clientColors ipc.Colors, addr netip.Addr) error {
		cred, err := creds.Mint(session, clientPublic, clientHost)
		if err != nil {
			return fmt.Errorf("minting a credential: %w", err)
		}
		colors.put(cred.ID, colorsFromIPC(clientColors))
		line := bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{
			Addr:         addr,
			Port:         start.Port,
			CredentialID: cred.ID,
			SessionID:    cred.SessionID,
			Name:         start.Name,
			PSK:          cred.PSK,
			Public:       cred.ServerPublic,
		})
		err = ctl.Send(ipc.Credential{Line: line})
		// The store keeps what the handshake needs; these copies, the PSK
		// in the clear among them, go now (threat-model.md §4.10).
		clear(line)
		clear(cred.PSK[:])
		if err != nil {
			return fmt.Errorf("sending the credential: %w", err)
		}
		return nil
	}
	if err := mint(start.ClientPublic, start.ClientHost, start.Colors, start.Addr); err != nil {
		return err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// Each direct-tcp and direct-udp OPEN is a Forward to the spawner,
	// which starts the forward role: proto makes no socket (server.md
	// §2.14, jump.md §6.1).
	forwards := newProtoForwards(func(m ipc.Forward) error { return ctl.Send(m) }, log)
	sess := &Session{
		Listener: transport.ListenOffering(pc, creds, offeredChannels, log),
		Forward:  forwards.dial,
		Terminal: ptyTerminal{master},
		Host:     host,
		Emulator: em,
		Log:      log,
		Colors:   colors.get,
		Attached: func(peer netip.AddrPort, host string, credential [8]byte) {
			// The dual-stack socket reports an IPv4 client as mapped, and a
			// zone means nothing to the spawner: the address as a person
			// would write it.
			if peer.IsValid() {
				peer = netip.AddrPortFrom(peer.Addr().Unmap().WithZone(""), peer.Port())
			}
			if err := ctl.Send(ipc.Attached{Credential: credential, Peer: peer, Host: host}); err != nil {
				log.Warn("telling the spawner a client attached", "err", err)
			}
		},
		Detached: func() {
			if err := ctl.Send(ipc.Detached{}); err != nil {
				log.Warn("telling the spawner the client detached", "err", err)
			}
		},
		FirstOutput: func() {
			if err := ctl.Send(ipc.FirstOutput{}); err != nil {
				log.Warn("telling the spawner the shell has written", "err", err)
			}
		},
	}
	em.repaint = sess.Repaint
	resume := func(m ipc.Resume) error {
		// A resume's line carries the address the spawner chose for it
		// (server.md §2.2), which the spawner checks (§3.4).
		if err := mint(m.ClientPublic, m.ClientHost, m.Colors, m.Addr); err != nil {
			return err
		}
		sess.Minted()
		return nil
	}
	ctlDone := make(chan struct{})
	go func() {
		defer close(ctlDone)
		readControl(ctl, em, sess, forwards, resume, cancel, log)
	}()
	// The session's end goes to the spawner while emu's socket is still
	// open, and proto waits for the spawner to close C, the first step of
	// its teardown, before letting emu go: otherwise emu, seeing its
	// socket close, could exit before the spawner has read Exit, and the
	// spawner would take that for a death and restart it (server.md
	// §2.4: nothing emu does ends a session). Waiting for EOF also means
	// the C reader is done before C closes here, so it never reads from a
	// socket closed under it. T3 bounds the wait; the spawner kills proto
	// T7 after closing C in any case.
	sess.Ending = func(err error) {
		exit, ok := exitFor(ctx, err)
		if !ok {
			return
		}
		if serr := ctl.Send(exit); serr != nil {
			log.Warn("telling the spawner the session ended", "err", serr)
			return
		}
		select {
		case <-ctlDone:
		case <-time.After(T3):
			log.Warn("the spawner did not close the control socket after Exit")
		}
	}

	sess.Run(ctx)
	sess.Listener.Close()
	return nil
}

// exitFor is the Exit that tells the spawner why the session ended, given
// what Session.Run returned. There is none when the spawner itself ended
// the session by closing C (server.md §7).
func exitFor(ctx context.Context, err error) (ipc.Exit, bool) {
	switch {
	case err == nil:
		return ipc.Exit{Code: ipc.ShellExited}, true
	case errors.Is(err, ErrNoClient):
		return ipc.Exit{Code: ipc.NoClient}, true
	case errors.Is(err, ErrJumpEnded):
		return ipc.Exit{Code: ipc.JumpEnded, Reason: printableASCII(err.Error(), ipc.MaxExitReason)}, true
	case errors.Is(context.Cause(ctx), errSpawnerGone):
		return ipc.Exit{}, false
	}
	return ipc.Exit{Code: ipc.ExitError, Reason: printableASCII(err.Error(), ipc.MaxExitReason)}, true
}

// errSpawnerGone is EOF on C: the spawner ends the session, so proto ends
// at once (server.md §7).
var errSpawnerGone = errors.New("the spawner closed the control socket")

// readControl is proto's C reader: EmuLink, EmuPaused, AgentConn, UIConn,
// ForwardConn, ShellExit, Resume, Root and Home from the spawner. A malformed message is a bug in a more trusted process, so
// proto logs it and ends (server.md §5.3).
func readControl(ctl *ipc.Conn, em *ipcEmulator, sess *Session, forwards *protoForwards, resume func(ipc.Resume) error, cancel context.CancelCauseFunc, log *slog.Logger) {
	gen := uint32(1)
	for {
		m, err := ctl.Recv()
		if err != nil {
			if !ipc.IsEOF(err) {
				log.Error("control socket", "err", err)
				cancel(err)
				return
			}
			cancel(errSpawnerGone)
			return
		}
		acknowledge(ctl, m, log)
		switch m := m.(type) {
		case ipc.EmuLink:
			if m.Generation != gen+1 {
				m.Conn.Close()
				log.Error("EmuLink out of sequence", "generation", m.Generation, "want", gen+1)
				cancel(fmt.Errorf("EmuLink generation %d after %d", m.Generation, gen))
				return
			}
			gen = m.Generation
			go func() {
				if err := em.attach(m); err != nil {
					log.Warn("attaching emu", "generation", m.Generation, "err", err)
				}
			}()
		case ipc.EmuPaused:
			em.pause(m.Seconds)
		case ipc.AgentConn:
			sess.AgentConn(m.Conn)
		case ipc.UIConn:
			sess.UIConn(m.Conn, m.Origin)
		case ipc.ForwardConn:
			if err := forwards.deliver(m); err != nil {
				log.Error("a forward's answer", "err", err)
				cancel(err)
				return
			}
		case ipc.Resume:
			// The spawner checked the key (server.md §2.6), so a mint that
			// fails is a bug, and the session ends on it rather than leave
			// the spawner waiting for a credential.
			if err := resume(m); err != nil {
				log.Error("minting a credential for a resume", "err", err)
				cancel(err)
				return
			}
		case ipc.Root:
			sess.SetRoot(m.Root)
		case ipc.Home:
			sess.SetHome(m.Home)
		case ipc.ShellExit:
			// The pty reader normally sees EIO first; this ends the
			// session even if a job the shell left holds the slave open.
			log.Info("the shell exited", "status", m.Status)
			sess.ShellExited()
		default:
			log.Error("unexpected control message", "type", fmt.Sprintf("%T", m))
			cancel(fmt.Errorf("unexpected %T from the spawner", m))
			return
		}
	}
}

// defaultInit is Init's budget, and no colours known: proto puts in the
// first client's (server.md §3.3).
func defaultInit() ipc.Init {
	return ipc.Init{ScrollbackCells: emu.DefaultScrollbackCells}
}

// ptyTerminal is the pty master as a Session's Terminal.
type ptyTerminal struct{ master *os.File }

func (t ptyTerminal) Read(p []byte) (int, error)  { return t.master.Read(p) }
func (t ptyTerminal) Write(p []byte) (int, error) { return t.master.Write(p) }
func (t ptyTerminal) Close() error                { return t.master.Close() }
func (t ptyTerminal) EchoOff() (bool, error)      { return pty.EchoOff(t.master) }
func (t ptyTerminal) Resize(cols, rows int) error {
	return pty.SetSize(t.master, pty.Size{Cols: cols, Rows: rows})
}

// printableASCII replaces anything outside 0x20-0x7E with '?' and cuts to
// max bytes: what an Exit reason or a log line may hold.
func printableASCII(s string, max int) string {
	b := []byte(s)
	if len(b) > max {
		b = b[:max]
	}
	for i, c := range b {
		if c < 0x20 || c > 0x7e {
			b[i] = '?'
		}
	}
	return string(b)
}

// Clamp checks: ipc restates screen's bounds, since it imports nothing.
var _ = [1]struct{}{}[ipc.MaxCols-screen.MaxCols]
var _ = [1]struct{}{}[ipc.MaxRows-screen.MaxRows]
var _ = [1]struct{}{}[ipc.MaxScrollbackCells/10-emu.DefaultScrollbackCells]

// sessionSocket is the UDP socket's local port, which the macOS profile
// names (read from the socket, not from Start: server.md §10), and its fd
// number, the only fd the Linux filter lets proto sendmsg on (§6.3).
func sessionSocket(pc net.PacketConn) (port, fd int) {
	if a, ok := pc.LocalAddr().(*net.UDPAddr); ok {
		port = a.Port
	}
	if sc, ok := pc.(syscall.Conn); ok {
		if raw, err := sc.SyscallConn(); err == nil {
			raw.Control(func(f uintptr) { fd = int(f) })
		}
	}
	return port, fd
}

// runJumpProto is proto for a session with no terminal: a jump session
// (server.md §2.12) or a sessions session (§2.16). It has the UDP socket
// alone, no emu link and no pty. It mints the credential and serves,
// until the client ends the connection, is silent for JumpIdle, or never
// comes: for a jump session direct-tcp and direct-udp through the
// spawner's forward role, as a terminal session does; for a sessions
// session the sessions list on the UI channel, from the spawner's
// Sessions messages.
func runJumpProto(ctx context.Context, ctl *ipc.Conn, start ipc.Start, log *slog.Logger, action sandbox.Action, hostName string) error {
	// As for a terminal session: wrapped before the sandbox (S4 §3.3).
	pc, err := net.FilePacketConn(start.UDP)
	start.UDP.Close()
	if err != nil {
		return fmt.Errorf("wrapping the UDP socket: %w", err)
	}
	udpPort, udpFD := sessionSocket(pc)
	var list *SessionsList
	channels := jumpChannels
	if start.Sessions {
		// The list's one hop is this host, measured before the sandbox,
		// as a terminal session's HOST is (screen.md §4.10).
		host, ok := screen.HostFact(hostName)
		if !ok {
			return fmt.Errorf("this host's name %q is unknown, empty or too long", hostName)
		}
		list, channels = &SessionsList{Host: host, Log: log}, sessionsChannels
	}
	settleLazyInit()
	// No pty, so no fd it may ioctl (sandbox.Params.NoPTY): the same
	// filter for a jump session and a sessions session (server.md §6.3).
	params := sandbox.Params{NoPTY: true, UDP: udpFD, UDPPort: udpPort}
	if err := sandbox.Enter(sandbox.Proto, action, params, func(w string) { log.Warn(w) }); err != nil {
		return fmt.Errorf("entering the sandbox: %w", err)
	}
	churn()

	creds := handshake.NewCredentials(log)
	var session [16]byte
	for session == ([16]byte{}) {
		rand.Read(session[:])
	}
	cred, err := creds.Mint(session, start.ClientPublic, start.ClientHost)
	if err != nil {
		return fmt.Errorf("minting a credential: %w", err)
	}
	line := bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{
		Addr: start.Addr, Port: start.Port, CredentialID: cred.ID, SessionID: cred.SessionID,
		Name: start.Name, PSK: cred.PSK, Public: cred.ServerPublic,
	})
	err = ctl.Send(ipc.Credential{Line: line})
	clear(line)
	clear(cred.PSK[:])
	if err != nil {
		return fmt.Errorf("sending the credential: %w", err)
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	forwards := newProtoForwards(func(m ipc.Forward) error { return ctl.Send(m) }, log)
	sess := &JumpSession{
		Listener: transport.ListenOffering(pc, creds, channels, log),
		Forward:  forwards.dial,
		Log:      log,
		List:     list,
		Attached: func(peer netip.AddrPort, host string, credential [8]byte) {
			if peer.IsValid() {
				peer = netip.AddrPortFrom(peer.Addr().Unmap().WithZone(""), peer.Port())
			}
			if err := ctl.Send(ipc.Attached{Credential: credential, Peer: peer, Host: host}); err != nil {
				log.Warn("telling the spawner a client attached", "err", err)
			}
		},
	}
	ctlDone := make(chan struct{})
	go func() {
		defer close(ctlDone)
		readJumpControl(ctl, forwards, list, cancel, log)
	}()
	// As a terminal session's: the end goes to the spawner, and proto
	// waits for it to close C before it lets go (server.md §2.4).
	sess.Ending = func(err error) {
		exit, ok := exitFor(ctx, err)
		if !ok {
			return
		}
		if serr := ctl.Send(exit); serr != nil {
			log.Warn("telling the spawner the session ended", "err", serr)
			return
		}
		select {
		case <-ctlDone:
		case <-time.After(T3):
			log.Warn("the spawner did not close the control socket after Exit")
		}
	}
	sess.Run(ctx)
	sess.Listener.Close()
	return nil
}

// readJumpControl is the C reader of a session with no terminal: only
// ForwardConn comes from the spawner in a jump session, and only
// Sessions in a sessions session, which list is then. Anything else is a
// bug in a more trusted process, so proto logs it and ends (server.md
// §5.3).
func readJumpControl(ctl *ipc.Conn, forwards *protoForwards, list *SessionsList, cancel context.CancelCauseFunc, log *slog.Logger) {
	for {
		m, err := ctl.Recv()
		if err != nil {
			if !ipc.IsEOF(err) {
				log.Error("control socket", "err", err)
				cancel(err)
				return
			}
			cancel(errSpawnerGone)
			return
		}
		if sl, ok := m.(ipc.Sessions); ok && list != nil {
			// ipc checked every record before this point (server.md §3.3).
			list.Set(sl.Records)
			continue
		}
		fc, ok := m.(ipc.ForwardConn)
		if !ok || list != nil {
			ipc.CloseFiles(m)
			log.Error("unexpected control message in a jump session", "type", fmt.Sprintf("%T", m))
			cancel(fmt.Errorf("unexpected %T from the spawner in a jump session", m))
			return
		}
		acknowledge(ctl, fc, log)
		if err := forwards.deliver(fc); err != nil {
			log.Error("a forward's answer", "err", err)
			cancel(err)
			return
		}
	}
}

// acknowledge tells the spawner proto has the fd m carried, if m is one
// whose fd the spawner holds until then (ipc.Received, server.md §3.3).
// Recv has put the fd in proto's table, so the spawner's copy is no
// longer the only reference outside the message. A failed send means the
// spawner is gone, which the next Recv sees.
func acknowledge(ctl *ipc.Conn, m ipc.Message, log *slog.Logger) {
	r, ok := ipc.ReceivedFor(m)
	if !ok {
		return
	}
	if err := ctl.Send(r); err != nil {
		log.Warn("telling the spawner proto has an fd", "type", fmt.Sprintf("%T", m), "err", err)
	}
}
