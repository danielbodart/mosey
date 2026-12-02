package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
)

// Timings of the bootstrap ssh after its line (bootstrap.md §4.3).
const (
	// sshExitWait is how long ssh has to exit once the line is out: the
	// launcher has exited by then, so it should take a round trip. It is
	// S3's capture deadline, which the agent slice will need it to be.
	sshExitWait = 10 * time.Second
	// sshKillWait is how long a SIGTERMed ssh has before SIGKILL.
	sshKillWait = time.Second
	// maxDrain bounds what is read from ssh's stdout after the line.
	maxDrain = 64 << 10
)

// spawn is the bootstrap: ssh -G, then the bootstrap ssh, the ClientLine
// up its stdin and the CredentialLine back (bootstrap.md §3–§6). It
// returns the line and the config, and leaves ssh to be reaped in the
// background. Everything it prints goes to stderr through the §6.5
// filter, while the terminal is still cooked.
type spawn struct {
	ssh    bootstrap.SSH
	line   bootstrap.ClientLine
	stderr io.Writer
	log    *slog.Logger
	getenv func(string) string
	// cfg is what ssh -G said, once run has asked it.
	cfg bootstrap.Config
	// forward is the agent forwarding the bootstrap set up, or nil for
	// none (bootstrap.md §5, §8); saidAgentOff is whether the user has
	// been told why not, which run, tried again after a D7 copy, says
	// only once.
	forward      *agent.Forwarder
	saidAgentOff bool
	// localAgent is the agent socket a local session's shell is given
	// (bootstrap.md §2.2), or "".
	localAgent string
}

func (b *spawn) run(ctx context.Context) (bootstrap.CredentialLine, bootstrap.Config, error) {
	dest := where(b.ssh)
	cfg, err := b.ssh.Resolve(ctx)
	if err != nil {
		var re *bootstrap.ResolveError
		if errors.As(err, &re) {
			b.show(re.Stderr)
		}
		if ctx.Err() != nil {
			return bootstrap.CredentialLine{}, nil, ctx.Err()
		}
		return bootstrap.CredentialLine{}, nil, fail(err, "%s %s failed", resolver(b.ssh), dest)
	}
	b.cfg = cfg
	// D25: forward the agent exactly when ssh would (bootstrap.md §5),
	// through a capture socket that takes ssh's own session-bind (§8).
	// With no ssh there is no bind, and no far host to need one (§2.2).
	var (
		capt *agent.Capture
		sock string
	)
	switch {
	case b.ssh.Local():
		b.startLocalAgent()
	case b.ssh.Transport != nil:
		sock = b.ownSSHAgent(cfg)
	default:
		if capt, sock = b.startCapture(cfg); capt != nil {
			defer capt.Close()
		}
	}

	cmd := b.ssh.Command(ctx, cfg)
	p, err := startPiped(cmd)
	if err != nil {
		return bootstrap.CredentialLine{}, nil, fail(err, "running %s: %v", cmd.Name(), err)
	}
	cmd = p.cmd
	b.log.Info("bootstrap ssh started", "pid", cmd.Pid(), "ssh", cmd.Name(), "destination", dest, "server", b.ssh.Server)
	if capt != nil {
		// The only connection the capture takes is our ssh's.
		capt.Expect(cmd.Pid())
	}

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

	// One write, before authentication: at most 4 KiB into a 64 KiB pipe,
	// so it cannot block, and ssh delivers it and then EOF.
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
			return bootstrap.CredentialLine{}, nil, ctx.Err()
		}
		return bootstrap.CredentialLine{}, nil, b.explain(err, status)
	}
	sink.set(&logLines{log: b.log})
	go drain(p.stdout)
	exited := make(chan struct{})
	go func() { reap(cmd, b.log); close(exited) }()
	b.log.Info("credential line read", "addr", cred.Addr, "port", cred.Port)
	switch {
	case capt != nil:
		b.finishCapture(ctx, capt, cfg, sock, exited)
	case b.ssh.ForwardAgent:
		b.finishOwnSSH(cmd, cfg, sock)
	}
	if b.localAgent != "" {
		b.forward = &agent.Forwarder{Dial: agent.DialUnix(b.localAgent), Unbound: true, Log: b.log}
	}
	return cred, cfg, nil
}

