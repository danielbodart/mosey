package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Timings of the bootstrap ssh after its line (bootstrap.md §4.3).
const (
	// sshExitWait is how long ssh has to exit once the line is out: the
	// launcher has exited by then, so it should take a round trip.
	sshExitWait = 10 * time.Second
	// sshKillWait is how long a SIGTERMed ssh has before SIGKILL.
	sshKillWait = time.Second
	// maxDrain bounds what is read from ssh's stdout after the line.
	maxDrain = 64 << 10
)

// spawn is the bootstrap: the ssh config read, then the bootstrap's SSH
// run, the ClientLine up its stdin and the CredentialLine back
// (bootstrap.md §3–§6). It
// returns the line and the config, and leaves ssh to be reaped in the
// background. Everything it prints goes to stderr through the §6.5
// filter, while the terminal is still cooked.
type spawn struct {
	ssh    bootstrap.SSH
	line   bootstrap.ClientLine
	stderr io.Writer
	log    *slog.Logger
	agent  userenv.Agent
	// cfg is what the ssh config said, once run has read it.
	cfg sshconfig.Resolved
	// forward is the agent forwarding the bootstrap set up, or nil for
	// none (bootstrap.md §5, §8); saidAgentOff is whether the user has
	// been told why not, which run, tried again after a D7 copy, says
	// only once.
	forward      *agent.Forwarder
	saidAgentOff bool
	// localAgent is the agent socket a local session's shell is given
	// (bootstrap.md §2.2), or "".
	localAgent string
	// reached is the IP address that the jump host connected the run's
	// SSH stream to, once run has a line from a run through one: B's UDP
	// goes there (jump.md §7.2). It is the zero Addr otherwise.
	reached netip.Addr
}

