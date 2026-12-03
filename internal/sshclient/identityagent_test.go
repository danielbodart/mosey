package sshclient

import (
	"context"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// IdentityAgent selects the agent that signs (ssh.md §6.1): none is no
// agent, a path is that socket, $VAR is the socket in the variable, and
// SSH_AUTH_SOCK or no value is DialAgent.
func TestIdentityAgentSelectsTheAgentThatSigns(t *testing.T) {
	f := newFixture(t)
	f.config["identityfile"] = []string{writeFile(t, f.dir, "id.pub", authorizedLine(f.user.PublicKey()))}
	keyring := keyringAgent(t, f.userKey)
	tr := f.server.transport(t)
	var dialled []string
	tr.DialSocket = func(path string) (net.Conn, error) {
		dialled = append(dialled, path)
		return keyring()
	}
	tr.Env.LookupEnv = func(k string) (string, bool) {
		if k == "MY_AGENT" {
			return "/run/my-agent", true
		}
		return "", false
	}
	for _, c := range []struct {
		identityAgent string
		dialAgent     bool // DialAgent holds the key
		ok            bool
	}{
		{"", true, true},
		{"SSH_AUTH_SOCK", true, true},
		{"none", true, false},
		{"/run/tpm-agent/sock", false, true},
		{"$MY_AGENT", false, true},
		{"$NOT_SET", true, false},
	} {
		tr.DialAgent = nil
		if c.dialAgent {
			tr.DialAgent = keyring
		}
		cfg := bootstrap.Config{}
		for k, v := range f.config {
			cfg[k] = v
		}
		if c.identityAgent != "" {
			cfg["identityagent"] = []string{c.identityAgent}
		}
		r := run(t, tr, cfg, bootstrap.ExecRequest{Remote: "true"}, "")
		if (r.status == 0) != c.ok {
			t.Errorf("IdentityAgent %q: %+v", c.identityAgent, r)
		}
	}
	if want := []string{"/run/tpm-agent/sock", "/run/my-agent"}; !slices.Equal(dialled, want) {
		t.Errorf("sockets dialled %q, want %q", dialled, want)
	}
}

// HostKeyAlias is the name that known_hosts is asked about, with no port
// (ssh.md §5.1), as for dan-phone on port 8022 in Dan's config.
func TestHostKeyAliasIsTheNameKnownHostsIsAskedAbout(t *testing.T) {
	f := newFixture(t)
	writeFile(t, f.dir, "known_hosts", "dan-phone "+authorizedLine(f.hostKey.PublicKey()))
	f.config["port"] = []string{"8022"}
	r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "no known host key for box") {
		t.Fatalf("with no alias: %+v", r)
	}
	f.config["hostkeyalias"] = []string{"dan-phone"}
	if r := run(t, f.server.transport(t), f.config, bootstrap.ExecRequest{Remote: "true"}, ""); r.status != 0 {
		t.Fatalf("with the alias: %+v", r)
	}
}

// Resolve writes identityagent and hostkeyalias as ssh -G prints them, so
// bootstrap.AgentSocket picks the agent that ssh would forward.
func TestResolveWritesIdentityAgentAndHostKeyAlias(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", "Host phone\n  HostKeyAlias Dan-Phone\n  IdentityAgent ~/agent.sock\n  ForwardAgent yes\n")
	c, err := Transport{Env: env}.Resolve(context.Background(), "phone", bootstrap.SSHOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sock := home + "/agent.sock"
	if c.Get("hostkeyalias") != "dan-phone" || c.Get("identityagent") != sock {
		t.Fatalf("config %v", c)
	}
	if p, ok := bootstrap.AgentSocket(c, userenv.Agent{Socket: "/ssh-auth-sock"}, userenv.Environ{}); !ok || p != sock {
		t.Fatalf("AgentSocket = %q %v, want %q", p, ok, sock)
	}
	s, err := fromConfig(c)
	if err != nil || s.identityAgent != sock || s.hostKeyAlias != "dan-phone" {
		t.Fatalf("settings %+v %v", s, err)
	}
}
