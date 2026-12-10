package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/sshclient"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/userenv"
)

// jumpSpawn runs the bootstrap of a jump connection to "far" (jump.md
// §5.1) against a server stand-in that says stdout, through a config that
// would forward the agent, with an agent at hand.
func jumpSpawn(t *testing.T, stdout []byte) (*run, *shSSH) {
	t.Helper()
	r := &run{dir: t.TempDir()}
	ssh := fakeSSH(t, r.dir, sshconfig.Resolved{HostName: "far", ForwardAgent: true}, false)
	b := &spawn{
		ssh: bootstrap.SSH{Transport: ssh, Destination: "far", Server: fakeServer(t, r.dir, stdout, nil, "0"), ForwardAgent: true},
		line: bootstrap.ClientLine{
			Attach: bootstrap.AttachJump, Cols: 80, Rows: 24,
			Public: bytes.Repeat([]byte{5}, bootstrap.PublicKeySize),
		},
		stderr: &r.stderr,
		log:    slog.New(slog.NewTextHandler(&r.logged, nil)),
		agent:  userenv.Agent{Socket: filepath.Join(r.dir, "agent.sock")},
	}
	r.line, _, r.err = b.run(context.Background())
	return r, ssh
}

// The bootstrap of a jump host asks for a jump session, and forwards no
// agent to A, whatever the config says: a jump session has no shell to use
// it (jump.md §5.1, §5.2).
func TestAJumpBootstrapAsksForAJumpSessionAndForwardsNoAgent(t *testing.T) {
	r, ssh := jumpSpawn(t, credLine())
	if r.err != nil {
		t.Fatal(r.err)
	}
	stdin, err := os.ReadFile(filepath.Join(r.dir, "stdin"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := bootstrap.ParseClientLine(stdin)
	if err != nil || got.Attach != bootstrap.AttachJump || got.Agent {
		t.Errorf("the server read %q: %v", stdin, err)
	}
	if runs := ssh.runs("agent"); len(runs) != 1 || runs[0] != "no agent" {
		t.Errorf("the SSH to A asked for %q", runs)
	}
	if r.stderr.Len() != 0 {
		t.Errorf("the user was told %q", r.stderr.String())
	}
}

// A server that does not know !attach=jump refuses the line, and the user
// is told that A's mosey is older, in one line (jump.md §5.1, §9).
func TestAnOlderMoseyIsNotAJumpHost(t *testing.T) {
	for _, line := range []string{
		"MOSEY-ERROR 1 !code=line\n",
		"MOSEY-ERROR 1 !code=unsupported detail=attach\n",
	} {
		r, _ := jumpSpawn(t, []byte(line))
		var f *Failure
		if !errors.As(r.err, &f) || f.Msg != "far's mosey is older and cannot be a jump host" {
			t.Errorf("%q: %v", line, r.err)
		}
	}
	r, _ := jumpSpawn(t, []byte("MOSEY-ERROR 1 !code=platform detail=attach\n"))
	var f *Failure
	if !errors.As(r.err, &f) || f.Msg != "far cannot be a jump host on this platform yet" {
		t.Errorf("platform: %v", r.err)
	}
}

// connectToTerminalServer runs connectJump against a mosey on "far" that
// serves terminals, not jumps, on netsim in a synctest bubble (D18), with
// ctx. Such a server drops a jump hello (transport.md §3.6).
func connectToTerminalServer(t *testing.T, ctx context.Context) error {
	t.Helper()
	n := netsim.New(3)
	defer n.Close()
	client, far := n.NewHost("client"), n.NewHost("far")
	p := netsim.LinkParams{Delay: 10 * time.Millisecond}
	n.Connect(client, far, p)
	n.Connect(far, client, p)
	farAddr := netip.MustParseAddrPort("198.51.100.1:60001")
	sock, err := far.Listen(farAddr)
	if err != nil {
		t.Fatal(err)
	}
	creds := handshake.NewCredentials(nil)
	l := transport.Listen(sock, creds, nil)
	defer l.Close()
	key, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	defer key.Wipe()
	sid, err := handshake.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	cred, err := creds.Mint(sid, key.PublicKey(), "")
	if err != nil {
		t.Fatal(err)
	}
	line := bootstrap.CredentialLine{CredentialID: cred.ID, SessionID: cred.SessionID, PSK: cred.PSK, Public: cred.ServerPublic}
	pc, err := client.Listen(netip.MustParseAddrPort("192.0.2.1:40000"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := connectJump(ctx, pc, farAddr, line, key, "far", nil)
	if err == nil {
		c.Close()
		t.Fatal("a terminal server became a jump host")
	}
	return err
}

// A connect to a server that is not a jump host fails in one line that
// names A (jump.md §9).
func TestAFailedConnectToAJumpHostNamesIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		err := connectToTerminalServer(t, context.Background())
		var f *Failure
		if !errors.As(err, &f) || !strings.HasPrefix(f.Msg, "connecting to far as a jump host: ") {
			t.Errorf("got %v", err)
		}
	})
}

// A connect that the user gives up on ends with the context's error, not
// a message about A (jump.md §9).
func TestAGivenUpConnectToAJumpHostSaysOnlyThat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := connectToTerminalServer(t, ctx)
		var f *Failure
		if !errors.Is(err, context.Canceled) || errors.As(err, &f) {
			t.Errorf("got %v", err)
		}
	})
}

