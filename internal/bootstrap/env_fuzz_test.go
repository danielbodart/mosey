package bootstrap

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// FuzzClientEnv reads a fuzzed environment: what ClientEnv keeps is each
// allow-listed name with its value unchanged, a value the line can carry,
// and it survives the line's round trip; what it drops is a name it does
// not keep whose value the line cannot carry; nothing else is named.
func FuzzClientEnv(f *testing.F) {
	f.Add("TERM=xterm-256color\x00LANG=en_GB.UTF-8\x00LC_CTYPE=a b\x00HOME=/h")
	f.Add("LC_TIME=" + strings.Repeat("x", 65) + "\x00TERM=\x00TERM=vt100")
	f.Fuzz(func(t *testing.T, joined string) {
		e := userenv.New(strings.Split(joined, "\x00"))
		env, dropped := ClientEnv(e)
		for name, v := range env {
			if !slices.Contains(EnvNames, name) || v != e.Get(name) || !ValidEnvValue(v) {
				t.Fatalf("kept %s=%q", name, v)
			}
		}
		for _, name := range dropped {
			if _, kept := env[name]; kept || !slices.Contains(EnvNames, name) || e.Get(name) == "" || ValidEnvValue(e.Get(name)) {
				t.Fatalf("dropped %s=%q", name, e.Get(name))
			}
		}
		for _, name := range EnvNames {
			_, kept := env[name]
			if v := e.Get(name); v != "" && !kept && !slices.Contains(dropped, name) {
				t.Fatalf("%s=%q is neither kept nor dropped", name, v)
			}
		}
		c := sampleClientLine()
		c.Env = env
		got, err := ParseClientLine(MarshalClientLine(c))
		if err != nil {
			t.Fatalf("a line with ClientEnv's env: %v", err)
		}
		if len(env) > 0 && !maps.Equal(got.Env, env) {
			t.Fatalf("env %v came back as %v", env, got.Env)
		}
	})
}

// FuzzAgentSocket agrees with a reference reading of §5 on any config
// values and variables: agent off gives no path, and on gives the path
// IdentityAgent or its variable names.
func FuzzAgentSocket(f *testing.F) {
	f.Add(true, "", "/run/agent", "FOO", "/run/foo")
	f.Add(false, "$FOO", "", "FOO", "/run/foo")
	f.Add(true, "$FOO", "/a", "FOO", "")
	f.Add(true, "none", "/a", "X", "y")
	f.Fuzz(func(t *testing.T, forward bool, identity, sock, name, value string) {
		if strings.ContainsAny(name, "=\x00") || strings.ContainsRune(value, 0) {
			t.Skip()
		}
		cfg := sshconfig.Resolved{ForwardAgent: forward, IdentityAgent: identity}
		vars := userenv.New([]string{name + "=" + value})
		got, ok := AgentSocket(cfg, userenv.Agent{Socket: sock}, vars)

		lookup := func(v string) string {
			if v == name {
				return value
			}
			return ""
		}
		var want string
		switch {
		case !forward || identity == "none":
		case identity == "" || identity == "SSH_AUTH_SOCK":
			want = sock
		case strings.HasPrefix(identity, "$"):
			want = lookup(identity[1:])
		default:
			want = identity
		}
		if got != want || ok != (want != "") {
			t.Fatalf("forwardagent %v identityagent %q: %q %v, want %q", forward, identity, got, ok, want)
		}
	})
}
