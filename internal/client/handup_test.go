package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshclient"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/userinput"
)

// The client's side of hand-up (jump.md §14) on netsim in a synctest
// bubble (D18): the client, A and B. The client reaches only A; A reaches
// B. A is a stand-in for proto on A: a terminal server that offers the
// agent, direct-tcp, direct-udp and handup, serves SSP with an empty
// screen, forwards as the forward role would, and opens a handup stream
// when the test asks. B has an SSH server, in this process, whose exec is
// B's launcher: it mints a credential for the client's one-shot key and
// writes the credential line. B's mosey is a transport listener with SSP.
// The client runs its real code: its stack, its session on A, the checks,
// mosey's own SSH through the stream on A, the flow, and B's session.

var (
	handupClientIP = netip.MustParseAddr("192.0.2.1")
	handupA        = netip.MustParseAddrPort("198.51.100.1:60001")
	handupBIP      = netip.MustParseAddr("10.1.0.2")
	handupB        = netip.AddrPortFrom(handupBIP, 60002)
)

// fakeAgent is the user's agent, a throwaway one in this process, never
// the user's own (AGENTS.md). It records the contents of each
// session-bind and each sign, and can refuse to sign, as an agent such as
// quoin-signer may for a forwarded sign (jump.md §14.2).
type fakeAgent struct {
	sshagent.ExtendedAgent
	// key is the user's key, which the agent holds and B takes.
	key ed25519.PrivateKey

	mu     sync.Mutex
	events []string // "bind FORWARDING HOSTKEY-FP" and "sign"
	refuse bool
}

// startFakeAgent is an agent with a keyring that holds a new user key.
func startFakeAgent(t *testing.T) *fakeAgent {
	t.Helper()
	key := newUserKey(t)
	kr := sshagent.NewKeyring()
	if err := kr.Add(sshagent.AddedKey{PrivateKey: key}); err != nil {
		t.Fatal(err)
	}
	return &fakeAgent{ExtendedAgent: kr.(sshagent.ExtendedAgent), key: key}
}

// dial connects to the agent over a net.Pipe, not a socket: a goroutine
// that waits on it is durably blocked, so the world runs in a synctest
// bubble.
func (a *fakeAgent) dial(context.Context) (net.Conn, error) {
	c, s := net.Pipe()
	go func() {
		sshagent.ServeAgent(a, s)
		s.Close()
	}()
	return c, nil
}

func (a *fakeAgent) record(e string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
}

func (a *fakeAgent) seen() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.events)
}

func (a *fakeAgent) refuseSigns() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refuse = true
}

func (a *fakeAgent) refusing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refuse
}

// Extension records a session-bind: whether it is for forwarding, and
// the host key it binds.
func (a *fakeAgent) Extension(typ string, contents []byte) ([]byte, error) {
	if typ != agent.SessionBindExtension {
		return nil, sshagent.ErrExtensionUnsupported
	}
	var bind struct {
		HostKey    []byte
		SessionID  []byte
		Signature  []byte
		Forwarding bool
	}
	if err := ssh.Unmarshal(contents, &bind); err != nil {
		a.record("a malformed bind")
		return nil, err
	}
	key, err := ssh.ParsePublicKey(bind.HostKey)
	if err != nil {
		a.record("a bind with no host key")
		return nil, err
	}
	a.record(fmt.Sprintf("bind forwarding=%v %s", bind.Forwarding, ssh.FingerprintSHA256(key)))
	return []byte{6}, nil // SSH_AGENT_SUCCESS
}

func (a *fakeAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.SignWithFlags(key, data, 0)
}

func (a *fakeAgent) SignWithFlags(key ssh.PublicKey, data []byte, flags sshagent.SignatureFlags) (*ssh.Signature, error) {
	a.record("sign")
	if a.refusing() {
		return nil, errors.New("refused by the agent's rules")
	}
	return a.ExtendedAgent.SignWithFlags(key, data, flags)
}

// handupWorld is the client, A and B, and what each did.
type handupWorld struct {
	t      *testing.T
	n      *netsim.Network
	client *netsim.Host
	a, b   *netsim.Host
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	credsA, credsB *handshake.Credentials
	// home is the client's home: its ssh config and known_hosts, in
	// t.TempDir().
	home string
	// aBind is the pinned bind of the client's session to A, and
	// aHostKey A's host key.
	aBind    agent.Bind
	aHostKey ssh.PublicKey
	// bHost is B's SSH host key, and user the key that B takes.
	bHost ssh.Signer
	user  ed25519.PrivateKey
	// mintable says B's launcher mints credentials that B's listener
	// knows; a B whose mosey never answers gets false.
	mintable bool

	term    *stackTerm
	stack   *stack
	session *Session
	ended   chan error

	mu sync.Mutex
	// aMux is A's mux on its current connection from the client.
	aMux *channel.Mux
	// bConns are B's connections from the client.
	bConns []*transport.Conn
	// opened is every destination that A was asked to forward to.
	opened []channel.Request
	// bRuns is every command B's SSH server ran.
	bRuns []string
	// bSID is the session that B's launcher started last.
	bSID [16]byte
	// port is how many sockets R3 made on the client.
	port uint16
}

