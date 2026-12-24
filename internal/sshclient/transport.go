package sshclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Transport is mosey's own SSH as a bootstrap.Transport (ssh.md §2.3).
type Transport struct {
	// Env gives the config files, the home directory and the local user.
	// Production uses sshconfig.OSEnv; tests give their own, so no test
	// reads ~/.ssh or /etc/ssh (ssh.md §9).
	Env sshconfig.Env
	// DialAgent connects to the user's agent, for authentication (ssh.md
	// §4.3, §6.1). Nil is no agent. It is a function, not a socket path,
	// so a later Android build can give an in-process agent. It is the
	// agent when IdentityAgent is not set or is SSH_AUTH_SOCK.
	DialAgent func() (net.Conn, error)
	// DialSocket connects to the agent socket that IdentityAgent names
	// (ssh.md §6.1). Nil is agent.DialPath: a Unix-domain socket, or a
	// Windows named pipe.
	DialSocket func(path string) (net.Conn, error)
	// Environ is the environment of a ProxyCommand: the client's, as main
	// read it. The zero Environ is an empty one, never this process's.
	Environ userenv.Environ
	// Jump, when set, carries every run's SSH connection through the jump
	// host, in place of a TCP dial or a ProxyCommand (jump.md §7.1). The
	// host key check is the same: the client's known_hosts for B's
	// HostName and Port (G21 (4)).
	Jump JumpDialer
	// Forwarded, when it has a bind, makes every login a sign through a
	// forwarded agent, as `ssh B` typed on A after `ssh -A A` (jump.md
	// §14.2): the hand-up's login to B.
	Forwarded ForwardedAgent
	// Prompts ask the user for a key file's passphrase (ssh.md §4.3.1).
	// The zero Prompts asks nothing. Only an interactive start asks: a
	// batch run and BatchMode yes never do (§4.3.2).
	Prompts Prompts
	// Keys keeps the keys that a passphrase unlocked, and the declined
	// ones, for every copy of the Transport (§4.3.1). Nil is a store of
	// each run's own.
	Keys *KeyStore

	// dial replaces the TCP dial in tests. Nil is net.Dialer.
	dial func(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error)
}

var _ bootstrap.Transport = Transport{}

// OS is the Transport of this process: the user's config files as env
// finds them, the agent at SSH_AUTH_SOCK (ssh.md §6.1), which signs for
// authentication as ssh's agent does, and environ for a ProxyCommand.
// app parses each of them once, from what main read.
func OS(env sshconfig.Env, agent userenv.Agent, environ userenv.Environ) Transport {
	return Transport{Env: env, DialAgent: dialAuthSock(agent), Environ: environ, Keys: NewKeyStore()}
}

// WithPrompts is t with p as the way that its logins ask the user
// (ssh.md §4.3.2).
func (t Transport) WithPrompts(p Prompts) Transport {
	t.Prompts = p
	return t
}

// dialAuthSock connects to the agent at SSH_AUTH_SOCK, or on Windows
// at the ssh-agent service's pipe when it is not set (userenv.Agent).
func dialAuthSock(a userenv.Agent) func() (net.Conn, error) {
	return func() (net.Conn, error) {
		if a.Socket == "" {
			return nil, errors.New("SSH_AUTH_SOCK is not set")
		}
		return dialAgentPath(a.Socket)
	}
}

// dialAgentPath connects to the agent at path, within agent.DialTimeout:
// a pipe whose every instance is busy is tried again until then.
func dialAgentPath(path string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), agent.DialTimeout)
	defer cancel()
	return agent.DialPath(ctx, path)
}

// Resolve reads the user's config for dest, as `ssh -G` does (ssh.md
// §2.4). It also builds the algorithm lists, so a host that they leave
// with no algorithm is refused here, before any connection (ssh.md §3.9).
func (t Transport) Resolve(_ context.Context, dest string, o bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	r, err := sshconfig.Resolve(sshconfig.Request{Destination: dest, Args: o.Args, Agent: o.Agent}, t.Env)
	if err == nil {
		_, err = algorithmsOf(r)
	}
	if err != nil {
		return sshconfig.Resolved{}, &bootstrap.ResolveError{Stderr: []byte("mosey: " + err.Error() + "\n"), Err: err}
	}
	return r, nil
}

// Through is t with every run carried by dial through the jump host
// (bootstrap.Jumper, jump.md §7.1).
func (t Transport) Through(dial func(ctx context.Context, host string, port uint16) (net.Conn, error)) bootstrap.Transport {
	t.Jump = dial
	return t
}

