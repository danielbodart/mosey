package bootstrap

import "strings"

// Config is what the user's ssh config says for a destination (§3), in
// the keywords that `ssh -G` prints: each keyword, lower case, with every
// value in order (identityfile repeats). mosey's own SSH fills it
// (ssh.md §2.4). It is a plain value so tests build it by hand.
type Config map[string][]string

// Get is keyword's first value, or "". ssh uses the first value it
// obtains for most keywords, and Config holds that one first.
func (c Config) Get(keyword string) string {
	if v := c[keyword]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// AgentSocket is §5: the socket agent forwarding would forward, following
// ssh's own config (ForwardAgent with its socket and $VAR forms, with -A
// and -a already applied when the config was read), or ok false for
// agent off (D25).
func AgentSocket(c Config, getenv func(string) string) (path string, ok bool) {
	fa := c.Get("forwardagent")
	switch {
	case fa == "" || fa == "no":
		return "", false
	case fa == "yes":
		ia := c.Get("identityagent")
		switch {
		case ia == "none":
			// OpenSSH 10.6 forwards no agent at all then (checked
			// black-box: TestForwardAgentYesForwardsTheIdentityAgent).
			return "", false
		case ia == "" || ia == "SSH_AUTH_SOCK":
			path = getenv("SSH_AUTH_SOCK")
		case strings.HasPrefix(ia, "$"):
			// ssh_config(5) lets IdentityAgent name an environment
			// variable, as ForwardAgent does.
			path = getenv(ia[1:])
		default:
			path = ia
		}
	case strings.HasPrefix(fa, "$"):
		path = getenv(fa[1:])
	default:
		path = fa
	}
	return path, path != ""
}