func (b *spawn) run(ctx context.Context) (bootstrap.CredentialLine, sshconfig.Resolved, error) {
	dest := where(b.ssh)
	cfg, err := b.ssh.Resolve(ctx)
	if err != nil {
		var re *bootstrap.ResolveError
		if errors.As(err, &re) {
			b.show(re.Stderr)
		}
		if ctx.Err() != nil {
			return bootstrap.CredentialLine{}, sshconfig.Resolved{}, ctx.Err()
		}
		return bootstrap.CredentialLine{}, sshconfig.Resolved{}, fail(err, "reading the ssh config for %s failed", dest)
	}
	b.cfg = cfg
	// A run again after a D7 copy decides the agent again.
	b.forward, b.line.Agent, b.reached = nil, false, netip.Addr{}
	// D25: forward the agent exactly when ssh would (bootstrap.md §5),
	// with the session-bind that mosey's own SSH makes (ssh.md §6). With
	// no ssh there is no bind, and no far host to need one (§2.2).
	var sock string
	switch {
	case b.line.Attach.NoShell():
		// A jump session and a sessions session have no shell, so nothing
		// there could use the agent: it is never forwarded, and the line
		// says nothing of it (jump.md §5.2, server.md §2.16). The login
		// still signs with it.
		b.ssh.ForwardAgent = false
		b.log.Info("agent forwarding", "sessions", b.line.Attach == bootstrap.AttachSessions, "jump host", b.line.Attach == bootstrap.AttachJump, "off", true)
	case b.ssh.Local():
		b.startLocalAgent()
	default:
		sock = b.sshAgent(cfg)
	}

	cmd := b.ssh.Command(ctx, cfg)
	p, err := startPiped(cmd)
	if err != nil {
		return bootstrap.CredentialLine{}, sshconfig.Resolved{}, fail(err, "running %s: %v", cmd.Name(), err)
	}
	cmd = p.cmd
	b.log.Info("bootstrap ssh started", "pid", cmd.Pid(), "ssh", cmd.Name(), "destination", dest, "server", b.ssh.Server)

	// ssh's stderr goes to the user until the line, and then only to the
	// log, both through the filter: it carries the far side's stderr, and
	// D9 says no remote escape sequence reaches the local terminal.
	sink := &switchWriter{w: b.stderr}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		w := bootstrap.Sanitize(sink)
		io.Copy(w, p.stderr)
		w.Close()
		p.stderr.Close()
	}()

	// D25: the line says !agent=yes only for an agent that is forwarded:
	// the server allowed it, and the bind is verified and pinned
	// (bootstrap.md §8). Else the far shell would get an SSH_AUTH_SOCK
	// with no agent behind it. The bind is final before the exec request
	// goes (ssh.md §6.5), so the line waits for it.
	if b.ssh.ForwardAgent {
		b.finishAgent(cmd, cfg, sock)
		b.line.Agent = b.forward != nil
	}

	// One write: at most MaxClientLine (8 KiB) into a 64 KiB pipe, so it
	// cannot block, and ssh delivers it and then EOF. mosey's own SSH,
	// on an io.Pipe, takes it once its session has started, or fails it
	// when the run ends first.
	if _, err := p.stdin.Write(bootstrap.MarshalClientLine(b.line)); err != nil {
		b.log.Warn("writing the client line", "err", err)
	}
	p.stdin.Close()

	cred, err := bootstrap.ReadCredential(p.stdout)
	if err != nil {
		var nl *bootstrap.NoLineError
		var ns *bootstrap.NoServerError
		if !errors.As(err, &ns) && (!errors.As(err, &nl) || nl.Overflow) {
			// ssh may be running on: nothing more it says is wanted.
			cmd.Signal(os.Kill)
		}
		p.stdout.Close()
		status := reap(cmd, b.log)
		waitFor(copied, sshKillWait)
		if ctx.Err() != nil {
			return bootstrap.CredentialLine{}, sshconfig.Resolved{}, ctx.Err()
		}
		return bootstrap.CredentialLine{}, sshconfig.Resolved{}, b.explain(err, status)
	}
	sink.set(&logLines{log: b.log})
	b.reached = reachedBy(cmd)
	go drain(p.stdout)
	exited := make(chan struct{})
	go func() { reap(cmd, b.log); close(exited) }()
	b.log.Info("credential line read", "addr", cred.Addr, "port", cred.Port)
	if b.localAgent != "" {
		b.forward = &agent.Forwarder{Dial: agent.DialUnix(b.localAgent), Unbound: true, Log: b.log}
	}
	return cred, cfg, nil
}

// reachedBy is the address that a run through a jump host reached
// (sshclient's Cmd.Reached), or the zero Addr for any other run.
func reachedBy(cmd bootstrap.Cmd) netip.Addr {
	if ip, ok := cmd.(*inProcess); ok {
		cmd = ip.Cmd // startPiped's wrapper hides the method
	}
	if r, ok := cmd.(interface{ Reached() netip.Addr }); ok {
		return r.Reached()
	}
	return netip.Addr{}
}

// startLocalAgent is §2.2's agent decision for a session on this machine:
// its shell gets the agent this client has, as a shell in a local terminal
// would, through the session's own agent socket, so the agent follows
// whichever client is attached. -a says no agent; -A with no SSH_AUTH_SOCK
// says why there is none, as over ssh. Nothing else applies: there is no
// ssh config to read.
func (b *spawn) startLocalAgent() {
	b.localAgent = ""
	sock := b.agent.Socket
	flag := b.ssh.Options.Agent
	b.log.Info("agent forwarding", "local", true, "off", flag == 'a', "socket", sock)
	switch {
	case flag == 'a':
		return
	case sock == "":
		if flag == 'A' {
			b.agentOff("SSH_AUTH_SOCK is not set")
		}
		return
	}
	b.localAgent = sock
	b.line.Agent = true
}

