package sshclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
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

// kexAlgorithms is ssh.md §4.2's list: the post-quantum hybrid only. A
// recorded session must stay secret against a future quantum computer,
// and every host Dan reaches offers it (OpenSSH 9.9 and later). There is
// no classical fallback and no setting for one [choice: Dan, 2026-12-05,
// strict]. It answers with message 31 [x/crypto], which a session-bind
// read from the key exchange needs (ssh.md §6.3).
var kexAlgorithms = []string{ssh.KeyExchangeMLKEM768X25519}

// ciphers is ssh.md §4.2's list: AEAD ciphers with 256-bit keys only
// [choice]. Grover's search halves a key's strength against a quantum
// computer, and a 256-bit key keeps a wide margin. AES-GCM comes first:
// it has hardware help on amd64 and arm64 [Go crypto/aes].
var ciphers = []string{ssh.CipherAES256GCM, ssh.CipherChaCha20Poly1305}

// macs is ssh.md §4.2's list. Both ciphers carry their own tag, so no MAC
// is negotiated [x/crypto, PROTOCOL.chacha20poly1305]. The list is set so
// that no weaker MAC is ever offered.
var macs = []string{ssh.HMACSHA512ETM, ssh.HMACSHA256ETM}

// pubkeyAlgorithms is mosey's own PubkeyAcceptedAlgorithms list (ssh.md
// §4.3): the signature algorithms that a user key may sign with, the
// post-quantum composite first. Each certificate name is the key's own
// algorithm with a certificate from the agent [x/crypto]. An RSA key
// signs with SHA-2 only, never ssh-rsa (SHA-1).
var pubkeyAlgorithms = []string{
	ssh.KeyAlgoMLDSA44Ed25519, ssh.CertAlgoMLDSA44Ed25519,
	ssh.KeyAlgoED25519, ssh.CertAlgoED25519v01,
	ssh.KeyAlgoSKED25519, ssh.CertAlgoSKED25519v01,
	ssh.KeyAlgoECDSA256, ssh.CertAlgoECDSA256v01,
	ssh.KeyAlgoECDSA384, ssh.CertAlgoECDSA384v01,
	ssh.KeyAlgoECDSA521, ssh.CertAlgoECDSA521v01,
	ssh.KeyAlgoSKECDSA256, ssh.CertAlgoSKECDSA256v01,
	ssh.KeyAlgoRSASHA512, ssh.CertAlgoRSASHA512v01,
	ssh.KeyAlgoRSASHA256, ssh.CertAlgoRSASHA256v01,
}

// ErrNoSessionBind is why mosey's own SSH forwards no agent when it has
// no verified session-bind: D25 allows forwarding only with a trustworthy
// bind (ssh.md §6.3). SessionBind wraps it with the reason.
var ErrNoSessionBind = errors.New("mosey's own SSH has no verified session-bind (D25)")

// ErrAgentRefused is a server that refused auth-agent-req@openssh.com: it
// has AllowAgentForwarding no. The agent is then off, as with ssh -A
// (ssh.md §6.4, agent.md §1).
var ErrAgentRefused = errors.New("the server refused agent forwarding")

// errAgentNotAsked is SessionBind on a run that did not ask for the agent.
var errAgentNotAsked = errors.New("this run did not ask for the agent")

// errNotConnected is SessionBind on a run that has not started, or that
// ended before the agent request had its reply. It wraps
// bootstrap.ErrNoAgentAnswer, so the client can tell it from a refusal.
var errNotConnected = fmt.Errorf("the SSH connection is not up: %w", bootstrap.ErrNoAgentAnswer)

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
	config sshconfig.Resolved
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
	// bind and bindErr are SessionBind's answer, set once the agent
	// request has its reply, before the exec request (ssh.md §6.5).
	// answered closes then.
	bind     agent.Bind
	bindErr  error
	answered chan struct{}
	// reached is the address A connected this run's stream to, through a
	// jump host (jump.md §7.2).
	reached netip.Addr
}

var _ bootstrap.Cmd = (*Cmd)(nil)

func (c *Cmd) SetStdio(stdin io.Reader, stdout, stderr io.Writer) {
	c.stdin, c.stdout, c.stderr.w = stdin, stdout, stderr
}