var _ bootstrap.Jumper = Transport{}

// ForwardedAgent is the agent that the client forwards to A, and A's bind,
// for a login to B that A asked for (jump.md §14.2).
type ForwardedAgent struct {
	// Bind is the pinned bind of the client's session to A, with
	// is_forwarding 1 (bootstrap.md §8). The login sends it first.
	Bind agent.Bind
	// Dial connects to the agent that the client forwards to A: the
	// agent that a program on A could already use (§14.1 step 4).
	Dial func(ctx context.Context) (net.Conn, error)
}

// ForwardedThrough is t with every login a forwarded sign (jump.md §14.2).
// Each login opens a new connection with dial to the agent that the
// client forwards to A, sends a's bind, with is_forwarding 1, then the
// login's own bind, with is_forwarding 0, and signs on that connection.
// So the agent sees the same chain as for `ssh -A A`, then `ssh B` on A,
// and decides with its own rules. Only the agent's keys sign: the key
// files of the client are not something that A could use.
func (t Transport) ForwardedThrough(a agent.Bind, dial func(ctx context.Context) (net.Conn, error)) bootstrap.Transport {
	t.Forwarded = ForwardedAgent{Bind: a, Dial: dial}
	return t
}

// KnowsHostKey says whether known_hosts lists a host key for c's host that
// mosey's own SSH accepts (ssh.md §5.2), before anything connects: a
// hand-up to a host the client does not know nests (jump.md §14.1 step
// 6). An error is a known_hosts file that cannot be read.
func (t Transport) KnowsHostKey(c sshconfig.Resolved) (bool, error) {
	algos, err := algorithmsOf(c)
	if err != nil {
		return false, err
	}
	host := c.Host
	if host == "" {
		host = c.HostName
	}
	name, port, files := knownHostsName(c)
	_, err = loadHostKeys(host, name, port, files, algos.hostKey)
	var uh *UnknownHostError
	switch {
	case errors.As(err, &uh):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// knownHostsName is the name and port that known_hosts is asked about for
// c, and the files to ask: HostKeyAlias, with no port, when it is set
// (ssh.md §5.1), as bootstrap's pin asks (agent.md §2.3); otherwise the
// HostName and Port.
func knownHostsName(c sshconfig.Resolved) (name string, port int, files []string) {
	name, port = c.HostName, c.Port
	if c.HostKeyAlias != "" && c.HostKeyAlias != "none" {
		name, port = c.HostKeyAlias, 22
	}
	return name, port, append(slices.Clone(c.UserKnownHosts), c.GlobalKnownHosts...)
}

// algorithms are the lists of ssh.md §3.9 for one host.
type algorithms struct {
	kex, ciphers, macs, hostKey, pubkey []string
}

// algorithmsOf builds each list from r's value over mosey's own list
// (ssh.md §4.2). A value that leaves no algorithm stops this host only,
// with its name, as a refused directive does (ssh.md §3.9).
func algorithmsOf(r sshconfig.Resolved) (algorithms, error) {
	var a algorithms
	for _, l := range []struct {
		directive, value string
		accepted         []string
		list             *[]string
	}{
		{"KexAlgorithms", r.KexAlgorithms, kexAlgorithms, &a.kex},
		{"Ciphers", r.Ciphers, ciphers, &a.ciphers},
		{"MACs", r.MACs, macs, &a.macs},
		{"HostKeyAlgorithms", r.HostKeyAlgorithms, hostKeyAlgorithms, &a.hostKey},
		{"PubkeyAcceptedAlgorithms", r.PubkeyAcceptedAlgorithms, pubkeyAlgorithms, &a.pubkey},
	} {
		*l.list = sshconfig.Algorithms(l.value, l.accepted)
		if len(*l.list) == 0 {
			return algorithms{}, fmt.Errorf("%s %s for %s leaves no algorithm that mosey's own SSH accepts (%s)",
				l.directive, l.value, r.Host, strings.Join(l.accepted, ","))
		}
	}
	return a, nil
}

// Exec returns a Cmd that runs r.Remote on the host of c (ssh.md §4).
// Nothing happens until Start.
func (t Transport) Exec(ctx context.Context, c sshconfig.Resolved, r bootstrap.ExecRequest) bootstrap.Cmd {
	return &Cmd{t: t, ctx: ctx, config: c, req: r}
}
