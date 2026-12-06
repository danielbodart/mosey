package bootstrap

import (
	"testing"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// §5's table: the socket agent forwarding would use.
func TestTheAgentDecisionFollowsSSHsConfig(t *testing.T) {
	agent := userenv.Agent{Socket: "/run/agent"}
	vars := userenv.New([]string{"SSH_AUTH_SOCK=/run/agent", "FOO=/run/foo"})
	for _, c := range []struct {
		forward  bool
		identity string
		want     string
	}{
		{false, "", ""},
		{false, "/run/agent", ""},
		{true, "", "/run/agent"},
		{true, "none", ""}, // [ssh]: IdentityAgent none forwards nothing
		{true, "SSH_AUTH_SOCK", "/run/agent"},
		{true, "/run/agent", "/run/agent"},
		{true, "$FOO", "/run/foo"},
		{true, "$UNSET", ""},
	} {
		got, ok := AgentSocket(sshconfig.Resolved{ForwardAgent: c.forward, IdentityAgent: c.identity}, agent, vars)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("forwardagent %v identityagent %q: %q %v", c.forward, c.identity, got, ok)
		}
	}
	agent.Socket = ""
	if _, ok := AgentSocket(sshconfig.Resolved{ForwardAgent: true}, agent, vars); ok {
		t.Error("yes with no SSH_AUTH_SOCK is on")
	}
}
