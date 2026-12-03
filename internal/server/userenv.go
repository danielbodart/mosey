package server

import (
	"net/netip"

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
	// Reached is where the client's ssh reached this host.
	Reached Reached
	// UID is this user's id, as main read it. It names the sessions
	// directory (sessionsDir) and finds the passwd entry (shellAndHome).
	UID int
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

// Reached is the address the client is told to send to and the one the
// spawner's socket binds, from SSH_CONNECTION (server.md §2.2). Either
// may be the zero Addr: advertise none, or bind the wildcard.
type Reached struct {
	Advertise, Bind netip.Addr
}

// ParseReached is the Reached that sshConnection, SSH_CONNECTION's
// "client port server port", gives (addresses).
func ParseReached(sshConnection string) Reached {
	a, b := addresses(sshConnection)
	return Reached{Advertise: a, Bind: b}
}
