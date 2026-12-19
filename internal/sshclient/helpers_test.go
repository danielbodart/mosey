package sshclient

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// relayEnv makes the test binary a ProxyCommand: it copies its stdin and
// stdout to and from the TCP address in the variable, so no test needs
// nc (ssh.md §9).
const relayEnv = "MOSEY_SSHCLIENT_RELAY"

func TestMain(m *testing.M) {
	if addr := os.Getenv(relayEnv); addr != "" {
		os.Exit(relay(addr))
	}
	os.Exit(m.Run())
}

// relay is the ProxyCommand. Its stderr line says that it ran, and with
// what SSH_ASKPASS_REQUIRE, so a test sees both reach the Cmd's stderr.
func relay(addr string) int {
	fmt.Fprintf(os.Stderr, "relay: waking %s askpass=%s\n", addr, os.Getenv("SSH_ASKPASS_REQUIRE"))
	c, err := net.Dial("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	go func() {
		io.Copy(c, os.Stdin)
		c.(*net.TCPConn).CloseWrite()
	}()
	io.Copy(os.Stdout, c)
	return 0
}

// newCompositeKey is a fresh ssh-mldsa44-ed25519 key: its signer and its
// private key [draft-ietf-sshm-composite-sigs].
func newCompositeKey(t testing.TB) (ssh.Signer, *ssh.CompositePrivateKey) {
	t.Helper()
	priv, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s, priv
}

// newKey is a fresh Ed25519 key: its signer and its private key.
func newKey(t testing.TB) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s, priv
}

func writeFile(t testing.TB, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func authorizedLine(k ssh.PublicKey) string { return string(ssh.MarshalAuthorizedKey(k)) }

// privateKeyFile writes key as an OpenSSH private key file, encrypted
// when passphrase is not empty.
func privateKeyFile(t *testing.T, dir, name string, key crypto.PrivateKey, passphrase string) string {
	t.Helper()
	var b *pem.Block
	var err error
	if passphrase == "" {
		b, err = ssh.MarshalPrivateKey(key, "test")
	} else {
		b, err = ssh.MarshalPrivateKeyWithPassphrase(key, "test", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, dir, name, string(pem.EncodeToMemory(b)))
}

// serverHandler runs one exec request. It returns the exit status, or a
// signal name to end with exit-signal instead, or neither (no status).
type serverHandler func(cmd string, ch ssh.Channel) (status int, signal string, send bool)

// testServer is an x/crypto SSH server in the test process: the far side
// for the in-process tests (ssh.md §9).
type testServer struct {
	hostKeys   []ssh.Signer
	authorized []ssh.PublicKey
	handler    serverHandler
	// allowAgent answers auth-agent-req@openssh.com with success, then
	// tries to open an agent channel, as sshd does when a program on the
	// far side connects to the forwarded agent (ssh.md §6.4).
	allowAgent bool

	mu        sync.Mutex
	agentOpen error // what opening the agent channel gave
	sessionID []byte
	requests  []string // every session request type, in order
	dials     int
	hostAlgo  string // the host key algorithm the key exchange chose
	algos     ssh.NegotiatedAlgorithms
	// kex, when set, are the server's key exchange methods in place of
	// the x/crypto defaults.
	kex []string
	// onKey, when set, sees each key the client offers, as the server
	// is asked about it.
	onKey func(ssh.PublicKey)
}

func echoHandler(status int) serverHandler {
	return func(cmd string, ch ssh.Channel) (int, string, bool) {
		fmt.Fprintf(ch, "ran %s\n", cmd)
		fmt.Fprintf(ch.Stderr(), "on stderr\n")
		io.Copy(ch, ch)
		return status, "", true
	}
}

func (s *testServer) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func (s *testServer) serve(conn net.Conn) {
	defer conn.Close()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if s.onKey != nil {
				s.onKey(key)
			}
			for _, a := range s.authorized {
				if bytes.Equal(a.Marshal(), key.Marshal()) {
					return nil, nil
				}
			}
			return nil, errors.New("not authorized")
		},
	}
	for _, k := range s.hostKeys {
		cfg.AddHostKey(k)
	}
	cfg.KeyExchanges = s.kex
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	s.mu.Lock()
	s.sessionID = sc.SessionID()
	if a, ok := sc.Conn.(ssh.AlgorithmsConnMetadata); ok {
		s.hostAlgo = a.Algorithms().HostKey
		s.algos = a.Algorithms()
	}
	s.mu.Unlock()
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
		go s.session(sc, ch, creqs)
	}
}

