package app

import (
	"runtime"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/userenv"
)

// clientEnv is what the client takes from the environment main read,
// each concern parsed once by the package that owns it, so nothing below
// app reads the environment or parses it again.
type clientEnv struct {
	// from is MOSEY_FROM (bootstrap.md §9.2.4), for the origin.
	from string
	// environ is the rest of the environment: MOSEY_FROM is the client's
	// alone, so no session's shell, no ssh and no later mosey gets it
	// (§9.2.4). It is what a local launcher and a ProxyCommand inherit,
	// and where an ssh_config ${VAR} or a $VAR agent is looked up.
	environ userenv.Environ
	dirs    userenv.Dirs
	login   userenv.Login
	agent   userenv.Agent
	// sshHome is the home ssh_config's "~" expands to: dirs.Home, else on
	// Android /sdcard, as os.UserHomeDir gives it there.
	sshHome string
	// caps is what the local terminal can draw, as its environment says.
	caps render.Capabilities
	// lineEnv is what the ClientLine carries (§6.2), and dropped the names
	// whose values it cannot.
	lineEnv map[string]string
	dropped []string
}

// parseClientEnv parses e once, for the client.
func parseClientEnv(e userenv.Environ) clientEnv {
	rest := e.Without(bootstrap.FromVar)
	c := clientEnv{
		from:    e.Get(bootstrap.FromVar),
		environ: rest,
		dirs:    userenv.ParseDirs(rest),
		login:   userenv.ParseLogin(rest),
		agent:   userenv.ParseAgent(rest),
		caps:    render.ParseCapabilities(rest),
	}
	c.lineEnv, c.dropped = bootstrap.ClientEnv(rest)
	c.sshHome = c.dirs.Home
	if c.sshHome == "" && runtime.GOOS == "android" {
		c.sshHome = "/sdcard"
	}
	return c
}
