package sshclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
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

// Resolve reads the user's config for dest, as `ssh -G` does, and writes
// the keywords that ssh -G prints for the subset (ssh.md §2.4).
func (t Transport) Resolve(_ context.Context, dest string, o bootstrap.SSHOptions) (bootstrap.Config, error) {
	r, err := sshconfig.Resolve(sshconfig.Request{Destination: dest, Args: o.Args, Agent: o.Agent}, t.Env)
	if err != nil {
		return nil, &bootstrap.ResolveError{Stderr: []byte("mosey: " + err.Error() + "\n"), Err: err}
	}
	c := toConfig(r)
	for _, l := range algorithmLists {
		value := l.value(r)
		got := sshconfig.Algorithms(value, l.accepted)
		if len(got) == 0 {
			// A config that leaves no algorithm stops this host only, with
			// its name, as a refused directive does (ssh.md §3.9).
			err := fmt.Errorf("%s %s for %s leaves no algorithm that mosey's own SSH accepts (%s)",
				l.directive, value, r.Host, strings.Join(l.accepted, ","))
			return nil, &bootstrap.ResolveError{Stderr: []byte("mosey: " + err.Error() + "\n"), Err: err}
		}
		c[l.key] = []string{strings.Join(got, ",")}
	}
	return c, nil
}

// algorithmLists are the directives of ssh.md §3.9: each with the key ssh
// -G prints it under, and mosey's own list (ssh.md §4.2).
var algorithmLists = []struct {
	directive, key string
	value          func(sshconfig.Resolved) string
	accepted       []string
}{
	{"KexAlgorithms", "kexalgorithms", func(r sshconfig.Resolved) string { return r.KexAlgorithms }, kexAlgorithms},
	{"Ciphers", "ciphers", func(r sshconfig.Resolved) string { return r.Ciphers }, ciphers},
	{"MACs", "macs", func(r sshconfig.Resolved) string { return r.MACs }, macs},
	{"HostKeyAlgorithms", "hostkeyalgorithms", func(r sshconfig.Resolved) string { return r.HostKeyAlgorithms }, hostKeyAlgorithms},
	{"PubkeyAcceptedAlgorithms", "pubkeyacceptedalgorithms", func(r sshconfig.Resolved) string { return r.PubkeyAcceptedAlgorithms }, pubkeyAlgorithms},
}

// toConfig is ssh.md §2.4's table. identityagent and hostkeyalias are
// written only when the config sets them, as ssh -G prints them. So
// bootstrap.AgentSocket picks the agent that ssh would forward (ssh.md
// §6.1).
func toConfig(r sshconfig.Resolved) bootstrap.Config {
	yesNo := func(b bool) []string {
		if b {
			return []string{"yes"}
		}
		return []string{"no"}
	}
	files := func(f []string) []string {
		if len(f) == 0 {
			return []string{"none"}
		}
		return []string{strings.Join(f, " ")}
	}
	timeout := "none"
	if r.ConnectTimeout > 0 {
		timeout = strconv.Itoa(int(r.ConnectTimeout / time.Second))
	}
	c := bootstrap.Config{
		"host":                  {r.Host},
		"hostname":              {r.HostName},
		"port":                  {strconv.Itoa(r.Port)},
		"user":                  {r.User},
		"forwardagent":          yesNo(r.ForwardAgent),
		"identitiesonly":        yesNo(r.IdentitiesOnly),
		"connecttimeout":        {timeout},
		"stricthostkeychecking": {r.StrictHostKeyChecking},
		"userknownhostsfile":    files(r.UserKnownHosts),
		"globalknownhostsfile":  files(r.GlobalKnownHosts),
	}
	if len(r.IdentityFiles) > 0 {
		c["identityfile"] = append([]string(nil), r.IdentityFiles...)
	}
	if r.ProxyCommand != "" {
		c["proxycommand"] = []string{r.ProxyCommand}
	}
	if r.IdentityAgent != "" {
		c["identityagent"] = []string{r.IdentityAgent}
	}
	if r.HostKeyAlias != "" {
		c["hostkeyalias"] = []string{r.HostKeyAlias}
	}
	return c
}

// settings is what Exec needs from the Config.
type settings struct {
	host, hostName string
	port           int
	user           string
	identityFiles  []string
	identitiesOnly bool
	connectTimeout time.Duration
	knownHosts     []string // the user's files, then the global ones
	proxyCommand   string
	identityAgent  string // as ssh -G prints it; "" is not set
	hostKeyAlias   string // "" is not set
	// kex, ciphers, macs, hostKeyAlgos and pubkeyAlgos are ssh.md
	// §3.9's lists; mosey's own lists when the Config has none.
	kex, ciphers, macs, hostKeyAlgos, pubkeyAlgos []string
}

// fromConfig reads the Config back. It is the client's own Config, but a
// test or a caller may build one by hand, so every value is checked.
func fromConfig(c bootstrap.Config) (settings, error) {
	s := settings{
		host:           c.Get("host"),
		hostName:       c.Get("hostname"),
		user:           c.Get("user"),
		identityFiles:  c["identityfile"],
		identitiesOnly: c.Get("identitiesonly") == "yes",
		proxyCommand:   c.Get("proxycommand"),
		identityAgent:  c.Get("identityagent"),
		hostKeyAlias:   c.Get("hostkeyalias"),
	}
	if s.hostName == "" || s.user == "" {
		return settings{}, errors.New("the config has no hostname or no user")
	}
	if s.host == "" {
		s.host = s.hostName
	}
	port, err := strconv.Atoi(c.Get("port"))
	if err != nil || port < 1 || port > 65535 {
		return settings{}, fmt.Errorf("the config's port %q is not a port", c.Get("port"))
	}
	s.port = port
	switch t := c.Get("connecttimeout"); t {
	case "", "none":
	default:
		n, err := strconv.Atoi(t)
		if err != nil || n < 0 {
			return settings{}, fmt.Errorf("the config's connecttimeout %q is not a number of seconds", t)
		}
		s.connectTimeout = time.Duration(n) * time.Second
	}
	lists := []*[]string{&s.kex, &s.ciphers, &s.macs, &s.hostKeyAlgos, &s.pubkeyAlgos}
	for i, l := range algorithmLists {
		*lists[i] = l.accepted
		v, ok := c[l.key]
		if !ok {
			continue
		}
		names := strings.Split(strings.Join(v, ","), ",")
		for _, n := range names {
			if !slices.Contains(l.accepted, n) {
				return settings{}, fmt.Errorf("the config's %s %q is not one that mosey's own SSH accepts", l.key, n)
			}
		}
		*lists[i] = names
	}
	for _, k := range []string{"userknownhostsfile", "globalknownhostsfile"} {
		for _, f := range strings.Fields(c.Get(k)) {
			if f != "none" {
				s.knownHosts = append(s.knownHosts, f)
			}
		}
	}
	return s, nil
}

// Exec returns a Cmd that runs r.Remote on the host of c (ssh.md §4).
// Nothing happens until Start.
func (t Transport) Exec(ctx context.Context, c bootstrap.Config, r bootstrap.ExecRequest) bootstrap.Cmd {
	return &Cmd{t: t, ctx: ctx, config: c, req: r}
}