func (s *testServer) session(sc *ssh.ServerConn, ch ssh.Channel, reqs <-chan *ssh.Request) {
	for r := range reqs {
		s.mu.Lock()
		s.requests = append(s.requests, r.Type)
		s.mu.Unlock()
		if r.Type == "auth-agent-req@openssh.com" && s.allowAgent {
			r.Reply(true, nil)
			// Before the next request, so the exec comes after it.
			_, _, err := sc.OpenChannel("auth-agent@openssh.com", nil)
			s.mu.Lock()
			s.agentOpen = err
			s.mu.Unlock()
			continue
		}
		if r.Type != "exec" {
			r.Reply(false, nil)
			continue
		}
		var p struct{ Command string }
		if ssh.Unmarshal(r.Payload, &p) != nil {
			r.Reply(false, nil)
			continue
		}
		r.Reply(true, nil)
		go func() {
			defer ch.Close()
			status, signal, send := s.handler(p.Command, ch)
			switch {
			case signal != "":
				ch.SendRequest("exit-signal", false, ssh.Marshal(struct {
					Signal     string
					CoreDumped bool
					Error      string
					Lang       string
				}{Signal: signal}))
			case send:
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
			}
		}()
	}
}

// agentOpened is the session identifier, and what opening the agent
// channel gave.
func (s *testServer) agentOpened() (sessionID []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID, s.agentOpen
}

// transport dials the test server on 127.0.0.1 in place of the host.
// Not a net.Pipe: both sides write their version line first, and a
// net.Pipe has no buffer for it.
func (s *testServer) transport(t *testing.T) Transport {
	addr := s.listen(t)
	return Transport{dial: func(ctx context.Context, _ string, _ time.Duration) (net.Conn, error) {
		s.mu.Lock()
		s.dials++
		s.mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
}

// listen serves the test server on 127.0.0.1, for a ProxyCommand.
func (s *testServer) listen(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return l.Addr().String()
}

// fixture is a test server with one host key and one user key, and a
// config that names them: what Resolve would give for host "box".
type fixture struct {
	dir     string
	server  *testServer
	hostKey ssh.Signer
	user    ssh.Signer
	userKey ed25519.PrivateKey
	known   string // the known_hosts file
	config  sshconfig.Resolved
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir()}
	f.hostKey, _ = newKey(t)
	f.user, f.userKey = newKey(t)
	f.server = &testServer{hostKeys: []ssh.Signer{f.hostKey}, authorized: []ssh.PublicKey{f.user.PublicKey()}, handler: echoHandler(0)}
	f.known = writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+authorizedLine(f.hostKey.PublicKey()))
	id := privateKeyFile(t, f.dir, "id", f.userKey, "")
	f.config = sshconfig.Resolved{
		Host:           "box",
		HostName:       "127.0.0.1",
		Port:           22,
		User:           "u",
		IdentityFiles:  []string{id},
		IdentitiesOnly: true,
		UserKnownHosts: []string{f.known},
	}
	return f
}

// result is one run's output and exit status.
type result struct {
	stdout, stderr string
	status         int
}

func run(t *testing.T, tr Transport, c sshconfig.Resolved, req bootstrap.ExecRequest, stdin string) result {
	t.Helper()
	cmd := tr.Exec(context.Background(), c, req)
	var out, errb syncBuffer
	cmd.SetStdio(strings.NewReader(stdin), &out, &errb)
	err := cmd.Run()
	return result{out.String(), errb.String(), bootstrap.ExitStatus(err)}
}

// syncBuffer is a bytes.Buffer that two goroutines may write.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// keyringAgent is a throwaway in-process agent holding keys: never the
// user's agent (AGENTS.md).
func keyringAgent(t *testing.T, keys ...crypto.PrivateKey) func() (net.Conn, error) {
	t.Helper()
	dial, _ := recordingAgent(t, keys...)
	return dial
}

// bindLog is the contents of each session-bind a recording agent was
// sent, in order.
type bindLog struct {
	mu    sync.Mutex
	binds [][]byte
}

func (l *bindLog) all() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]byte(nil), l.binds...)
}

// recordingAgent is keyringAgent, and it keeps the contents of each
// session-bind@openssh.com it is sent. It answers success, as OpenSSH's
// agent does.
func recordingAgent(t *testing.T, keys ...crypto.PrivateKey) (func() (net.Conn, error), *bindLog) {
	t.Helper()
	kr := sshagent.NewKeyring()
	for _, k := range keys {
		if err := kr.Add(sshagent.AddedKey{PrivateKey: k}); err != nil {
			t.Fatal(err)
		}
	}
	log := &bindLog{}
	ag := recorder{ExtendedAgent: kr.(sshagent.ExtendedAgent), log: log}
	return func() (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			sshagent.ServeAgent(ag, b)
			b.Close()
		}()
		return a, nil
	}, log
}

// recorder is a keyring that takes session-bind@openssh.com.
type recorder struct {
	sshagent.ExtendedAgent
	log *bindLog
}

func (r recorder) Extension(typ string, contents []byte) ([]byte, error) {
	if typ != agent.SessionBindExtension {
		return nil, sshagent.ErrExtensionUnsupported
	}
	r.log.mu.Lock()
	r.log.binds = append(r.log.binds, bytes.Clone(contents))
	r.log.mu.Unlock()
	return []byte{6}, nil // SSH_AGENT_SUCCESS
}