// sshAgent is the agent decision (bootstrap.md §5, ssh.md §6): forward
// exactly when ssh would. If the agent is wanted, the bootstrap's
// connection asks for it, which makes its own bind from its key exchange
// (ssh.md §6.3). The line says agent=yes only once finishAgent has a
// forwarder. A config that wants the agent from a variable that is not
// set, or IdentityAgent none, says why there is none. It returns the
// agent socket to forward, or "".
func (b *spawn) sshAgent(cfg sshconfig.Resolved) string {
	sock, on := bootstrap.AgentSocket(cfg, b.agent, b.ssh.Environ)
	b.log.Info("agent forwarding", "config", cfg.ForwardAgent, "identity agent", cfg.IdentityAgent, "wanted", on, "socket", sock)
	b.ssh.ForwardAgent = on
	switch {
	case on:
		return sock
	case !cfg.ForwardAgent:
		// The user asked for no agent: nothing to say (agent.md §2.4).
	case cfg.IdentityAgent == "none":
		// The config chose no agent; SSH_AUTH_SOCK plays no part, so
		// naming it would point the user at the wrong cause.
		b.agentOff("IdentityAgent is none in the ssh config")
	case strings.HasPrefix(cfg.IdentityAgent, "$"):
		b.agentOff(cfg.IdentityAgent[1:] + " is not set")
	default:
		b.agentOff("SSH_AUTH_SOCK is not set")
	}
	return ""
}

// finishAgent takes the bind that mosey's own SSH made and verified
// (ssh.md §6.5), and pins and forwards it. It waits for the agent
// request's reply. With no bind the agent is off, said once on stderr
// (D25). A run that ended before the reply says why itself.
func (b *spawn) finishAgent(cmd bootstrap.Cmd, cfg sshconfig.Resolved, sock string) {
	if ip, ok := cmd.(*inProcess); ok {
		cmd = ip.Cmd // startPiped's wrapper hides the method
	}
	sb, ok := cmd.(interface{ SessionBind() (agent.Bind, error) })
	if !ok {
		b.agentOff("this SSH gives no session-bind (D25)")
		return
	}
	bind, err := sb.SessionBind()
	switch {
	case errors.Is(err, bootstrap.ErrNoAgentAnswer):
		b.log.Info("no agent: the run ended before the agent request had its reply")
		return
	case err != nil:
		b.agentOff(err.Error())
		return
	}
	b.pinAndForward(bind, cfg, sock)
}

// pinAndForward pins the bind's host key to known_hosts and, if it holds,
// sets up forwarding to the agent at sock with the bind (bootstrap.md §8
// steps 3–5).
func (b *spawn) pinAndForward(bind agent.Bind, cfg sshconfig.Resolved, sock string) {
	host, port := cfg.HostKeyAlias, 22
	if host == "" || host == "none" {
		host, port = cfg.HostName, cfg.Port
	}
	// An alias is looked up bare, whatever the port, as ssh itself looks
	// it up [ssh: a HostKeyAlias entry with no port is accepted on any].
	files := append(slices.Clone(cfg.UserKnownHosts), cfg.GlobalKnownHosts...)
	if err := agent.Pin(bind.HostKey, host, port, files); err != nil {
		b.agentOff(err.Error())
		return
	}
	b.log.Info("agent forwarding on", "socket", sock, "host key", ssh.FingerprintSHA256(bind.HostKey))
	b.forward = &agent.Forwarder{Dial: agent.DialUnix(sock), Bind: bind, Log: b.log}
}

// agentOff says once, before the screen is up, why the agent is not
// forwarded (agent.md §2.4); the session goes on without it.
func (b *spawn) agentOff(why string) {
	b.log.Warn("not forwarding the agent", "why", why)
	if b.saidAgentOff {
		return
	}
	b.saidAgentOff = true
	w := bootstrap.Sanitize(b.stderr)
	fmt.Fprintf(w, "mosey: not forwarding the agent: %s\n", why)
	w.Close()
}