// handupOptions vary the world.
type handupOptions struct {
	// noAgent is a session to A that forwards no agent.
	noAgent bool
	// local is a session on this machine (bootstrap.md §2.2): its agent
	// is the local one, with no bind.
	local bool
	// agent is the user's agent, if the test has one.
	agent *fakeAgent
	// user is the key the agent holds and B takes; nil makes one.
	user ed25519.PrivateKey
	// connect, if set, replaces the connect to B (§14.1 step 7).
	connect func(ctx context.Context, l *handupLink, b Options) (stackSession, error)
	// reconnect gives the session to A an R3 (bootstrap.md §9.2.2) that
	// resumes it on a new socket, as a new bootstrap would.
	reconnect bool
	// window, if set, is the session to A's painter: a window's layer
	// (§14.3).
	window *fakeLayer
}

// newUserKey is a throwaway user key.
func newUserKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// newHandupWorld starts A and B, writes the client's config, and runs the
// client's stack with its session on A at the bottom.
func newHandupWorld(t *testing.T, o handupOptions) *handupWorld {
	t.Helper()
	w := &handupWorld{t: t, n: netsim.New(21), credsA: handshake.NewCredentials(nil), credsB: handshake.NewCredentials(nil), home: t.TempDir(), mintable: true, ended: make(chan error, 1)}
	w.client, w.a, w.b = w.n.NewHost("client"), w.n.NewHost("a"), w.n.NewHost("b")
	p := netsim.LinkParams{Delay: 15 * time.Millisecond}
	w.n.Connect(w.client, w.a, p)
	w.n.Connect(w.a, w.client, p)
	w.n.Connect(w.a, w.b, p)
	w.n.Connect(w.b, w.a, p)
	w.ctx, w.cancel = context.WithCancel(context.Background())

	w.aBind, w.aHostKey = testBind(t)
	var err error
	_, bPriv, _ := ed25519.GenerateKey(rand.Reader)
	if w.bHost, err = ssh.NewSignerFromKey(bPriv); err != nil {
		t.Fatal(err)
	}
	w.user = o.user
	if w.user == nil {
		w.user = newUserKey(t)
	}
	w.writeConfig()

	aSock, err := w.a.Listen(handupA)
	if err != nil {
		t.Fatal(err)
	}
	la := transport.ListenOffering(aSock, w.credsA, []handshake.ChannelType{
		handshake.ChannelTerminal, handshake.ChannelAgent,
		handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelHandup,
	}, nil)
	w.wg.Go(func() { w.serveA(la) })
	bSock, err := w.b.Listen(handupB)
	if err != nil {
		t.Fatal(err)
	}
	lb := transport.Listen(bSock, w.credsB, nil)
	w.wg.Go(func() { w.serveB(lb) })

	w.term = newStackTerm()
	log := slog.New(slog.DiscardHandler)
	w.stack = newStack(w.term, log)
	key, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := handshake.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	cred, err := w.credsA.Mint(sid, key.PublicKey(), "")
	if err != nil {
		t.Fatal(err)
	}
	pc, err := w.client.Listen(netip.AddrPortFrom(handupClientIP, 40000))
	if err != nil {
		t.Fatal(err)
	}
	w.session = &Session{Conn: pc, Server: handupA, Credential: cred, Key: key, Log: log, Name: "a", Destination: "a", Remote: "a"}
	if !o.noAgent {
		dial := func(context.Context) (net.Conn, error) { return nil, errors.New("no agent") }
		if o.agent != nil {
			dial = o.agent.dial
		}
		w.session.Agent = &agent.Forwarder{Dial: dial, Bind: w.aBind, Log: log}
		if o.local {
			w.session.Agent = &agent.Forwarder{Dial: dial, Unbound: true, Log: log}
		}
	}
	dest := "a"
	if o.local {
		dest = bootstrap.LocalDestination
	}
	opts := Options{
		SSH: bootstrap.SSH{
			Destination: dest,
			Server:      "/opt/mosey",
			Protocol:    probeProtocol,
			Transport:   sshclient.Transport{Env: w.env()},
		},
		Terminal: w.term,
		Log:      log,
		Stderr:   io.Discard,
		Upload:   UploadNo,
	}
	if o.window != nil {
		w.session.Painter, opts.Painter = o.window, o.window
	}
	w.session.handUps = newHandUps(w.stack, opts, screen.Colors{}, w.session.Capabilities)
	w.session.handUps.connect = o.connect
	if o.reconnect {
		w.session.Reconnect = w.reattach
	}
	go func() { w.ended <- w.stack.run(w.ctx, sessionOnStack{w.session}) }()
	t.Cleanup(func() {
		w.term.close()
		w.cancel()
		<-w.ended
		la.Close()
		lb.Close()
		w.n.Close()
		w.wg.Wait()
	})
	w.waitFor("the session on A", func() bool { return w.mux() != nil })
	return w
}

