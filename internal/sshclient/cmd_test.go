package sshclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// The exec request runs the remote command; stdin reaches it and ends
// with EOF, its stdout and stderr come back apart, and its exit status is
// Wait's ExitCode (ssh.md §4.4, §4.5).
func TestACommandRunsWithItsStdioAndItsExitStatusComesBack(t *testing.T) {
	f := newFixture(t)
	f.server.handler = echoHandler(7)
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "exec /bin/sh -c 'x'"}, "line one\n")
	if r.stdout != "ran exec /bin/sh -c 'x'\nline one\n" || r.stderr != "on stderr\n" || r.status != 7 {
		t.Fatalf("got %+v", r)
	}
}

func TestAZeroExitIsNoError(t *testing.T) {
	f := newFixture(t)
	cmd := f.server.transport(t).Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "true"})
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

// The session asks for no pty, no environment and no forwarding: the exec
// request is the only one (ssh.md §4.4).
func TestTheSessionSendsOnlyTheExecRequest(t *testing.T) {
	f := newFixture(t)
	run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if got := f.server.seen(); !slices.Equal(got, []string{"exec"}) {
		t.Fatalf("requests %v", got)
	}
}

// An unknown host is a hard failure with no prompt, before any packet is
// sent (plan §5, ssh.md §5.2, §5.3).
func TestAnUnknownHostFailsBeforeTheDial(t *testing.T) {
	f := newFixture(t)
	other, _ := newKey(t)
	writeFile(t, f.dir, "known_hosts", "elsewhere "+authorizedLine(other.PublicKey()))
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || r.stderr != "mosey: ssh: no known host key for box in "+f.known+"\n" {
		t.Fatalf("got %+v", r)
	}
	if f.server.dials != 0 {
		t.Fatalf("dialled %d times", f.server.dials)
	}
}

func TestNoKnownHostsFileAtAllIsAnUnknownHost(t *testing.T) {
	f := newFixture(t)
	f.config.UserKnownHosts = []string{f.dir + "/absent"}
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "no known host key for box: no known_hosts file exists") {
		t.Fatalf("got %+v", r)
	}
}

// StrictHostKeyChecking never relaxes the check (ssh.md §5.3).
func TestStrictHostKeyCheckingNoStillRefusesAnUnknownHost(t *testing.T) {
	f := newFixture(t)
	writeFile(t, f.dir, "known_hosts", "")
	f.config.StrictHostKeyChecking = "false"
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed {
		t.Fatalf("got %+v", r)
	}
}

// A host whose key is not the listed one fails, and the message says
// where the listed key is (ssh.md §5.3).
func TestAChangedHostKeyFails(t *testing.T) {
	f := newFixture(t)
	other, _ := newKey(t)
	writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+authorizedLine(other.PublicKey()))
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	want := "is not the one known_hosts lists in " + f.known + ":1"
	if r.status != StatusFailed || !strings.Contains(r.stderr, want) || len(f.server.seen()) != 0 {
		t.Fatalf("got %+v, requests %v", r, f.server.seen())
	}
}

func TestARevokedHostKeyFails(t *testing.T) {
	f := newFixture(t)
	line := authorizedLine(f.hostKey.PublicKey())
	writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+line+"@revoked * "+line)
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "no known host key for box") {
		// The revoked key gives no algorithm, so the host is unknown
		// before the dial.
		t.Fatalf("got %+v", r)
	}
}

// A server with an Ed25519 key and an ECDSA key, where known_hosts lists
// only the ECDSA key, connects: HostKeyAlgorithms asks for ECDSA (plan
// §5, ssh.md §5.2).
func TestAServerWithAnotherPreferredKeyTypeConnectsByTheKnownType(t *testing.T) {
	f := newFixture(t)
	ek, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	es, err := ssh.NewSignerFromKey(ek)
	if err != nil {
		t.Fatal(err)
	}
	f.server.hostKeys = []ssh.Signer{f.hostKey, es}
	writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+authorizedLine(es.PublicKey()))
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.hostAlgo != ssh.KeyAlgoECDSA256 {
		t.Fatalf("the host key algorithm was %q", f.server.hostAlgo)
	}
}

