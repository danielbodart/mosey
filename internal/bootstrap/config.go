package bootstrap

import (
	"strings"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// AgentSocket is §5: the socket agent forwarding would forward, following
// ssh's own config (ForwardAgent, with -A and -a already applied when the
// config was read, then IdentityAgent), or ok false for agent off (D25).
// agent is SSH_AUTH_SOCK's agent, the default; vars looks up the variable
// a $VAR names, which only the config knows. ForwardAgent is yes or no
// only: a socket or a $VAR there is outside the subset (ssh.md §3.1).
func AgentSocket(c sshconfig.Resolved, agent userenv.Agent, vars userenv.Environ) (path string, ok bool) {
	if !c.ForwardAgent {
		return "", false
	}
	switch ia := c.IdentityAgent; {
	case ia == "none":
		// OpenSSH 10.6 forwards no agent at all then (checked black-box:
		// TestForwardAgentYesForwardsTheIdentityAgent).
		return "", false
	case ia == "" || ia == "SSH_AUTH_SOCK":
		path = agent.Socket
	case strings.HasPrefix(ia, "$"):
		// ssh_config(5) lets IdentityAgent name an environment variable.
		path = vars.Get(ia[1:])
	default:
		path = ia
	}
	return path, path != ""
}