func (c *Cmd) Name() string { return "mosey's ssh" }

// Pid is 0: the run is in this process (ssh.md §2.3).
func (c *Cmd) Pid() int { return 0 }

// InProcess says, before Start, that the run is in this process, so the
// client gives it pipes in memory rather than files.
func (c *Cmd) InProcess() bool { return true }

// SessionBind is the bind of this connection with is_forwarding 1,
// verified (ssh.md §6.3, §6.5), or an error that says why there is none.
// It waits until the agent request has its reply, or the run ends. The
// client calls it before it writes the line, so the line says
// !agent=yes only for an agent that is forwarded (bootstrap.md §8).
func (c *Cmd) SessionBind() (agent.Bind, error) {
	c.mu.Lock()
	ask, started, answered, done := c.req.ForwardAgent, c.started, c.answered, c.done
	c.mu.Unlock()
	switch {
	case !ask:
		return agent.Bind{}, errAgentNotAsked
	case !started:
		return agent.Bind{}, errNotConnected
	}
	select {
	case <-answered:
	case <-done:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bind.IsZero() && c.bindErr == nil {
		return agent.Bind{}, errNotConnected
	}
	return c.bind, c.bindErr
}

// Reached is the IP address that A connected this run's SSH stream to,
// when the run went through a jump host: the address its ACCEPT carried
// (jump.md §4.3). The client sends B's UDP there, to the host whose host
// key it checked (§7.2). It is the zero Addr before the dial, and for a
// run that did not go through a jump host.
func (c *Cmd) Reached() netip.Addr {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reached
}

// setBind is the answer to the agent request. It is called at most once
// for each run.
func (c *Cmd) setBind(b agent.Bind, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bind, c.bindErr = b, err
	close(c.answered)
}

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
	c.cancel, c.done, c.answered = cancel, make(chan struct{}), make(chan struct{})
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
	// The config is the client's own, from Resolve, but a test may build
	// one by hand, so what the dial needs is checked.
	s := c.config
	if s.HostName == "" || s.User == "" || s.Port < 1 || s.Port > 65535 {
		return c.fail(errors.New("the config has no host name, no user or no port"))
	}
	if s.Host == "" {
		s.Host = s.HostName
	}
	algos, err := algorithmsOf(s)
	if err != nil {
		return c.fail(err)
	}
	name, port, known := knownHostsName(s)
	hk, err := loadHostKeys(s.Host, name, port, known, algos.hostKey)
	if err != nil {
		return c.fail(err)
	}
	var conn net.Conn
	switch {
	case c.t.Jump != nil:
		conn, err = c.t.dialJump(ctx, s.HostName, s.Port, s.ConnectTimeout)
		if err != nil && ctx.Err() == nil {
			// The dialer's owner says why, in one line of its own words
			// (jump.md §9: "A cannot find HOST"), so nothing is printed
			// here: a second line would say the same thing again.
			return &ExitError{Code: StatusFailed, Err: err}
		}
	case s.ProxyJump != nil:
		// A jump host that is not connected: to dial straight to the
		// host would ignore it (jump.md §5).
		err = fmt.Errorf("%s: the jump host %s is not connected", s.Host, s.ProxyJumpText)
	case s.ProxyCommand != "":
		conn, err = startProxy(s.ProxyCommand, c.t.Environ, c.req.Batch, &c.stderr)
	default:
		conn, err = c.t.dialDirect(ctx, s.Host, s.HostName, s.Port, s.ConnectTimeout)
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.fail(err)
	}
	defer conn.Close()
	c.mu.Lock()
	c.reached = reachedOf(conn)
	c.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// The tap reads the server's key exchange reply for the session-bind
	// (ssh.md §6.3). It changes nothing that x/crypto reads.
	tap := newKexTap(conn)

	// ConnectTimeout bounds the version exchange and the key exchange,
	// with a ProxyCommand too [ssh: checked black-box, OpenSSH 10.6p2:
	// ConnectTimeout=1 with ProxyCommand "sleep 4" fails after 1 s,
	// "timed out during banner exchange"]. It does not bound the
	// authentication, so an agent's confirmation has the time it needs
	// (ssh.md §4.1).
	if s.ConnectTimeout > 0 {
		conn.SetDeadline(time.Now().Add(s.ConnectTimeout))
	}
	var ag sshagent.Agent
	forwarded := !c.t.Forwarded.Bind.IsZero()
	if a, err := c.loginAgent(ctx, s.IdentityAgent); err != nil {
		if forwarded {
			// A forwarded login signs only through the agent, so with
			// none it cannot log in (jump.md §14.2).
			return c.fail(err)
		}
	} else if a != nil {
		defer a.Close()
		ag = &authAgent{ExtendedAgent: sshagent.NewClient(a), bind: func(sid []byte) ([]byte, error) {
			key := hk.acceptedKey()
			sig, err := tap.signature(key, sid)
			if err != nil {
				return nil, err
			}
			return agent.BindContents(key.Marshal(), sid, sig, false), nil
		}, strict: forwarded}
	}
	l := c.login(ctx, s, ag)
	var notes []string
	var offered []ssh.Signer
	auth := ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
		conn.SetDeadline(time.Time{})
		offered, notes = signers(s.IdentityFiles, s.IdentitiesOnly, ag, algos.pubkey, forwarded, l.fromFile)
		return offered, nil
	})
	cfg := &ssh.ClientConfig{
		User:              s.User,
		Auth:              []ssh.AuthMethod{auth},
		HostKeyCallback:   hk.callback,
		HostKeyAlgorithms: hk.algos,
		// After a declined key, or a key whose passphrase was wrong three
		// times, ssh goes on to the next key (ssh.md §4.3.1). x/crypto
		// ends its publickey method when a signer fails, but an error of
		// a method is not fatal, and AuthCallback may give a method
		// again: a new publickey method with the keys after that one, on
		// this same connection, whose host key is already checked.
		AuthCallback: func(*ssh.ClientAuthContext) (ssh.AuthMethod, error) {
			if rest := l.after(offered); len(rest) > 0 {
				return ssh.PublicKeys(rest...), nil
			}
			return nil, nil
		},
	}
	cfg.KeyExchanges = algos.kex
	cfg.Ciphers = algos.ciphers
	cfg.MACs = algos.macs
	sc, chans, reqs, err := ssh.NewClientConn(tap, hk.addr, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.fail(handshakeError(err, s, append(notes, l.allNotes()...)))
	}
	conn.SetDeadline(time.Time{})
	var bind agent.Bind
	var bindErr error
	if c.req.ForwardAgent {
		bind, bindErr = sessionBind(tap, hk.acceptedKey(), sc.SessionID())
	}
	client := ssh.NewClient(sc, chans, reqs)
	defer client.Close()
	return c.session(ctx, client, bind, bindErr)
}