// reattach is R3's bootstrap for the session to A: a new socket on the
// client, and a new credential for A's listener, as A's launcher would
// mint one.
func (w *handupWorld) reattach(ctx context.Context, _ [8]byte) (*Reattach, error) {
	key, err := handshake.NewOneShotKey()
	if err != nil {
		return nil, err
	}
	sid, err := handshake.NewSessionID()
	if err != nil {
		return nil, err
	}
	cred, err := w.credsA.Mint(sid, key.PublicKey(), "")
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.port++
	port := 40000 + w.port
	w.mu.Unlock()
	pc, err := w.client.Listen(netip.AddrPortFrom(handupClientIP, port))
	if err != nil {
		return nil, err
	}
	return &Reattach{Conn: pc, Server: handupA, Credential: cred, Key: key, Agent: w.session.Agent}, nil
}

// env is the client's ssh environment: its own config in its home, never
// the user's (AGENTS.md).
func (w *handupWorld) env() sshconfig.Env {
	return sshconfig.Env{Home: w.home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}
}

// writeConfig writes the client's ~/.ssh/config: b, whose host key
// known_hosts lists, and unknown and stranger, which it does not.
func (w *handupWorld) writeConfig() {
	w.t.Helper()
	dir := filepath.Join(w.home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(w.user.Public())
	if err != nil {
		w.t.Fatal(err)
	}
	id := filepath.Join(dir, "id.pub")
	known := filepath.Join(dir, "known_hosts")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	write(id, string(ssh.MarshalAuthorizedKey(pub)))
	write(known, "b.internal "+string(ssh.MarshalAuthorizedKey(w.bHost.PublicKey())))
	var cfg bytes.Buffer
	for _, h := range []string{"b", "unknown", "stranger", "nobody"} {
		fmt.Fprintf(&cfg, "Host %s\n  HostName %s.internal\n  User me\n  IdentityFile %s\n  IdentitiesOnly yes\n  UserKnownHostsFile %s\n  GlobalKnownHostsFile /dev/null\n", h, h, id, known)
	}
	write(filepath.Join(dir, "config"), cfg.String())
}

// serveA is A: SSP with an empty screen on each connection, the forward
// role's streams, and a mux on which the test asks for hand-ups.
func (w *handupWorld) serveA(l *transport.Listener) {
	for {
		c, err := l.Accept(w.ctx)
		if err != nil {
			return
		}
		ep := ssp.NewEndpoint(c, ssp.Config{Role: ssp.Server, MaxPayload: c.MaxPayload(), FrameOverhead: transport.FrameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes},
			screen.NewGrid(100, 30), userinput.NewStream())
		sv := &jump.Server{Datagrams: c, Dial: w.forward}
		m := channel.NewMux(c, channel.Config{Role: channel.Server, Accept: sv.Accept})
		w.mu.Lock()
		w.aMux = m
		w.mu.Unlock()
		w.wg.Go(func() { ep.Run(w.ctx) })
		w.wg.Go(func() { sv.Run(w.ctx) })
		w.wg.Go(func() { m.Run(w.ctx) })
	}
}

// serveB is B's mosey: SSP with an empty screen on each connection.
func (w *handupWorld) serveB(l *transport.Listener) {
	for {
		c, err := l.Accept(w.ctx)
		if err != nil {
			return
		}
		ep := ssp.NewEndpoint(c, ssp.Config{Role: ssp.Server, MaxPayload: c.MaxPayload(), FrameOverhead: transport.FrameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes},
			screen.NewGrid(100, 30), userinput.NewStream())
		w.mu.Lock()
		w.bConns = append(w.bConns, c)
		w.mu.Unlock()
		w.wg.Go(func() { ep.Run(w.ctx) })
	}
}

// forward is A's forward role: b.internal is B, and every other name is
// one A cannot find. direct-tcp reaches B's SSH server; direct-udp a
// socket on A connected to B.
func (w *handupWorld) forward(ctx context.Context, r channel.Request) (jump.Dialed, error) {
	w.mu.Lock()
	w.opened = append(w.opened, r)
	w.mu.Unlock()
	if r.Host != "b.internal" && r.Host != handupBIP.String() {
		return jump.Dialed{}, &channel.ResetError{Reason: channel.ReasonNoHost}
	}
	if r.Type == channel.TypeDirectTCP {
		ours, theirs := net.Pipe()
		w.wg.Go(func() { w.serveBSSH(theirs) })
		return jump.Dialed{Conn: ours, Reached: handupBIP}, nil
	}
	sock, err := w.a.Listen(netip.AddrPortFrom(netip.MustParseAddr("198.51.100.1"), 50001+uint16(len(w.opened))))
	if err != nil {
		return jump.Dialed{}, err
	}
	return jump.Dialed{Conn: &connectedUDP{c: sock, to: netip.AddrPortFrom(handupBIP, r.Port)}, Reached: handupBIP}, nil
}

// connectedUDP is a netsim socket used as a connected UDP socket.
type connectedUDP struct {
	c  *netsim.Conn
	to netip.AddrPort
}

func (k *connectedUDP) Read(p []byte) (int, error) {
	for {
		n, from, err := k.c.ReadFromAddrPort(p)
		if err != nil || from == k.to {
			return n, err
		}
	}
}
func (k *connectedUDP) Write(p []byte) (int, error) { return k.c.WriteToAddrPort(p, k.to) }
func (k *connectedUDP) Close() error                { return k.c.Close() }

// serveBSSH is B's SSH server on one connection: it takes the user's key,
// and its exec is B's launcher, which reads the client line and writes a
// credential line for the client's one-shot key.
func (w *handupWorld) serveBSSH(conn net.Conn) {
	defer conn.Close()
	userPub, _ := ssh.NewPublicKey(w.user.Public())
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(key.Marshal(), userPub.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("not authorized")
	}}
	cfg.AddHostKey(w.bHost)
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go w.launch(ch, creqs)
	}
}

