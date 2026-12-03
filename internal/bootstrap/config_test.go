package bootstrap

import "testing"

// §5's table: the socket agent forwarding would use.
func TestTheAgentDecisionFollowsSSHsConfig(t *testing.T) {
	env := map[string]string{"SSH_AUTH_SOCK": "/run/agent", "FOO": "/run/foo"}
	getenv := func(n string) string { return env[n] }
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
		got, ok := AgentSocket(cfg, getenv)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("forwardagent %q identityagent %q: %q %v", c.forward, c.identity, got, ok)
		}
	}
	env["SSH_AUTH_SOCK"] = ""
	if _, ok := AgentSocket(Config{"forwardagent": {"yes"}}, getenv); ok {
		t.Error("yes with no SSH_AUTH_SOCK is on")
	}
}