// login is this run's use of the key files (ssh.md §4.3). It may ask
// for a passphrase only on an interactive start with BatchMode no and a
// prompt to ask with (§4.3.2); a batch run uses only keys that an earlier
// prompt unlocked.
// AddKeysToAgent adds to ag, the agent that IdentityAgent selects (§4.3.3).
func (c *Cmd) login(ctx context.Context, s sshconfig.Resolved, ag sshagent.Agent) *login {
	keys := c.t.Keys
	if keys == nil {
		keys = NewKeyStore()
	}
	l := &login{ctx: ctx, store: keys, addKeys: s.AddKeysToAgent, agent: ag, stderr: &c.stderr}
	if !c.req.Batch && !s.BatchMode {
		l.prompts = c.t.Prompts
	}
	return l
}

// loginAgent is the agent connection that the login signs on. For a
// forwarded login (jump.md §14.2) it is a new connection to the agent that
// the client forwards to A, which first gets A's bind, with is_forwarding
// 1, as the agent connection of `ssh -A A` gets it; the login's own bind
// follows before the first sign. Otherwise it is the agent that
// IdentityAgent selects (agentConn). nil and no error is no agent.
func (c *Cmd) loginAgent(ctx context.Context, identityAgent string) (net.Conn, error) {
	f := c.t.Forwarded
	if f.Bind.IsZero() {
		return c.t.agentConn(identityAgent)
	}
	if f.Dial == nil {
		return nil, errors.New("a forwarded login with no agent to sign through")
	}
	actx, cancel := context.WithTimeout(ctx, agent.DialTimeout)
	defer cancel()
	conn, err := f.Dial(actx)
	if err != nil {
		return nil, fmt.Errorf("connecting to the forwarded agent: %w", err)
	}
	if err := agent.Replay(actx, conn, f.Bind); err != nil {
		conn.Close()
		return nil, fmt.Errorf("binding the forwarded agent to the jump host: %w", err)
	}
	return conn, nil
}