// launch is B's launcher on one session channel.
func (w *handupWorld) launch(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for r := range reqs {
		if r.Type != "exec" {
			r.Reply(false, nil)
			continue
		}
		var p struct{ Command string }
		ssh.Unmarshal(r.Payload, &p)
		r.Reply(true, nil)
		w.mu.Lock()
		w.bRuns = append(w.bRuns, p.Command)
		mintable := w.mintable
		w.mu.Unlock()
		in, _ := io.ReadAll(io.LimitReader(ch, bootstrap.MaxClientLine))
		line, err := bootstrap.ParseClientLine(in)
		status := 0
		if err == nil {
			creds := w.credsB
			if !mintable {
				// A credential that B's listener does not know: B's
				// mosey never answers.
				creds = handshake.NewCredentials(nil)
			}
			sid, _ := handshake.NewSessionID()
			w.mu.Lock()
			w.bSID = sid
			w.mu.Unlock()
			cred, err := creds.Mint(sid, line.Public, "")
			if err == nil {
				ch.Write(bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{
					Port: handupB.Port(), CredentialID: cred.ID, SessionID: cred.SessionID,
					PSK: cred.PSK, Public: cred.ServerPublic, Name: "work",
				}))
			} else {
				status = 1
			}
		} else {
			status = 1
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
		return
	}
}

func (w *handupWorld) mux() *channel.Mux {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.aMux
}

// tick lets 100 ms of virtual time pass, and waits until the world is
// still again.
func (w *handupWorld) tick() {
	time.Sleep(100 * time.Millisecond)
	synctest.Wait()
}

// ticks is how many ticks make the longest wait: a minute.
func (w *handupWorld) ticks() int { return 600 }

// waitFor waits until cond holds.
func (w *handupWorld) waitFor(what string, cond func() bool) {
	w.t.Helper()
	for range w.ticks() {
		if cond() {
			return
		}
		w.tick()
	}
	w.t.Fatalf("%s never happened", what)
}

// depth is how many sessions the stack holds.
func (w *handupWorld) depth() int {
	w.stack.mu.Lock()
	defer w.stack.mu.Unlock()
	return len(w.stack.views)
}

// asked is one hand-up that A asked for: its stream, and the client's
// answer.
type asked struct {
	st     *channel.Stream
	answer handup.Message
	err    error
}

// ask opens a handup stream on m, as proto does (jump.md §12.2 step 4),
// sends a REQUEST for req from the user, and waits for the ANSWER.
func (w *handupWorld) askOn(m *channel.Mux, req handup.Request) asked {
	w.t.Helper()
	st, _ := w.request(m, req)
	return w.answer(st)
}

// request opens a handup stream on m and sends a REQUEST for req from the
// user, with a new id, which it returns.
func (w *handupWorld) request(m *channel.Mux, req handup.Request) (*channel.Stream, handup.ID) {
	w.t.Helper()
	id, err := handup.NewID()
	if err != nil {
		w.t.Fatal(err)
	}
	msg, err := handup.RequestMessage(id, handup.Asked{Request: req, Origin: handup.OriginUser})
	if err != nil {
		w.t.Fatal(err)
	}
	return w.send(m, msg), id
}

// send opens a handup stream on m and sends msg on it.
func (w *handupWorld) send(m *channel.Mux, msg handup.Message) *channel.Stream {
	w.t.Helper()
	st, err := m.Open(w.ctx, channel.Request{Type: uint8(handshake.ChannelHandup)})
	if err != nil {
		w.t.Fatalf("opening a handup stream: %v", err)
	}
	if err := handup.WriteMessage(st, msg); err != nil {
		w.t.Fatalf("sending %v: %v", msg.Type, err)
	}
	return st
}

// answer waits for the client's next message on st.
func (w *handupWorld) answer(st *channel.Stream) asked {
	w.t.Helper()
	got := make(chan asked, 1)
	go func() {
		m, err := handup.ReadMessage(st)
		got <- asked{st: st, answer: m, err: err}
	}()
	for range w.ticks() {
		select {
		case a := <-got:
			return a
		default:
		}
		w.tick()
	}
	w.t.Fatal("no answer to a hand-up")
	return asked{}
}

func (w *handupWorld) ask(dest string) asked {
	w.t.Helper()
	return w.askOn(w.mux(), handup.Request{Destination: dest})
}

// nests checks that a is an ANSWER of nest with reason.
func (a asked) nests(t *testing.T, reason handup.Reason) {
	t.Helper()
	if a.err != nil || a.answer.Type != handup.MsgAnswer || a.answer.State != handup.AnswerNest || a.answer.Reason != reason {
		t.Errorf("the answer is %+v, %v; want nest, %s", a.answer, a.err, reason.Name())
	}
}