// explain turns a bootstrap failure into what the user reads
// (bootstrap.md §6.4, §10), showing first anything the far side said.
func (b *spawn) explain(err error, status int) error {
	dest := where(b.ssh)
	var (
		remote *bootstrap.RemoteError
		nl     *bootstrap.NoLineError
		ver    *bootstrap.VersionError
		ns     *bootstrap.NoServerError
	)
	switch {
	case errors.As(err, &ns):
		// The probe's answer (§4.7.2): Run copies mosey over.
		return fail(err, "no mosey on %s", dest)
	case errors.As(err, &remote):
		return b.refused(remote)
	case errors.As(err, &ver):
		// D8 V1: one line number each side, both named (§6.4).
		return fail(err, "%s's mosey speaks protocol %d; this mosey speaks %d", dest, ver.Got, bootstrap.Version)
	case errors.Is(err, bootstrap.ErrBadLine):
		return fail(err, "%s sent a malformed mosey line", dest)
	case errors.As(err, &nl):
		b.show(nl.Tail)
		switch {
		case nl.Overflow:
			return fail(err, "%s printed over %d bytes and no mosey line", dest, bootstrap.MaxPreamble)
		case b.ssh.Local():
			// No ssh, no probe: only the launcher's own status (§2.2).
			return fail(err, "%s exited with status %d and no mosey line", localServer(b.ssh), status)
		case status == 255:
			// ssh has said why on stderr already.
			return fail(err, "ssh to %s failed", dest)
		case status == 126 || status == 127:
			if b.ssh.Server == "" {
				// The probe never exits so itself: the mosey on the
				// host's PATH would not run (§4.7.2).
				return fail(fmt.Errorf("%w: %w", bootstrap.ErrNoServer, err),
					"the mosey on %s's PATH would not run (exit %d)", dest, status)
			}
			return fail(fmt.Errorf("%w: %w", bootstrap.ErrNoServer, err),
				"no mosey at %s on %s: install it there or pass -remote", b.ssh.Server, dest)
		case status < 0:
			return fail(err, "ssh to %s was killed", dest)
		}
		return fail(err, "the remote mosey exited with status %d", status)
	}
	return fail(err, "reading from ssh: %v", err)
}

// refused is the user's message for a server's ErrorLine (bootstrap.md
// §6.4).
func (b *spawn) refused(e *bootstrap.RemoteError) error {
	switch e.Code {
	case bootstrap.CodeLine, bootstrap.CodeUnsupported:
		if b.line.Attach == bootstrap.AttachJump && (e.Code == bootstrap.CodeLine || e.Detail == "attach") {
			// A server that does not know !attach=jump refuses the line:
			// the attach value is critical (jump.md §5.1, §9).
			return fail(e, "%s's mosey is older and cannot be a jump host", where(b.ssh))
		}
		if b.line.Attach == bootstrap.AttachSessions && (e.Code == bootstrap.CodeLine || e.Detail == "attach") {
			// The same for !attach=sessions (bootstrap.md §6.2).
			return fail(e, "%s's mosey is older and cannot send a sessions list", where(b.ssh))
		}
		if e.Code == bootstrap.CodeUnsupported {
			// A critical field the server does not know, so it started
			// nothing rather than act without it (versioning.md §3); the
			// detail is the field's key, a word (§6.4).
			return fail(e, "%s's mosey can't do %s yet", where(b.ssh), e.Detail)
		}
		return fail(e, "the server could not read this client's request: a bug, please report it")
	case bootstrap.CodeVersion:
		// A line version the server cannot read: there is one each side,
		// and no fallback (D8 V1, §6.4).
		return fail(e, "%s's mosey speaks protocol %d; this mosey speaks %d", where(b.ssh), e.Proto, bootstrap.Version)
	case bootstrap.CodeAttach:
		// The session's spawner is of another attach protocol (§9.2 step
		// 5).
		session := "the session"
		if b.line.Name != "" {
			session = "session " + b.line.Name
		}
		return attachRefused(e, session, where(b.ssh))
	case bootstrap.CodePlatform:
		// Something the server knows but cannot do on its platform yet:
		// so far only a jump session where forwarding is not offered
		// (jump.md §5.1, §6.5).
		if e.Detail == "attach" {
			return fail(e, "%s cannot be a jump host on this platform yet", where(b.ssh))
		}
		return fail(e, "%s's mosey can't do %s on its platform yet", where(b.ssh), e.Detail)
	case bootstrap.CodeSession:
		return fail(e, "no such session on %s", where(b.ssh))
	case bootstrap.CodeTaken:
		return fail(e, "the session on %s is held by another client", where(b.ssh))
	case bootstrap.CodeDir:
		// -dir names no directory there; nothing was started (§9.2.3).
		// The text is the user's own, checked for controls (§6.2).
		return fail(e, "%s is not a directory on %s, so no session was started", b.line.Dir, where(b.ssh))
	case bootstrap.CodeInternal:
		return fail(e, "the server failed to start (see above)")
	}
	return fail(e, "the server refused: %s (see above)", e.Code)
}