// A's answer without direct-tcp and direct-udp is said in the words of
// jump.md §9. The jump session's own listener always offers both, so
// only a server that is wrong sends it: the wording is checked here, and
// the handshake's ErrNoForwarding in internal/handshake.
func TestAnAnswerWithoutForwardingSaysThatAOffersNone(t *testing.T) {
	err := jumpConnectError(context.Background(), fmt.Errorf("the handshake: %w", handshake.ErrNoForwarding), "far")
	var f *Failure
	if !errors.As(err, &f) || f.Msg != "far's mosey does not offer forwarding" || !errors.Is(err, handshake.ErrNoForwarding) {
		t.Errorf("got %v", err)
	}
}

// resolveOnly is a Transport that only resolves, from a table of
// destinations, and can go through a jump host: what throughJump reads
// before it connects anything.
type resolveOnly map[string]sshconfig.Resolved

func (r resolveOnly) Resolve(_ context.Context, dest string, _ bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	c, ok := r[dest]
	if !ok {
		return sshconfig.Resolved{}, fmt.Errorf("no config for %s", dest)
	}
	return c, nil
}

func (r resolveOnly) Exec(context.Context, sshconfig.Resolved, bootstrap.ExecRequest) bootstrap.Cmd {
	panic("a chain of jump hosts ran something")
}

func (r resolveOnly) Through(func(context.Context, string, uint16) (net.Conn, error)) bootstrap.Transport {
	return r
}

// A chain of two jump hosts stops before anything connects, with one
// line: as two hops on the command line, and as a jump host whose own
// config has a ProxyJump (jump.md §3, §8, §9).
func TestAChainOfTwoJumpHostsIsRefusedWithTheOneHopLine(t *testing.T) {
	a, c := sshconfig.Hop{Host: "a"}, sshconfig.Hop{Host: "c"}
	for name, tr := range map[string]resolveOnly{
		"two hops":                      {"b": {HostName: "b", ProxyJump: []sshconfig.Hop{a, c}}},
		"a jump host with its own jump": {"b": {HostName: "b", ProxyJump: []sshconfig.Hop{a}}, "ssh://a": {HostName: "a", ProxyJump: []sshconfig.Hop{c}}},
	} {
		var stderr bytes.Buffer
		o := Options{SSH: bootstrap.SSH{Destination: "b", Transport: tr}, Stderr: &stderr, Log: slog.New(slog.DiscardHandler)}
		err := Run(context.Background(), o)
		var f *Failure
		if !errors.As(err, &f) || f.Msg != "ProxyJump through more than one host is not supported yet" || ExitStatus(err) != StatusFailed {
			t.Errorf("%s: %v", name, err)
		}
		if stderr.Len() != 0 {
			t.Errorf("%s: also said %q", name, stderr.String())
		}
	}
}

// The jump host is resolved as a destination of its own (ssh.md §3.10):
// only -F of the command line's options, the hop's user and port first,
// and localhost as an SSH login, never this machine, named as typed.
func TestAJumpHostIsResolvedWithOnlyTheFileOption(t *testing.T) {
	b := bootstrap.SSH{Destination: "b", Server: "/opt/mosey", Options: bootstrap.SSHOptions{Args: []string{"-p", "2202", "-F", "cfg", "-l", "me"}}}
	a := hopSSH(b, sshconfig.Hop{User: "u", Host: "a", Port: 2201})
	if a.Destination != "u@a:2201" || strings.Join(a.Options.Args, " ") != "-F cfg" || a.Server != "/opt/mosey" || a.Local() {
		t.Errorf("got %+v", a)
	}
	if l := hopSSH(b, sshconfig.Hop{Host: "LocalHost"}); l.Local() || l.Destination != "LocalHost" {
		t.Errorf("localhost as a jump host: %+v", l)
	}
	var asked string
	tr := hopTransport{Transport: recordResolve(func(d string) { asked = d }), hop: sshconfig.Hop{User: "u", Host: "::1", Port: 2201}}
	tr.Resolve(context.Background(), "ignored", bootstrap.SSHOptions{})
	if asked != "ssh://u@[::1]:2201" {
		t.Errorf("resolved %q", asked)
	}
}

// recordResolve is a Transport whose Resolve tells f what it was asked.
type recordResolve func(dest string)