// started checks that a is an ANSWER of started.
func (a asked) started(t *testing.T) {
	t.Helper()
	if a.err != nil || a.answer.Type != handup.MsgAnswer || a.answer.State != handup.AnswerStarted {
		t.Fatalf("the answer is %+v, %v; want started", a.answer, a.err)
	}
}

// exit waits for the EXIT on a's stream, then the client's FIN.
func (w *handupWorld) exit(a asked) (uint8, error) {
	w.t.Helper()
	type res struct {
		m   handup.Message
		err error
	}
	got := make(chan res, 1)
	go func() {
		m, err := handup.ReadMessage(a.st)
		if err == nil {
			if _, ferr := handup.ReadMessage(a.st); ferr != io.EOF {
				err = fmt.Errorf("after the EXIT: %v", ferr)
			}
		}
		got <- res{m, err}
	}()
	for range w.ticks() {
		select {
		case r := <-got:
			if r.err != nil {
				return 0, r.err
			}
			if r.m.Type != handup.MsgExit {
				return 0, fmt.Errorf("a %v, not an EXIT", r.m.Type)
			}
			return r.m.Status, nil
		default:
		}
		w.tick()
	}
	return 0, errors.New("no EXIT")
}

// endB ends B's session on its server, as its shell's exit does.
func (w *handupWorld) endB() {
	w.t.Helper()
	var conns []*transport.Conn
	w.waitFor("a connection to B", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		conns = slices.Clone(w.bConns)
		return len(conns) > 0
	})
	conns[len(conns)-1].End(transport.EndShellExited)
}

// forwardedTo is the destinations of every direct-tcp that A was asked
// for.
func (w *handupWorld) forwardedTo() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, r := range w.opened {
		if r.Type == channel.TypeDirectTCP {
			out = append(out, r.Host)
		}
	}
	return out
}

// A hand-up from the top session pushes B: the client answers started
// once it has connected to B through A, B's session is on top of A's,
// and when B ends the client sends B's status and A comes back (jump.md
// §10, §14.1 step 8, §14.3).
func TestAHandupPushesBAndPopsBackToA(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		{
			a := w.ask("b")
			a.started(t)
			if d := w.depth(); d != 2 {
				t.Fatalf("the stack holds %d sessions, want A and B", d)
			}
			if got := w.forwardedTo(); !slices.Equal(got, []string{"b.internal"}) {
				t.Errorf("A forwarded to %q", got)
			}
			w.endB()
			if st, err := w.exit(a); err != nil || st != 0 {
				t.Errorf("B's status: %d, %v", st, err)
			}
			w.waitFor("A back on top", func() bool { return w.depth() == 1 })
			if !w.stack.isTop(w.session.view) {
				t.Error("A is not the top again")
			}
		}
	})
}

// In a window, B draws on a layer of its own, which the window shows
// while B is the top, with the chain a › b in its bar: the client made
// both hops. When B ends, A's layer shows again (jump.md §14.3, §7.6).
func TestAHandupInAWindowShowsBsLayerThroughAAndThenAAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		win := &fakeWindow{}
		aLayer := &fakeLayer{w: win, name: "A"}
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, window: aLayer})
		a := w.ask("b")
		a.started(t)
		w.waitFor("B's layer shown", func() bool { name, _ := win.showing(); return name == "L1" })
		win.mu.Lock()
		b := win.shown
		remote, jump, chain := b.remote, b.jump, b.chain
		win.mu.Unlock()
		if remote != "b" || jump != "a" {
			t.Errorf("B's layer is marked %q through %q, want b through a", remote, jump)
		}
		// A new window goes through the same chain (§14.4): A's host as
		// typed with the user and port the client resolved for it, and
		// B as the request named it.
		if want := (Jump{Mark: "a", Hop: sshconfig.Hop{User: "me", Host: "a", Port: 22}, Destination: "b"}); !reflect.DeepEqual(chain, want) {
			t.Errorf("B's chain is %+v, want %+v", chain, want)
		}
		win.mu.Lock()
		remote, jump = aLayer.remote, aLayer.jump
		win.mu.Unlock()
		if remote != "a" || jump != "" {
			t.Errorf("A's layer is marked %q through %q, want a with no jump host", remote, jump)
		}
		w.endB()
		if st, err := w.exit(a); err != nil || st != 0 {
			t.Errorf("B's status: %d, %v", st, err)
		}
		w.waitFor("A's layer shown again", func() bool { name, _ := win.showing(); return name == "A" })
		if _, shows := win.showing(); !slices.Equal(shows, []string{"A", "L1", "A"}) {
			t.Errorf("the window showed %q, want A, B, A", shows)
		}
		// Each layer had its marks when it showed, so no frame drew B's
		// bar as a local session with no chain [G20 (4)].
		win.mu.Lock()
		marked := slices.Clone(win.marked)
		win.mu.Unlock()
		if want := []string{"a through ", "b through a", "a through "}; !slices.Equal(marked, want) {
			t.Errorf("the window showed the layers marked %q, want %q", marked, want)
		}
	})
}