// startLocalAgent is §2.2's agent decision for a session on this machine:
// its shell gets the agent this client has, as a shell in a local terminal
// would, through the session's own agent socket, so the agent follows
// whichever client is attached. -a says no agent; -A with no SSH_AUTH_SOCK
// says why there is none, as over ssh. Nothing else applies: there is no
// ssh config to read.
func (b *spawn) startLocalAgent() {
	b.localAgent = ""
	sock := b.getenv("SSH_AUTH_SOCK")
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

// startCapture decides whether to forward the agent (bootstrap.md §5) and,
// if so, listens on a capture socket, points the bootstrap ssh's
// ForwardAgent at it, and says agent=yes in the line (§8 steps 1–2). It
// returns the capture and the agent socket to forward, or nil.
func (b *spawn) startCapture(cfg bootstrap.Config) (*agent.Capture, string) {
	sock, on := bootstrap.AgentSocket(cfg, b.getenv)
	fa := cfg.Get("forwardagent")
	b.log.Info("agent forwarding", "config", fa, "wanted", on, "socket", sock)
	if !on {
		if fa != "" && fa != "no" {
			name := "SSH_AUTH_SOCK"
			if strings.HasPrefix(fa, "$") {
				name = fa[1:]
			}
			b.agentOff(name + " is not set")
		}
		return nil, ""
	}
	capt, err := agent.ListenCapture(agent.CaptureDir(b.getenv))
	if err != nil {
		b.agentOff(err.Error())
		return nil, ""
	}
	b.ssh.AgentCapture = capt.Path
	b.line.Agent = true
	return capt, sock
}

// ownSSHAgent is the agent decision on mosey's own SSH (ssh.md §6): the
// same rule as startCapture. If the agent is wanted, the bootstrap's
// connection asks for it, which makes its own bind from its key exchange
// (ssh.md §6.3), and the line says agent=yes. It returns the agent socket
// to forward, or "".
func (b *spawn) ownSSHAgent(cfg bootstrap.Config) string {
	sock, on := bootstrap.AgentSocket(cfg, b.getenv)
	b.log.Info("agent forwarding", "config", cfg.Get("forwardagent"), "wanted", on, "socket", sock, "own ssh", true)
	b.ssh.ForwardAgent = on
	if !on {
		return ""
	}
	b.line.Agent = true
	return sock
}

// finishOwnSSH takes the bind that mosey's own SSH made and verified
// (ssh.md §6.5), and pins and forwards it as finishCapture does. With no
// bind the agent is off, said once on stderr (D25).
func (b *spawn) finishOwnSSH(cmd bootstrap.Cmd, cfg bootstrap.Config, sock string) {
	if ip, ok := cmd.(*inProcess); ok {
		cmd = ip.Cmd // startPiped's wrapper hides the method
	}
	sb, ok := cmd.(interface{ SessionBind() (agent.Bind, error) })
	if !ok {
		b.agentOff("this SSH gives no session-bind (D25)")
		return
	}
	bind, err := sb.SessionBind()
	if err != nil {
		b.agentOff(err.Error())
		return
	}
	b.pinAndForward(bind, cfg, sock)
}

// finishCapture waits for the capture's final state, pins the bind to
// known_hosts, and, if both hold, sets up forwarding (bootstrap.md §8
// steps 4–7). Anything else leaves the agent off, said once on stderr.
func (b *spawn) finishCapture(ctx context.Context, capt *agent.Capture, cfg bootstrap.Config, sock string, exited <-chan struct{}) {
	// The bind normally came before the line did; the bound is for a
	// far side that holds the channel, and the time ssh may take to exit.
	ctx, cancel := context.WithTimeout(ctx, agent.CaptureDeadline+sshExitWait)
	defer cancel()
	bind, err := capt.Result(ctx, exited)
	if err != nil {
		b.agentOff(err.Error())
		return
	}
	b.pinAndForward(bind, cfg, sock)
}

// pinAndForward pins the bind's host key to known_hosts and, if it holds,
// sets up forwarding to the agent at sock with the bind (bootstrap.md §8
// steps 5–7). Both paths, the capture and mosey's own SSH, end here.
func (b *spawn) pinAndForward(bind agent.Bind, cfg bootstrap.Config, sock string) {
	host, port := cfg.Get("hostkeyalias"), 22
	if host == "" || host == "none" {
		host = cfg.Get("hostname")
		if p, err := strconv.Atoi(cfg.Get("port")); err == nil {
			port = p
		}
	}
	// An alias is looked up bare, whatever the port, as ssh itself looks
	// it up [ssh: a HostKeyAlias entry with no port is accepted on any].
	files := append(strings.Fields(cfg.Get("userknownhostsfile")), strings.Fields(cfg.Get("globalknownhostsfile"))...)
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
	case bootstrap.CodeLine:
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
	case bootstrap.CodeUnsupported:
		// A critical field the server does not know, so it started
		// nothing rather than act without it (versioning.md §3); the
		// detail is the field's key, a word (§6.4).
		return fail(e, "%s's mosey can't do %s yet", where(b.ssh), e.Detail)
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

// resolver names what read the user's ssh config, for a message: ssh -G,
// or mosey's own SSH, which runs no ssh (ssh.md §2.4).
func resolver(s bootstrap.SSH) string {
	if s.Transport != nil {
		return "reading the ssh config for"
	}
	return "ssh -G"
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
	stdin          *os.File
	stdout, stderr *os.File
	cmd            bootstrap.Cmd
}

// startPiped starts cmd with its stdio on pipes the parent holds. The
// pipes are *os.Files rather than exec's own, so cmd.Wait never waits on
// a copying goroutine and the parent decides when each end closes.
//
// A process has its own copies of the child's ends, so the parent closes
// its copies at once. A run with no process (mosey's own SSH, ssh.md
// §2.3, which has Pid 0) writes to the parent's copies in this process,
// so they are closed only when the run ends: then stdout reads EOF, as
// it does when ssh exits.
func startPiped(cmd bootstrap.Cmd) (*piped, error) {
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
	ip := &inProcess{Cmd: cmd, done: make(chan struct{})}
	go func() {
		ip.err = cmd.Wait()
		closeChildEnds()
		close(ip.done)
	}()
	p.cmd = ip
	return p, nil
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