func (f recordResolve) Resolve(_ context.Context, dest string, _ bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	f(dest)
	return sshconfig.Resolved{}, nil
}

func (f recordResolve) Exec(context.Context, sshconfig.Resolved, bootstrap.ExecRequest) bootstrap.Cmd {
	panic("not for running")
}

// The bar's jump host is A as the user typed it, in -J or ProxyJump (the
// hop's normal form), as the remote mark is B as typed (jump.md §7.6). No
// route is no jump host.
func TestTheJumpMarkIsTheJumpHostAsTyped(t *testing.T) {
	var none *route
	if m := none.mark(); m != "" {
		t.Errorf("no route marks %q", m)
	}
	b := bootstrap.SSH{Destination: "b"}
	r := &route{a: hopSSH(b, sshconfig.Hop{User: "u", Host: "a", Port: 2201})}
	if m := r.mark(); m != "u@a:2201" {
		t.Errorf("the jump host marks %q, want u@a:2201", m)
	}
}

// A new window through the chain needs A's host as typed, with the user
// and port that the client resolved for A, and B's own options (jump.md
// §14.4). The hop's own user and port win over A's config, and the
// config gives what the hop does not (ssh.md §3.10).
func TestTheChainForANewWindowHasAsResolvedUserAndPortAndBsOwnOptions(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, "cfg")
	if err := os.WriteFile(cfg, []byte("Host a\n  HostName 192.0.2.1\n  User cfguser\n  Port 2222\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := sshclient.Transport{Env: sshconfig.Env{Home: home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}}
	b := bootstrap.SSH{Destination: "b", Options: bootstrap.SSHOptions{Args: []string{"-F", cfg, "-l", "buser"}}, Transport: tr}
	log := slog.New(slog.DiscardHandler)
	cases := []struct {
		hop  sshconfig.Hop
		want sshconfig.Hop
	}{
		{sshconfig.Hop{Host: "a"}, sshconfig.Hop{User: "cfguser", Host: "a", Port: 2222}},
		{sshconfig.Hop{User: "u", Host: "a", Port: 2201}, sshconfig.Hop{User: "u", Host: "a", Port: 2201}},
		{sshconfig.Hop{Host: "other"}, sshconfig.Hop{User: "me", Host: "other", Port: 22}},
	}
	for _, c := range cases {
		r := &route{a: hopSSH(b, c.hop), log: log}
		got := r.jump(context.Background(), b)
		want := Jump{Mark: c.hop.String(), Hop: c.want, Options: []string{"-F", cfg, "-l", "buser"}, Destination: "b"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("through %s: %+v, want %+v", c.hop, got, want)
		}
	}
	var none *route
	if j := none.jump(context.Background(), b); !reflect.DeepEqual(j, Jump{}) {
		t.Errorf("no route gives %+v", j)
	}
}

// A hand-up's route is the session's own SSH to A, with all its options:
// a -p and a -l given for A apply to the new window's hop too (jump.md
// §14.4).
func TestAHandupsChainKeepsTheOptionsGivenForA(t *testing.T) {
	home := t.TempDir()
	tr := sshclient.Transport{Env: sshconfig.Env{Home: home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}}
	a := bootstrap.SSH{Destination: "a.example", Options: bootstrap.SSHOptions{Args: []string{"-p", "2200", "-l", "dan"}}, Transport: tr}
	r := &route{a: a, log: slog.New(slog.DiscardHandler)}
	want := Jump{Mark: "a.example", Hop: sshconfig.Hop{User: "dan", Host: "a.example", Port: 2200}, Destination: "b"}
	if got := r.jump(context.Background(), bootstrap.SSH{Destination: "b"}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// `mosey -J a -l root -p 2022 -A b`: the new window logs in to b as root
// on port 2022 with the agent, as the first did, and through a only once
// (jump.md §14.4). -J and -o ProxyJump or ProxyCommand say how to reach
// b, and the new window's own -J says that.
func TestAJumpsChainKeepsBsOwnOptionsAndNotTheWayToB(t *testing.T) {
	home := t.TempDir()
	tr := sshclient.Transport{Env: sshconfig.Env{Home: home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}}
	opts, err := bootstrap.ParseSSHOptions([]string{"-J", "a", "-l", "root", "-p", "2022", "-A", "-o", "ProxyCommand=x", "-i", "/k"})
	if err != nil {
		t.Fatal(err)
	}
	b := bootstrap.SSH{Destination: "b", Options: opts, Transport: tr}
	r := &route{a: hopSSH(b, sshconfig.Hop{Host: "a"}), log: slog.New(slog.DiscardHandler)}
	want := Jump{Mark: "a", Hop: sshconfig.Hop{User: "me", Host: "a", Port: 22},
		Options: []string{"-l", "root", "-p", "2022", "-i", "/k", "-A"}, Destination: "b"}
	if got := r.jump(context.Background(), b); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
