package server

import (
	"net/netip"
	"strings"

	"github.com/danielbodart/mosey/internal/userenv"
)

// Env is what the launcher and the spawner take from the environment
// sshd gave them (server.md §2.2, §2.5, §2.6), each part parsed once by
// app from what main read. Every role of one session sees the same
// environment, since the launcher passes its own on to the spawner, so
// they share one value rather than each parse their own.
type Env struct {
	// Environ is the whole environment: what the launcher passes on to
	// the spawner, busctl's, and in a soak build the knobs a role is
	// given (roleEnv).
	Environ userenv.Environ
	// Shell is the base of the login shell's environment (shellEnv):
	// Environ over ssh, and localShellBase's allow-list for a local
	// start (server.md §2.5).
	Shell userenv.Environ
	// Dirs say where the sessions (sessionsDir) and the logs (logDir)
	// are, and the home the shell starts in.
	Dirs userenv.Dirs
	// Login is the user's name (for logind's linger mark) and shell.
	Login userenv.Login
	// Path is Shell's PATH, which hopDir reads for a mosey of the host's
	// own.
	Path userenv.SearchPath
	// Reached is the address the client's ssh reached this host at, which
	// a credential line tells the client to send to; the zero Addr for
	// none (server.md §2.2).
	Reached netip.Addr
	// UID is this user's id, as main read it. It names the sessions
	// directory (sessionsDir) and finds the passwd entry (shellAndHome).
	UID int
	// UTF8Locale is a UTF-8 locale that this host has, or "" (main's
	// userenv.Host.UTF8Locale). shellEnv sets the shell's LC_CTYPE to it
	// when the client's character set is not UTF-8 (server.md §2.5).
	UTF8Locale string
}

// ParseEnv is the Env that e gives, for the user uid.
func ParseEnv(e userenv.Environ, uid int) Env {
	// sshd sets SSH_CONNECTION for every login, and the local launcher
	// never has it (bootstrap.md §2.2), so with none this is a local
	// start (server.md §2.2, §2.5).
	shell := e
	if e.Get("SSH_CONNECTION") == "" {
		shell = localShellBase(e)
	}
	return Env{
		Environ: e,
		Shell:   shell,
		Dirs:    userenv.ParseDirs(e),
		Login:   userenv.ParseLogin(e),
		Path:    userenv.ParseSearchPath(shell),
		Reached: ParseReached(e.Get("SSH_CONNECTION")),
		UID:     uid,
	}
}

// ParseReached is the address the client is told to send to, from
// sshConnection, SSH_CONNECTION's "client port server port" (server.md
// §2.2, bootstrap.md §4.4): the address the client's ssh reached,
// unmapped and with no zone. Loopback (ssh through a forward or tunnel)
// and link-local addresses are advertised too. One no client could have
// reached is not: the zero Addr.
func ParseReached(sshConnection string) netip.Addr {
	f := strings.Fields(sshConnection)
	if len(f) != 4 {
		return netip.Addr{}
	}
	a, err := netip.ParseAddr(f[2])
	if err != nil {
		return netip.Addr{}
	}
	a = a.Unmap().WithZone("")
	if a.IsUnspecified() || a.IsMulticast() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return netip.Addr{}
	}
	return a
}

// stdPath is a local start's PATH: the one sshd gives a login before the
// login profile extends it, _PATH_STDPATH of glibc's and macOS's
// <paths.h> (server.md §2.5) [D: Dan, 2026-12-14]. On NixOS /etc/profile
// then sets the full PATH.
const stdPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// loginVars are the names a local start keeps from the client's
// environment: those that sshd sets for a login from the password
// database (sshd(8) ENVIRONMENT) or pam_systemd(8) sets for the login
// session (server.md §2.5) [D: Dan, 2026-12-14]. PATH is stdPath instead.
var loginVars = map[string]bool{
	"HOME": true, "USER": true, "LOGNAME": true, "SHELL": true, "MAIL": true,
	"XDG_RUNTIME_DIR": true, "XDG_SEAT": true, "XDG_VTNR": true,
}

// desktopVars are the names of the graphical login session that a local
// start keeps, as are names that start XDG_SESSION_ (server.md §2.5)
// [D: Dan, 2026-12-14]. They describe the session the user logged in to,
// not the terminal mosey started from, so they stay true for every later
// client.
var desktopVars = map[string]bool{
	"WAYLAND_DISPLAY": true, "DISPLAY": true, "XAUTHORITY": true,
	"DBUS_SESSION_BUS_ADDRESS": true, "XDG_CURRENT_DESKTOP": true,
}

// localShellBase is the base of a local start's shell environment: e's
// login and desktop variables only, with PATH stdPath (server.md §2.5)
// [D: Dan, 2026-12-14]. Over ssh the base is sshd's clean login set. A
// local start has the starting terminal's instead: TERM_PROGRAM, KITTY_*,
// TMUX, a dev shell's PATH, and so on, which are false for every later
// client of the session. tmux keeps the first client's environment for
// the same reason, and updates only a short list (tmux(1),
// update-environment).
func localShellBase(e userenv.Environ) userenv.Environ {
	var out []string
	for _, kv := range e.List() {
		name, _, _ := strings.Cut(kv, "=")
		if loginVars[name] || desktopVars[name] || strings.HasPrefix(name, "XDG_SESSION_") {
			out = append(out, kv)
		}
	}
	return userenv.New(append(out, "PATH="+stdPath))
}
