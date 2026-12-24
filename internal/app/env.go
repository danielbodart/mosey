package app

import (
	"runtime"
	"strconv"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/sshconfig"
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
	// askpass is how a prompt chooses the askpass program (ssh.md
	// §4.3.4).
	askpass userenv.Askpass
	// ui is the session socket of the session this command runs in, for
	// hand-up (jump.md §12.1).
	ui userenv.UI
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
		askpass: userenv.ParseAskpass(rest),
		ui:      userenv.ParseUI(rest),
		caps:    render.ParseCapabilities(rest),
	}
	c.lineEnv, c.dropped = bootstrap.ClientEnv(rest)
	// A Windows console sets no TERM; the server's shell gets the one it
	// has (render.ConsoleTERM). It goes on the line only: MOSEY_FROM's
	// rest stays as main read it for the programs that the client starts.
	if rest.OS() == "windows" && rest.Get("TERM") == "" {
		c.lineEnv["TERM"] = render.ConsoleTERM
	}
	c.sshHome = c.dirs.Home
	if c.sshHome == "" && runtime.GOOS == "android" {
		c.sshHome = "/sdcard"
	}
	return c
}

// sshEnv is the part of sshconfig.Env that comes from the environment
// and the host facts that main read (ssh.md §3.2, §3.3). The default User
// is the user database's name, else $USER. The home is ce.sshHome. ssh
// takes the home from the password database, but mosey takes $HOME,
// because Android has no password database for the app [choice].
func sshEnv(ce clientEnv, h userenv.Host) sshconfig.Env {
	e := sshconfig.Env{Home: ce.sshHome, LocalUser: h.User, LocalHost: h.Name, LookupEnv: ce.environ.Lookup, SystemDir: ce.dirs.SSHSystem,
		Windows: ce.environ.OS() == "windows"}
	if e.LocalUser == "" {
		e.LocalUser = ce.login.User
	}
	// os.Getuid gives -1 only on Windows and Plan 9.
	if h.UID >= 0 {
		e.UID = strconv.Itoa(h.UID)
	}
	return e
}

// SSHEnv is the sshconfig.Env with which a start from this machine
// resolves its destination (runClient). moseygui's hosts list uses it to
// resolve each name as a press starts it, so that the names of one host
// share a row (ui.md §7.1).
func SSHEnv(e userenv.Environ, h userenv.Host) sshconfig.Env {
	return sshconfig.OSEnv(sshEnv(parseClientEnv(e), h))
}