// takeOverB connects a second client to B's session from another host, so
// B's server revokes the client's connection (D26).
func (w *handupWorld) takeOverB() {
	w.t.Helper()
	w.waitFor("a connection to B", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.bConns) > 0
	})
	other := w.n.NewHost("other")
	p := netsim.LinkParams{Delay: 15 * time.Millisecond}
	w.n.Connect(other, w.b, p)
	w.n.Connect(w.b, other, p)
	key, err := handshake.NewOneShotKey()
	if err != nil {
		w.t.Fatal(err)
	}
	w.mu.Lock()
	sid := w.bSID
	w.mu.Unlock()
	cred, err := w.credsB.Mint(sid, key.PublicKey(), "")
	if err != nil {
		w.t.Fatal(err)
	}
	pc, err := other.Listen(netip.MustParseAddrPort("203.0.113.9:40000"))
	if err != nil {
		w.t.Fatal(err)
	}
	c, err := transport.DialWith(w.ctx, pc, handupB, cred, key, transport.Offer{Channels: []handshake.ChannelType{handshake.ChannelTerminal}}, nil)
	if err != nil {
		w.t.Fatalf("taking B over: %v", err)
	}
	w.t.Cleanup(func() { c.Close() })
}

// The command on A exits with the status that the client would exit with
// for B alone (jump.md §12.1, §14.3, bootstrap.md §10): 0 when B's shell
// ends, 3 when another client takes B over.
func TestTheCommandOnAExitsWithBsStatus(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(w *handupWorld)
		want uint8
	}{
		{"B ends", (*handupWorld).endB, StatusOK},
		{"B is taken over", (*handupWorld).takeOverB, StatusTakenOver},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ag := startFakeAgent(t)
				w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
				a := w.ask("b")
				a.started(t)
				c.end(w)
				if st, err := w.exit(a); err != nil || st != c.want {
					t.Errorf("the command on A got %d, %v; want %d", st, err, c.want)
				}
				w.waitFor("A back on top", func() bool { return w.depth() == 1 })
			})
		})
	}
}

// Only the top session can hand up (jump.md §14.1 step 2): once B is on
// top, a request from A, below it, nests, not-top, and A forwards nothing
// more.
func TestOnlyTheTopSessionCanHandUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		w.ask("b").started(t)
		before := len(w.forwardedTo())
		w.ask("b").nests(t, handup.ReasonNotTopCode)
		if d := w.depth(); d != 2 {
			t.Errorf("the stack holds %d sessions", d)
		}
		if got := w.forwardedTo(); len(got) != before {
			t.Errorf("A forwarded to %q", got)
		}
	})
}

// The login to B sends the agent A's pinned bind, for forwarding, then
// B's, not for forwarding, and then signs: the chain of `ssh -A A`, then
// `ssh B` on A (jump.md §14.2).
func TestAHandupLoginBindsAAsForwardingThenB(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		w.ask("b").started(t)
		want := []string{
			"bind forwarding=true " + ssh.FingerprintSHA256(w.aHostKey),
			"bind forwarding=false " + ssh.FingerprintSHA256(w.bHost.PublicKey()),
			"sign",
		}
		if got := ag.seen(); !slices.Equal(got, want) {
			t.Errorf("the agent saw %q, want %q", got, want)
		}
	})
}

// An agent that refuses the forwarded sign, by its own rules, makes the
// hand-up nest, connect-failed (jump.md §14.1 step 7, §14.2): B runs
// nothing, and A stays the top.
func TestAnAgentRefusalNestsWithConnectFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		ag.refuseSigns()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		w.ask("b").nests(t, handup.ReasonConnectFailedCode)
		w.mu.Lock()
		runs := slices.Clone(w.bRuns)
		w.mu.Unlock()
		if len(runs) != 0 {
			t.Errorf("B ran %q", runs)
		}
		if d := w.depth(); d != 1 {
			t.Errorf("the stack holds %d sessions", d)
		}
		if got := ag.seen(); !slices.Contains(got, "sign") {
			t.Errorf("the agent was not asked to sign: %q", got)
		}
	})
}

// A session to A that does not forward the agent cannot hand up (jump.md
// §14.1 step 4): A gets no power that `ssh -A` has not given it, and
// nothing is forwarded.
func TestAHandupWithoutAgentForwardingNests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newHandupWorld(t, handupOptions{noAgent: true})
		w.ask("b").nests(t, handup.ReasonNoAgentCode)
		if got := w.forwardedTo(); len(got) != 0 {
			t.Errorf("A forwarded to %q", got)
		}
	})
}