// A server with an Ed25519 key and an ssh-mldsa44-ed25519 key, both in
// known_hosts, signs with the post-quantum composite (ssh.md §5.2).
func TestAPostQuantumHostKeyIsPreferredWhenKnownHostsListsIt(t *testing.T) {
	f := newFixture(t)
	pq, _ := newCompositeKey(t)
	f.server.hostKeys = []ssh.Signer{f.hostKey, pq}
	writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+authorizedLine(f.hostKey.PublicKey())+"127.0.0.1 "+authorizedLine(pq.PublicKey()))
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.hostAlgo != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("the host key algorithm was %q", f.server.hostAlgo)
	}
}

// A host that known_hosts lists only with an RSA key fails before the
// dial, and the message says why (ssh.md §5.2).
func TestAHostKnownOnlyByAnRSAKeyIsRefused(t *testing.T) {
	f := newFixture(t)
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := ssh.NewSignerFromKey(rk)
	if err != nil {
		t.Fatal(err)
	}
	f.server.hostKeys = []ssh.Signer{rs}
	writeFile(t, f.dir, "known_hosts", "127.0.0.1 "+authorizedLine(rs.PublicKey()))
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	want := "mosey: ssh: no usable host key for box: known_hosts lists only ssh-rsa, which mosey's own SSH does not accept\n"
	if r.status != StatusFailed || r.stderr != want {
		t.Fatalf("got %+v", r)
	}
	if f.server.dials != 0 {
		t.Fatalf("dialled %d times", f.server.dials)
	}
}

// The connection uses the post-quantum key exchange and a 256-bit AEAD
// cipher, in each direction (ssh.md §4.2).
func TestTheConnectionIsPostQuantum(t *testing.T) {
	f := newFixture(t)
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	a := f.server.algos
	if a.KeyExchange != ssh.KeyExchangeMLKEM768X25519 || a.Read.Cipher != ssh.CipherAES256GCM || a.Write.Cipher != ssh.CipherAES256GCM {
		t.Fatalf("negotiated %+v", a)
	}
}

// A server with no post-quantum key exchange is refused, with no
// classical fallback, and the message names both lists (ssh.md §4.2).
func TestAServerWithNoPostQuantumKeyExchangeIsRefused(t *testing.T) {
	f := newFixture(t)
	f.server.kex = []string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP256}
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	want := "mosey: ssh: box port 22: no common algorithm for key exchange: the server offers curve25519-sha256,curve25519-sha256@libssh.org,ecdh-sha2-nistp256;"
	if r.status != StatusFailed || !strings.HasPrefix(r.stderr, want) || !strings.HasSuffix(r.stderr, "accepts only mlkem768x25519-sha256\n") {
		t.Fatalf("got %+v", r)
	}
}

// The known_hosts name is [host]:port when the port is not 22, as
// agent.Pin asks (ssh.md §5.1).
func TestAPortOtherThan22IsLookedUpInBrackets(t *testing.T) {
	f := newFixture(t)
	f.config.Port = 2222
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != StatusFailed {
		t.Fatalf("port 2222 used the port 22 entry: %+v", r)
	}
	writeFile(t, f.dir, "known_hosts", "[127.0.0.1]:2222 "+authorizedLine(f.hostKey.PublicKey()))
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("got %+v", r)
	}
}

// A ConnectTimeout bounds the version exchange and the key exchange
// (ssh.md §4.1). Virtual time: the far end never answers.
func TestConnectTimeoutBoundsTheKeyExchange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.config.ConnectTimeout = 5 * time.Second
		var peer net.Conn
		tr := Transport{dial: func(context.Context, string, time.Duration) (net.Conn, error) {
			a, b := net.Pipe()
			peer = b
			return a, nil
		}}
		start := time.Now()
		r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
		peer.Close()
		if r.status != StatusFailed || !strings.Contains(r.stderr, "timed out during the key exchange") {
			t.Fatalf("got %+v", r)
		}
		if d := time.Since(start); d != 5*time.Second {
			t.Fatalf("failed after %v", d)
		}
	})
}

