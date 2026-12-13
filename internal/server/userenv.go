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
	// the spawner, the base of the login shell's (shellEnv), busctl's,
	// and in a soak build the knobs a role is given (roleEnv).
	Environ userenv.Environ
	// Dirs say where the sessions (sessionsDir) and the logs (logDir)
	// are, and the home the shell starts in.
	Dirs userenv.Dirs
	// Login is the user's name (for logind's linger mark) and shell.
	Login userenv.Login
	// Path is PATH, which hopDir reads for a mosey of the host's own.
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
	return Env{
		Environ: e,
		Dirs:    userenv.ParseDirs(e),
		Login:   userenv.ParseLogin(e),
		Path:    userenv.ParseSearchPath(e),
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
