package sshclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
)

// Exit statuses, as ssh gives them [ssh: ssh(1)] (ssh.md §4.5).
const (
	// StatusFailed is ssh's own failure: the dial, the proxy, the host
	// key, the key exchange or the authentication. It is also an
	// exit-signal, or a channel that closed with no status [choice: the
	// client then says "ssh failed"].
	StatusFailed = 255
	// StatusKilled is a run that Signal or the context ended, as
	// ExitCode gives for a killed process.
	StatusKilled = -1
)

// kexAlgorithms is ssh.md §4.2's list: no group exchange and no SHA-1.
// Every method in it answers with message 31 [RFC 4253 §8, RFC 5656 §4],
// which a session-bind read from the key exchange needs (ssh.md §6.3).
var kexAlgorithms = []string{
	ssh.KeyExchangeMLKEM768X25519,
	ssh.KeyExchangeCurve25519,
	"curve25519-sha256@libssh.org",
	ssh.KeyExchangeECDHP256,
	ssh.KeyExchangeECDHP384,
	ssh.KeyExchangeECDHP521,
	ssh.KeyExchangeDH14SHA256,
	ssh.KeyExchangeDH16SHA512,
}

// ErrNoSessionBind is why mosey's own SSH forwards no agent: D25 allows
// forwarding only with a trustworthy session-bind, and x/crypto does not
// expose the server's signature that a bind needs (ssh.md §6.2). How to
// get it is Dan's question (ssh.md §10, question 1).
var ErrNoSessionBind = errors.New("mosey's own SSH makes no session-bind yet, so it forwards no agent (D25)")

// agentOffLine is the one line a run that asks for the agent writes on
// stderr (ssh.md §6.3, agent.md §2.4).
const agentOffLine = "mosey: no agent forwarding: mosey's own SSH makes no session-bind yet (D25)\n"

// ExitError is a run that did not exit 0. ExitCode gives the numbers ssh
// exits with (ssh.md §4.5), so bootstrap.ExitStatus reads it.
type ExitError struct {
	Code int
	Err  error // the cause, for StatusFailed and StatusKilled
}

func (e *ExitError) ExitCode() int { return e.Code }
func (e *ExitError) Unwrap() error { return e.Err }
func (e *ExitError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("exit status %d: %v", e.Code, e.Err)
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

// Cmd is one SSH connection, one session and one exec request (ssh.md
// §2.2, §4.4), with the shape of *exec.Cmd. Start returns at once: the
// dial and the handshake run in a goroutine, as they run in the ssh
// process on the system path, so every failure arrives through Wait.
type Cmd struct {
	t      Transport
	ctx    context.Context
	config bootstrap.Config
	req    bootstrap.ExecRequest

	stdin  io.Reader
	stdout io.Writer
	stderr lockedWriter

	mu      sync.Mutex
	started bool
	killed  bool
	cancel  context.CancelFunc
	done    chan struct{}
	err     error
}

var _ bootstrap.Cmd = (*Cmd)(nil)

func (c *Cmd) SetStdio(stdin io.Reader, stdout, stderr io.Writer) {
	c.stdin, c.stdout, c.stderr.w = stdin, stdout, stderr
}

func (c *Cmd) Name() string { return "mosey's ssh" }

// Pid is 0: there is no ssh process, so no capture (ssh.md §2.3).
func (c *Cmd) Pid() int { return 0 }

// SessionBind is the bind of this connection (ssh.md §6.5). There is none
// yet: see ErrNoSessionBind.
func (c *Cmd) SessionBind() (agent.Bind, error) { return agent.Bind{}, ErrNoSessionBind }

func (c *Cmd) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return errors.New("mosey's ssh: already started")
	}
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	c.started = true
	ctx, cancel := context.WithCancel(c.ctx)
	c.cancel, c.done = cancel, make(chan struct{})
	go func() {
		err := c.run(ctx)
		c.mu.Lock()
		killed := c.killed
		c.mu.Unlock()
		if ctx.Err() != nil && (killed || c.ctx.Err() != nil) {
			err = &ExitError{Code: StatusKilled, Err: errors.New("signal: killed")}
		}
		c.err = err
		cancel()
		close(c.done)
	}()
	return nil
}

func (c *Cmd) Wait() error {
	c.mu.Lock()
	started := c.started
	c.mu.Unlock()
	if !started {
		return errors.New("mosey's ssh: not started")
	}
	<-c.done
	return c.err
}

func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}
	return c.Wait()
}

// Signal ends the run, whatever the signal: there is no process to give
// it to, and the client only ever sends one to stop ssh (bootstrap's
// reap).
func (c *Cmd) Signal(os.Signal) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started {
		return errors.New("mosey's ssh: not started")
	}
	select {
	case <-c.done:
		return os.ErrProcessDone
	default:
	}
	c.killed = true
	c.cancel()
	return nil
}

// fail writes ssh's one line for a failure of its own, and returns
// StatusFailed (ssh.md §4.5).
func (c *Cmd) fail(err error) error {
	fmt.Fprintf(&c.stderr, "mosey: ssh: %v\n", err)
	return &ExitError{Code: StatusFailed, Err: err}
}

