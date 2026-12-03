package bootstrap

import (
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// §5's table: the socket agent forwarding would use.
func TestTheAgentDecisionFollowsSSHsConfig(t *testing.T) {
	agent := userenv.Agent{Socket: "/run/agent"}
	vars := userenv.New([]string{"SSH_AUTH_SOCK=/run/agent", "FOO=/run/foo"})
	for _, c := range []struct {
		forward, identity string
		want              string
	}{
		{"no", "", ""},
		{"", "", ""},
		{"yes", "", "/run/agent"},
		{"yes", "none", ""}, // [ssh]: IdentityAgent none forwards nothing
		{"yes", "SSH_AUTH_SOCK", "/run/agent"},
		{"yes", "/run/agent", "/run/agent"},
		{"yes", "$FOO", "/run/foo"},
		{"$FOO", "", "/run/foo"},
		{"$UNSET", "", ""},
		{"/tmp/sock", "/run/agent", "/tmp/sock"},
	} {
		cfg := Config{}
		if c.forward != "" {
			cfg["forwardagent"] = []string{c.forward}
		}
		if c.identity != "" {
			cfg["identityagent"] = []string{c.identity}
		}
		got, ok := AgentSocket(cfg, agent, vars)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("forwardagent %q identityagent %q: %q %v", c.forward, c.identity, got, ok)
		}
	}
	agent.Socket = ""
	if _, ok := AgentSocket(Config{"forwardagent": {"yes"}}, agent, vars); ok {
		t.Error("yes with no SSH_AUTH_SOCK is on")
	}
}
