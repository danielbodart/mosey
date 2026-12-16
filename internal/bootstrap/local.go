package bootstrap

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// LocalDestination is the DESTINATION that is this machine, with no ssh
// (§2.2): the one word every user already reads as this machine, asked
// for by name so that a bare mosey starts nothing (Dan, 2026-11-16).
const LocalDestination = "localhost"

// Local says whether this is mosey localhost: a session on this machine,
// started with no ssh (§2.2). Only the word itself counts, in any case;
// 127.0.0.1, ::1 and me@localhost go through ssh like any other host, so
// the ssh path can still be run against this machine. With a jump host
// from the command line it is the jump host's own loopback, as in OpenSSH
// (§2.2, G21 (2)): mosey -J A localhost reaches a mosey on A.
func (s SSH) Local() bool {
	return strings.EqualFold(s.Destination, LocalDestination) && !s.Options.Jump
}

// checkLocal is Check for the local launcher (§2.2). The server path is
// run with no shell between, so it needs none of ValidServer's quoting
// rules; ssh's own options have no ssh to go to.
func (s SSH) checkLocal() error {
	if len(s.Options.Args) > 0 {
		return &UsageError{"mosey: ssh options have no use with " + LocalDestination + ", which runs without ssh"}
	}
	return s.checkRole()
}

// localHost is where a local client sends UDP when the server names no
// address (§2.2, §7.2): a spawner started with no SSH_CONNECTION
// advertises nothing, and every spawner binds the wildcard, which loopback
// reaches.
const localHost = "127.0.0.1"

// LocalConfig stands in for the ssh config when there is no ssh (§2.2):
// HostName, for §7.2's fallback, so ChooseAddr takes a loopback address
// the server names and otherwise uses localHost; and MoseyForwardUI
// allow. A local session's programs are this user's on this machine,
// which can show windows on the desktop already, and no ssh config is
// read for it (ui.md §3.4) [D: Claude, 2026-12-16].
func LocalConfig() sshconfig.Resolved {
	return sshconfig.Resolved{HostName: localHost, ForwardUI: sshconfig.ForwardUIAllow}
}

// localEnvDrop is what the local launcher does not inherit from the client
// (§2.2): the marks of an ssh login, which this is not. A client that runs
// inside an ssh session would otherwise have the spawner bind only the
// address that login came in on (SSH_CONNECTION, server.md §2.2), so a
// later client on another network could not reach the session; and the
// client's own agent is not one that sshd forwarded, so a local session
// has no ssh bind for it.
var localEnvDrop = []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY", "SSH_AUTH_SOCK"}

// localCommand is the local launcher (§2.2): Server, or this very binary
// (Self.Path, from the os.Executable that main read), run as the launcher
// or a role, with the client's environment less localEnvDrop. The session it starts is one of this user's sessions on
// this machine like any other: the same spawner and attach sockets, so
// -list shows it and a client over ssh from elsewhere can take it.
func (s SSH) localCommand(ctx context.Context) *exec.Cmd {
	path := s.Server
	if path == "" {
		path = s.Self.Path
	}
	cmd := exec.CommandContext(ctx, path, strings.Fields(s.flag())...)
	if path == "" {
		// Start returns it: there is no binary to run.
		cmd.Err = errors.New("this mosey's own file is not known")
	}
	s.Self.Prepare(cmd)
	cmd.WaitDelay = time.Second
	cmd.Env = localEnv(s.Environ)
	return cmd
}

// localEnv is environ less localEnvDrop.
func localEnv(environ userenv.Environ) []string {
	return environ.Without(localEnvDrop...).List()
}
