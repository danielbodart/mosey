package sshclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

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
	// (ssh.md §6.1). Nil is a Unix-domain socket dial.
	DialSocket func(path string) (net.Conn, error)
	// Environ is the environment of a ProxyCommand: the client's, as main
	// read it. The zero Environ is an empty one, never this process's.
	Environ userenv.Environ
	// Jump, when set, carries every run's SSH connection through the jump
	// host, in place of a TCP dial or a ProxyCommand (jump.md §7.1). The
	// host key check is the same: the client's known_hosts for B's
	// HostName and Port (G21 (4)).
	Jump JumpDialer

	// dial replaces the TCP dial in tests. Nil is net.Dialer.
	dial func(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error)
}

var _ bootstrap.Transport = Transport{}

// OS is the Transport of this process: the user's config files as env
// finds them, the agent at SSH_AUTH_SOCK (ssh.md §6.1), which signs for
// authentication as ssh's agent does, and environ for a ProxyCommand.
// app parses each of them once, from what main read.
func OS(env sshconfig.Env, agent userenv.Agent, environ userenv.Environ) Transport {
	return Transport{Env: env, DialAgent: dialAuthSock(agent), Environ: environ}
}

func dialAuthSock(agent userenv.Agent) func() (net.Conn, error) {
	return func() (net.Conn, error) {
		if agent.Socket == "" {
			return nil, errors.New("SSH_AUTH_SOCK is not set")
		}
		return net.Dial("unix", agent.Socket)
	}
}

// Resolve reads the user's config for dest, as `ssh -G` does (ssh.md
// §2.4). It also builds the algorithm lists, so a host that they leave
// with no algorithm is refused here, before any connection (ssh.md §3.9).
func (t Transport) Resolve(_ context.Context, dest string, o bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	r, err := sshconfig.Resolve(sshconfig.Request{Destination: dest, Args: o.Args, Agent: o.Agent}, t.Env)
	if err == nil {
		_, err = algorithmsOf(r)
	}
	// sshconfig reads ProxyJump (ssh.md §3.10), and Jump carries a run
	// through a jump host, but the client connects to the jump host only
	// in G21 slice 1's end-to-end step (jump.md §5, §7). Until then the
	// host is refused, as it was: to connect straight to it would ignore
	// the jump host.
	if err == nil && r.ProxyJump != nil {
		err = fmt.Errorf("%s: mosey's own SSH does not support ProxyJump yet", r.Host)
	}
	if err != nil {
		return sshconfig.Resolved{}, &bootstrap.ResolveError{Stderr: []byte("mosey: " + err.Error() + "\n"), Err: err}
	}
	return r, nil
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