// attachRefused is the user's line for an attach refusal (bootstrap.md
// §6.4): its detail is the session's attach protocol and the launcher's,
// "P-N", so the line names both whether or not the launcher's stderr is
// shown. The detail is the far side's, but a word (§6.4: letters, digits
// and ._+-), so nothing in it can drive the terminal.
func attachRefused(e *bootstrap.RemoteError, session, dest string) error {
	theirs, ours, ok := strings.Cut(e.Detail, "-")
	if !ok || theirs == "" || ours == "" {
		return fail(e, "%s on %s speaks attach protocol %s, which %s's mosey cannot attach", session, dest, e.Detail, dest)
	}
	return fail(e, "%s on %s speaks attach protocol %s; %s's mosey speaks %s", session, dest, theirs, dest, ours)
}

// show writes what the far side said to stderr, filtered.
func (b *spawn) show(p []byte) {
	if len(p) == 0 {
		return
	}
	w := bootstrap.Sanitize(b.stderr)
	w.Write(p)
	w.Close()
	if p[len(p)-1] != '\n' {
		b.stderr.Write([]byte("\n"))
	}
}

// where names the host for the user's messages: the destination as they
// typed it, localhost for this machine (bootstrap.md §2.2).
func where(s bootstrap.SSH) string {
	return s.Destination
}

// remoteMark is the host the terminal is marked remote with (screen.md
// §8.8): the destination as typed, unless it is `localhost`, this machine
// with no ssh (bootstrap.md §2.2). me@localhost and 127.0.0.1 go through
// ssh and are marked, as an ssh to them would count as remote.
func remoteMark(s bootstrap.SSH) string {
	if s.Local() {
		return ""
	}
	return s.Destination
}

// again is the destination to repeat in a command the user is told to
// run, with its leading space: none for this machine, which is mosey's
// default (bootstrap.md §2.2).
func again(s bootstrap.SSH) string {
	if s.Local() {
		return ""
	}
	return " " + s.Destination
}

// localServer names the binary a local bootstrap ran (bootstrap.md §2.2).
func localServer(s bootstrap.SSH) string {
	if s.Server == "" {
		return "this mosey's --serve"
	}
	return s.Server
}

// piped is the parent's ends of a child's stdio pipes, and the run to
// wait for and signal.
type piped struct {
	stdin          io.WriteCloser
	stdout, stderr io.ReadCloser
	cmd            bootstrap.Cmd
}

// inProcessRun is a Cmd that says, before Start, that it runs in this
// process: mosey's own SSH (ssh.md §2.3). A Cmd's Pid says so only after
// Start, and the pipes are chosen before it.
type inProcessRun interface{ InProcess() bool }