func (c *Cmd) run(ctx context.Context) error {
	s, err := fromConfig(c.config)
	if err != nil {
		return c.fail(err)
	}
	if c.req.ForwardAgent {
		// D25: no trustworthy bind, no agent. The session goes on
		// without it, as with ssh -A to a server that refuses it.
		io.WriteString(&c.stderr, agentOffLine)
	}
	// known_hosts is asked about HostKeyAlias, with no port, when it is
	// set (ssh.md §5.1), as bootstrap's pin asks (agent.md §2.3).
	name, port := s.hostName, s.port
	if s.hostKeyAlias != "" && s.hostKeyAlias != "none" {
		name, port = s.hostKeyAlias, 22
	}
	hk, err := loadHostKeys(s.host, name, port, s.knownHosts)
	if err != nil {
		return c.fail(err)
	}
	var conn net.Conn
	if s.proxyCommand != "" {
		conn, err = startProxy(s.proxyCommand, c.t.Environ, c.req.Batch, &c.stderr)
	} else {
		conn, err = c.t.dialDirect(ctx, s.host, s.hostName, s.port, s.connectTimeout)
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.fail(err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	// ConnectTimeout bounds the version exchange and the key exchange,
	// with a ProxyCommand too [ssh: checked black-box, OpenSSH 10.6p2:
	// ConnectTimeout=1 with ProxyCommand "sleep 4" fails after 1 s,
	// "timed out during banner exchange"]. It does not bound the
	// authentication, so an agent's confirmation has the time it needs
	// (ssh.md §4.1).
	if s.connectTimeout > 0 {
		conn.SetDeadline(time.Now().Add(s.connectTimeout))
	}
	var ag sshagent.Agent
	if a, err := c.t.agentConn(s.identityAgent); err == nil && a != nil {
		defer a.Close()
		ag = sshagent.NewClient(a)
	}
	var notes []string
	auth := ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
		conn.SetDeadline(time.Time{})
		var keys []ssh.Signer
		keys, notes = signers(s.identityFiles, s.identitiesOnly, ag)
		return keys, nil
	})
	cfg := &ssh.ClientConfig{
		User:              s.user,
		Auth:              []ssh.AuthMethod{auth},
		HostKeyCallback:   hk.callback,
		HostKeyAlgorithms: hk.algos,
	}
	cfg.KeyExchanges = kexAlgorithms
	sc, chans, reqs, err := ssh.NewClientConn(conn, hk.addr, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.fail(handshakeError(err, s, notes))
	}
	conn.SetDeadline(time.Time{})
	client := ssh.NewClient(sc, chans, reqs)
	defer client.Close()
	return c.session(ctx, client)
}

// handshakeError says what failed in ssh's words.
func handshakeError(err error, s settings, notes []string) error {
	var uh *UnknownHostError
	var hk *HostKeyError
	switch {
	case errors.As(err, &uh):
		return uh
	case errors.As(err, &hk):
		return hk
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("connection to host %s port %d timed out during the key exchange", s.host, s.port)
	case strings.Contains(err.Error(), "unable to authenticate"):
		msg := fmt.Sprintf("%s@%s: Permission denied (publickey)", s.user, s.host)
		if len(notes) > 0 {
			msg += "; " + strings.Join(notes, "; ")
		}
		return errors.New(msg)
	}
	return fmt.Errorf("%s port %d: %w", s.host, s.port, err)
}

// session runs the exec request on one session channel, with no pty, no
// environment, no X11 and no forwarding (ssh.md §4.4), and maps its end
// to ssh's exit status (ssh.md §4.5).
func (c *Cmd) session(ctx context.Context, client *ssh.Client) error {
	sess, err := client.NewSession()
	if err != nil {
		return c.fail(fmt.Errorf("opening a session: %w", err))
	}
	defer sess.Close()
	sess.Stdout, sess.Stderr = c.stdout, &c.stderr
	if sess.Stdout == nil {
		sess.Stdout = io.Discard
	}
	if c.stdin != nil {
		// Not sess.Stdin: Wait would then wait for stdin to end, and a
		// pipe the caller keeps open would hold it for ever. As
		// *exec.Cmd, the copy is not waited for; at the end of stdin it
		// sends EOF [RFC 4254 §5.3].
		w, err := sess.StdinPipe()
		if err != nil {
			return c.fail(err)
		}
		go func() {
			io.Copy(w, c.stdin)
			w.Close()
		}()
	}
	if err := sess.Start(c.req.Remote); err != nil {
		return c.fail(fmt.Errorf("the exec request: %w", err))
	}
	err = sess.Wait()
	var ee *ssh.ExitError
	var em *ssh.ExitMissingError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &ee) && ee.Signal() != "":
		return c.fail(fmt.Errorf("the remote command ended by signal %s", ee.Signal()))
	case errors.As(err, &ee):
		return &ExitError{Code: ee.ExitStatus()}
	case errors.As(err, &em):
		return c.fail(errors.New("the remote command ended with no exit status"))
	}
	return c.fail(err)
}

// lockedWriter serialises the writers of stderr: the session's extended
// data, a ProxyCommand's stderr and Cmd's own lines. A nil w drops all.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.w == nil {
		return len(p), nil
	}
	return l.w.Write(p)
}