// A session on this machine skips the agent check (jump.md §14.1 step
// 4) and connects to B as `mosey B` typed here would: B's own config
// applies, with no -J to A [D: Dan, 2026-12-28]. With an agent and
// without one, the check passes, and only the connect can fail.
func TestALocalSessionHandsUpWithoutAForwardedAgent(t *testing.T) {
	for _, noAgent := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var got []Options
			connect := func(_ context.Context, _ *handupLink, b Options) (stackSession, error) {
				got = append(got, b)
				return nil, errors.New("no B in this test")
			}
			w := newHandupWorld(t, handupOptions{local: true, noAgent: noAgent, connect: connect})
			w.ask("b").nests(t, handup.ReasonConnectFailedCode)
			if len(got) != 1 {
				t.Fatalf("noAgent %v: the connect ran %d times", noAgent, len(got))
			}
			if b := got[0].SSH; b.Destination != "b" || b.Options.Jump || b.Local() {
				t.Errorf("noAgent %v: B is %q, jump %v, local %v", noAgent, b.Destination, b.Options.Jump, b.Local())
			}
			if f := w.forwardedTo(); len(f) != 0 {
				t.Errorf("A forwarded to %q", f)
			}
		})
	}
}

// From a session on this machine, an unknown host key still nests at
// once: the nested mosey asks in the terminal, as it does today
// (jump.md §14.1 step 6).
func TestALocalSessionStillNestsForAnUnknownHostKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newHandupWorld(t, handupOptions{local: true})
		w.ask("unknown").nests(t, handup.ReasonUnknownHostKeyCode)
	})
}

// A destination whose host key the client does not know nests at once,
// unknown-host-key [G21 (7)]: nothing is asked, nothing goes to A, and
// the agent is not used (jump.md §14.1 step 6).
func TestAnUnknownHostKeyNestsWithoutAQuestion(t *testing.T) {
	ag := startFakeAgent(t)
	synctest.Test(t, func(t *testing.T) {
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		w.ask("unknown").nests(t, handup.ReasonUnknownHostKeyCode)
		if got := w.forwardedTo(); len(got) != 0 {
			t.Errorf("A forwarded to %q", got)
		}
		if got := ag.seen(); len(got) != 0 {
			t.Errorf("the agent saw %q", got)
		}
		if d := w.depth(); d != 1 {
			t.Errorf("the stack holds %d sessions", d)
		}
	})
}

// After MaxQuietAnswers answers other than started in QuietWindow, every
// request nests, busy, with no check and no connect, a known host's
// included; a busy answer does not count; and once the minute ends the
// checks answer again (jump.md §14.1 step 1).
func TestRepeatedHandupsAreThrottledWithoutQuestions(t *testing.T) {
	ag := startFakeAgent(t)
	synctest.Test(t, func(t *testing.T) {
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key})
		for _, h := range []string{"unknown", "stranger", "nobody"} {
			w.ask(h).nests(t, handup.ReasonUnknownHostKeyCode)
		}
		for range 3 {
			w.ask("b").nests(t, handup.ReasonBusyCode)
		}
		if got := w.forwardedTo(); len(got) != 0 {
			t.Errorf("A forwarded to %q", got)
		}
		if got := ag.seen(); len(got) != 0 {
			t.Errorf("the agent saw %q", got)
		}
		time.Sleep(QuietWindow)
		w.ask("unknown").nests(t, handup.ReasonUnknownHostKeyCode)
		w.ask("stranger").nests(t, handup.ReasonUnknownHostKeyCode)
		w.ask("nobody").nests(t, handup.ReasonUnknownHostKeyCode)
		w.ask("unknown").nests(t, handup.ReasonBusyCode)
	})
}

// heldConnect is a connect to B (jump.md §14.1 step 7) that the test
// holds: each call waits until the test lets it go, or its ctx ends, and
// the session it gives is a fake.
type heldConnect struct {
	calls chan *connectCall
}

// connectCall is one held connect.
type connectCall struct {
	ctx context.Context
	// result lets the connect go: nil pushes b, an error fails it.
	result chan error
	b      *fakeStacked
}

func newHeldConnect() *heldConnect { return &heldConnect{calls: make(chan *connectCall, 16)} }

func (c *heldConnect) connect(ctx context.Context, _ *handupLink, _ Options) (stackSession, error) {
	call := &connectCall{ctx: ctx, result: make(chan error, 1), b: newFakeStacked("B")}
	c.calls <- call
	select {
	case err := <-call.result:
		if err != nil {
			return nil, err
		}
		return call.b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// next waits for the next connect to start.
func (c *heldConnect) next(w *handupWorld) *connectCall {
	w.t.Helper()
	for range w.ticks() {
		select {
		case call := <-c.calls:
			return call
		default:
		}
		w.tick()
	}
	w.t.Fatal("no connect started")
	return nil
}

// none checks that no other connect has started.
func (c *heldConnect) none(t *testing.T) {
	t.Helper()
	select {
	case <-c.calls:
		t.Error("a connect started that should not have")
	default:
	}
}

// Requests that arrive together cannot all pass the rate (jump.md §14.1
// step 1): each holds its place in the count until its answer goes, so
// only MaxQuietAnswers of them reach a check or a connect, and the rest
// nest, busy, at once.
func TestRequestsThatArriveTogetherCountForTheRateBeforeTheyAreAnswered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		hc := newHeldConnect()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, connect: hc.connect})
		m := w.mux()
		var sts []*channel.Stream
		for range 2 * MaxQuietAnswers {
			st, _ := w.request(m, handup.Request{Destination: "b"})
			sts = append(sts, st)
		}
		var calls []*connectCall
		for range MaxQuietAnswers {
			calls = append(calls, hc.next(w))
		}
		w.tick()
		hc.none(t)
		for _, c := range calls {
			c.result <- errors.New("the agent refused")
		}
		reasons := map[handup.Reason]int{}
		for _, st := range sts {
			a := w.answer(st)
			if a.err != nil || a.answer.State != handup.AnswerNest {
				t.Fatalf("an answer: %+v, %v", a.answer, a.err)
			}
			reasons[a.answer.Reason]++
		}
		if reasons[handup.ReasonBusyCode] != MaxQuietAnswers || reasons[handup.ReasonConnectFailedCode] != MaxQuietAnswers {
			t.Errorf("the answers were %v, want %d busy and %d connect-failed", reasons, MaxQuietAnswers, MaxQuietAnswers)
		}
	})
}