// sessionBind is the connection's bind with is_forwarding 1 (ssh.md
// §6.3): the server's signature from the tap, verified by the host key
// that known_hosts accepted over the session identifier, built into a
// frame and read back with agent.ParseBind.
func sessionBind(tap *kexTap, key ssh.PublicKey, sid []byte) (agent.Bind, error) {
	sig, err := tap.signature(key, sid)
	if err != nil {
		return agent.Bind{}, fmt.Errorf("%w: %w", ErrNoSessionBind, err)
	}
	b, err := agent.NewBind(key.Marshal(), sid, sig)
	if err != nil {
		return agent.Bind{}, fmt.Errorf("%w: %w", ErrNoSessionBind, err)
	}
	return b, nil
}

// handshakeError says what failed in ssh's words.
func handshakeError(err error, s sshconfig.Resolved, notes []string) error {
	var uh *UnknownHostError
	var hk *HostKeyError
	var ne *ssh.AlgorithmNegotiationError
	switch {
	case errors.As(err, &ne):
		// A server with no post-quantum key exchange ends here. It is not
		// a fault to retry with weaker settings (ssh.md §4.2).
		return fmt.Errorf("%s port %d: no common algorithm for %s: the server offers %s; mosey's own SSH accepts only %s",
			s.Host, s.Port, ne.What, methods(ne.RequestedAlgorithms), methods(ne.SupportedAlgorithms))
	case errors.As(err, &uh):
		return uh
	case errors.As(err, &hk):
		return hk
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("connection to host %s port %d timed out during the key exchange", s.Host, s.Port)
	case errors.As(err, new(*PassphraseError)) || strings.Contains(err.Error(), "unable to authenticate"):
		// The last key was declined, or its prompt failed: no key is
		// left, so the login fails as with no key (ssh.md §4.3.1).
		msg := fmt.Sprintf("%s@%s: Permission denied (publickey)", s.User, s.Host)
		if len(notes) > 0 {
			msg += "; " + strings.Join(notes, "; ")
		}
		return errors.New(msg)
	}
	return fmt.Errorf("%s port %d: %w", s.Host, s.Port, err)
}

// methods is a KEXINIT name-list for a message, with no pseudo-method:
// ext-info-c and ext-info-s [RFC 8308 §2.1], and the strict key
// exchange markers [ssh: PROTOCOL, "strict key exchange"]. They name no algorithm.
func methods(names []string) string {
	var out []string
	for _, n := range names {
		if !strings.HasPrefix(n, "ext-info-") && !strings.HasPrefix(n, "kex-strict-") {
			out = append(out, n)
		}
	}
	return strings.Join(out, ",")
}

// session runs the exec request on one session channel, with no pty, no
// environment, no X11 and no forwarding but the agent's (ssh.md §4.4),
// and maps its end to ssh's exit status (ssh.md §4.5).
func (c *Cmd) session(ctx context.Context, client *ssh.Client, bind agent.Bind, bindErr error) error {
	sess, err := client.NewSession()
	if err != nil {
		return c.fail(fmt.Errorf("opening a session: %w", err))
	}
	defer sess.Close()
	if c.req.ForwardAgent {
		// D25: the agent is asked for only with a verified bind. The
		// request only finds out whether the server allows forwarding:
		// mosey's own agent channel does the forwarding (agent.md §3),
		// so no handler is registered, and x/crypto refuses every agent
		// channel the server opens on this connection (ssh.md §6.4).
		if bindErr == nil {
			if err := sshagent.RequestAgentForwarding(sess); err != nil {
				bind, bindErr = agent.Bind{}, fmt.Errorf("%w: %w", ErrAgentRefused, err)
			}
		}
		c.setBind(bind, bindErr)
	}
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