// A failed dial is ssh's "connect to host" line and status 255.
func TestAFailedDialIs255WithSSHsMessage(t *testing.T) {
	f := newFixture(t)
	tr := Transport{dial: func(context.Context, string, time.Duration) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", errors.New("connection refused"))}
	}}
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || r.stderr != "mosey: ssh: connect to host box port 22: connection refused\n" {
		t.Fatalf("got %+v", r)
	}
}

// Signal ends a run, as a kill ends ssh: Wait gives -1 (ssh.md §4.5).
func TestSignalEndsARunAsAKill(t *testing.T) {
	f := newFixture(t)
	started := make(chan struct{})
	f.server.handler = func(_ string, ch ssh.Channel) (int, string, bool) {
		close(started)
		io.Copy(io.Discard, ch)
		return 0, "", true
	}
	cmd := f.server.transport(t).Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "sleep"})
	pr, pw := io.Pipe()
	defer pw.Close()
	cmd.SetStdio(pr, nil, nil)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := cmd.Signal(os.Kill); err != nil {
		t.Fatal(err)
	}
	if s := bootstrap.ExitStatus(cmd.Wait()); s != StatusKilled {
		t.Fatalf("status %d", s)
	}
	if err := cmd.Signal(os.Kill); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("a second Signal = %v", err)
	}
}

// The end of the context ends a run, as exec.CommandContext's does.
func TestTheContextEndsARun(t *testing.T) {
	f := newFixture(t)
	started := make(chan struct{})
	f.server.handler = func(_ string, ch ssh.Channel) (int, string, bool) {
		close(started)
		io.Copy(io.Discard, ch)
		return 0, "", true
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := f.server.transport(t).Exec(ctx, f.config, bootstrap.ExecRequest{Remote: "sleep"})
	pr, pw := io.Pipe()
	defer pw.Close()
	cmd.SetStdio(pr, nil, nil)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	<-started
	cancel()
	if s := bootstrap.ExitStatus(cmd.Wait()); s != StatusKilled {
		t.Fatalf("status %d", s)
	}
}

// A stdin that the caller keeps open does not hold Wait: the remote
// command's end is the run's end, as with *exec.Cmd.
func TestAnOpenStdinDoesNotHoldWait(t *testing.T) {
	f := newFixture(t)
	f.server.handler = func(string, ssh.Channel) (int, string, bool) { return 3, "", true }
	cmd := f.server.transport(t).Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "x"})
	pr, pw := io.Pipe()
	defer pw.Close()
	cmd.SetStdio(pr, nil, nil)
	if s := bootstrap.ExitStatus(cmd.Run()); s != 3 {
		t.Fatalf("status %d", s)
	}
}

// An exit-signal, and a channel that closes with no status, are 255 with
// a line that says why (ssh.md §4.5).
func TestAnExitSignalOrNoStatusIs255(t *testing.T) {
	for _, c := range []struct {
		handler serverHandler
		want    string
	}{
		{func(string, ssh.Channel) (int, string, bool) { return 0, "KILL", false }, "ended by signal KILL"},
		{func(string, ssh.Channel) (int, string, bool) { return 0, "", false }, "ended with no exit status"},
	} {
		f := newFixture(t)
		f.server.handler = c.handler
		r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "x"}, "")
		if r.status != StatusFailed || !strings.Contains(r.stderr, c.want) {
			t.Errorf("got %+v, want %q", r, c.want)
		}
	}
}

func TestStartTwiceAndWaitBeforeStartAreErrors(t *testing.T) {
	f := newFixture(t)
	cmd := f.server.transport(t).Exec(context.Background(), f.config, bootstrap.ExecRequest{Remote: "true"})
	if err := cmd.Wait(); err == nil {
		t.Fatal("Wait before Start")
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err == nil {
		t.Fatal("a second Start")
	}
	cmd.Wait()
}

func TestACmdIsNamedAndHasNoProcess(t *testing.T) {
	cmd := Transport{}.Exec(context.Background(), sshconfig.Resolved{}, bootstrap.ExecRequest{})
	if cmd.Name() != "mosey's ssh" || cmd.Pid() != 0 {
		t.Fatalf("%q %d", cmd.Name(), cmd.Pid())
	}
	if r := run(t, Transport{}, sshconfig.Resolved{}, bootstrap.ExecRequest{}, ""); r.status != StatusFailed {
		t.Fatalf("an empty Config ran: %+v", r)
	}
}