// Two requests from A that connect at the same time do not both go on top
// (jump.md §14.1 step 2, G20 (1)): the first B is pushed, and the other,
// which A is no longer the top for, nests, not-top.
func TestTwoRequestsAtOnceDoNotBothGoOnTop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		hc := newHeldConnect()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, connect: hc.connect})
		m := w.mux()
		s1, _ := w.request(m, handup.Request{Destination: "b"})
		s2, _ := w.request(m, handup.Request{Destination: "b"})
		c1, c2 := hc.next(w), hc.next(w)
		c1.result <- nil
		c2.result <- nil
		got := []handup.Message{w.answer(s1).answer, w.answer(s2).answer}
		started, notTop := 0, 0
		for _, a := range got {
			switch {
			case a.State == handup.AnswerStarted:
				started++
			case a.State == handup.AnswerNest && a.Reason == handup.ReasonNotTopCode:
				notTop++
			}
		}
		if started != 1 || notTop != 1 {
			t.Errorf("the answers were %+v, want one started and one not-top", got)
		}
		if d := w.depth(); d != 2 {
			t.Errorf("the stack holds %d sessions, want A and one B", d)
		}
	})
}

// A request from A whose connect is still in progress when another B goes
// on top of A nests, not-top, when its connect ends (jump.md §14.1 step
// 2): the stack checks the top again when it pushes.
func TestARequestStillConnectingWhenAnotherBIsPushedNests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		hc := newHeldConnect()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, connect: hc.connect})
		m := w.mux()
		slow, _ := w.request(m, handup.Request{Destination: "b"})
		first := hc.next(w)
		fast, _ := w.request(m, handup.Request{Destination: "b"})
		hc.next(w).result <- nil
		w.answer(fast).started(t)
		first.result <- nil
		w.answer(slow).nests(t, handup.ReasonNotTopCode)
		if d := w.depth(); d != 2 {
			t.Errorf("the stack holds %d sessions, want A and one B", d)
		}
	})
}

// The command on A going, which proto shows by a RESET of the stream
// while the connection stays, ends a connect still in progress (jump.md
// §12.3).
func TestTheCommandGoingEndsTheConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		hc := newHeldConnect()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, connect: hc.connect})
		st, _ := w.request(w.mux(), handup.Request{Destination: "b"})
		call := hc.next(w)
		st.Reset(channel.ReasonAborted)
		w.tick()
		if call.ctx.Err() == nil {
			t.Error("the connect goes on after the command went")
		}
		if d := w.depth(); d != 1 {
			t.Errorf("the stack holds %d sessions", d)
		}
	})
}

// A connection to A that goes while the connect to B is in progress does
// not end the connect (jump.md §12.3): proto keeps the hand-up, and sends
// REJOIN on the next connection, which R3 gives. The REJOIN takes the
// hand-up's place, so the command gets held, which proto tells it as
// started, then B's EXIT.
func TestALostLinkDuringTheConnectStillHandsUpAfterARejoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := startFakeAgent(t)
		hc := newHeldConnect()
		w := newHandupWorld(t, handupOptions{agent: ag, user: ag.key, connect: hc.connect, reconnect: true})
		first := w.mux()
		_, id := w.request(first, handup.Request{Destination: "b"})
		call := hc.next(w)
		now := time.Since(w.n.Start())
		out := netsim.LinkParams{Delay: 15 * time.Millisecond, Outages: []netsim.Window{{Start: now, End: now + ReconnectAfter + 5*time.Second}}}
		w.n.Link(w.client, w.a).SetParams(out)
		w.n.Link(w.a, w.client).SetParams(out)
		w.waitFor("a new connection to A", func() bool { return w.mux() != first })
		if call.ctx.Err() != nil {
			t.Fatal("the lost connection ended the connect")
		}
		again := w.send(w.mux(), handup.Message{Type: handup.MsgRejoin, ID: id})
		w.tick()
		call.result <- nil
		a := w.answer(again)
		if a.err != nil || a.answer.Type != handup.MsgAnswer || a.answer.State != handup.AnswerHeld {
			t.Fatalf("the rejoin got %+v, %v; want held", a.answer, a.err)
		}
		if d := w.depth(); d != 2 {
			t.Errorf("the stack holds %d sessions, want A and B", d)
		}
		call.b.ends(nil)
		if st, err := w.exit(a); err != nil || st != 0 {
			t.Errorf("B's status: %d, %v", st, err)
		}
	})
}