// startPiped starts cmd with its stdio on pipes the parent holds.
//
// A process gets *os.File pipes rather than exec's own, so cmd.Wait never
// waits on a copying goroutine and the parent decides when each end
// closes. A process has its own copies of the child's ends, so the parent
// closes its copies at once.
//
// A run in this process gets io.Pipes: nothing leaves the process, and a
// goroutine that waits on one is durably blocked, so the client's tests
// can run a whole hand-up in a synctest bubble (D18). The run writes to
// the child's ends in this process, so they are closed only when the run
// ends: then stdout reads EOF, as it does when ssh exits, and a write to
// stdin that the run never read fails.
func startPiped(cmd bootstrap.Cmd) (*piped, error) {
	if r, ok := cmd.(inProcessRun); ok && r.InProcess() {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		cmd.SetStdio(inR, outW, errW)
		closeChildEnds := func() {
			inR.Close()
			outW.Close()
			errW.Close()
		}
		if err := cmd.Start(); err != nil {
			closeChildEnds()
			return nil, err
		}
		return &piped{stdin: inW, stdout: outR, stderr: errR, cmd: waitInProcess(cmd, closeChildEnds)}, nil
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, err
	}
	cmd.SetStdio(inR, outW, errW)
	closeChildEnds := func() {
		inR.Close()
		outW.Close()
		errW.Close()
	}
	if err := cmd.Start(); err != nil {
		closeChildEnds()
		inW.Close()
		outR.Close()
		errR.Close()
		return nil, err
	}
	p := &piped{stdin: inW, stdout: outR, stderr: errR, cmd: cmd}
	if cmd.Pid() != 0 {
		closeChildEnds()
		return p, nil
	}
	p.cmd = waitInProcess(cmd, closeChildEnds)
	return p, nil
}

// waitInProcess waits for a run with no process, once, and closes the
// child's ends of its pipes when it ends.
func waitInProcess(cmd bootstrap.Cmd, closeChildEnds func()) *inProcess {
	ip := &inProcess{Cmd: cmd, done: make(chan struct{})}
	go func() {
		ip.err = cmd.Wait()
		closeChildEnds()
		close(ip.done)
	}()
	return ip
}

// inProcess is a run with no process, waited for once by startPiped,
// which closes the child's ends of the pipes when it ends.
type inProcess struct {
	bootstrap.Cmd
	done chan struct{}
	err  error
}

func (c *inProcess) Wait() error {
	<-c.done
	return c.err
}

// drain reads what ssh's stdout still says after the line, up to a bound,
// so ssh is never blocked writing it, then closes it.
func drain(r io.ReadCloser) {
	io.Copy(io.Discard, io.LimitReader(r, maxDrain))
	r.Close()
}

// reap waits for the bootstrap ssh to exit, which after its stdout has
// ended it should within a round trip, and makes sure it does
// (bootstrap.md §4.3): SIGTERM after sshExitWait, SIGKILL sshKillWait
// later. It returns ssh's exit status. After a good line it runs in the
// background, and a non-zero exit is logged, not fatal: the session no
// longer depends on SSH.
func reap(cmd bootstrap.Cmd, log *slog.Logger) int {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(sshExitWait):
		log.Warn("bootstrap ssh still running; terminating it")
		cmd.Signal(syscall.SIGTERM)
		select {
		case err = <-done:
		case <-time.After(sshKillWait):
			cmd.Signal(os.Kill)
			err = <-done
		}
	}
	status := bootstrap.ExitStatus(err)
	log.Info("bootstrap ssh exited", "status", status)
	return status
}

func waitFor(c <-chan struct{}, d time.Duration) {
	select {
	case <-c:
	case <-time.After(d):
	}
}

// switchWriter is a writer whose destination can change while it is
// being written to: ssh's stderr moves from the user to the log when the
// line arrives.
type switchWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *switchWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.w.Write(p)
	return len(p), nil
}

func (s *switchWriter) set(w io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.w = w
}

// logLines logs each line written to it, already filtered, as one record.
type logLines struct {
	log  *slog.Logger
	part []byte
}

func (l *logLines) Write(p []byte) (int, error) {
	l.part = append(l.part, p...)
	for {
		i := bytes.IndexByte(l.part, '\n')
		if i < 0 {
			break
		}
		if line := strings.TrimSpace(string(l.part[:i])); line != "" {
			l.log.Info("ssh stderr", "line", line)
		}
		l.part = l.part[i+1:]
	}
	if len(l.part) > bootstrap.MaxSanitizedLine*4 {
		l.log.Info("ssh stderr", "line", string(l.part))
		l.part = nil
	}
	return len(p), nil
}
