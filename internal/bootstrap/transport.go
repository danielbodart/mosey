package bootstrap

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"

	"github.com/danielbodart/mosey/internal/sshconfig"
)

// ExecCmd is a Cmd that is a process: a local server (§2.2). The
// *exec.Cmd is open for tests and messages.
type ExecCmd struct{ *exec.Cmd }

var _ Cmd = (*ExecCmd)(nil)

func (c *ExecCmd) SetStdio(stdin io.Reader, stdout, stderr io.Writer) {
	c.Stdin, c.Stdout, c.Stderr = stdin, stdout, stderr
}

func (c *ExecCmd) Signal(sig os.Signal) error {
	if c.Process == nil {
		return errors.New("not started")
	}
	return c.Process.Signal(sig)
}

// Pid is the process's, or 0 before Start.
func (c *ExecCmd) Pid() int {
	if c.Process == nil {
		return 0
	}
	return c.Process.Pid
}

// Name is the program's path, as the client's messages named it before
// the seam.
func (c *ExecCmd) Name() string { return c.Path }

// Transport is how a bootstrap reaches the host: mosey's own SSH (D6,
// ssh.md §2.3). Resolve reads the user's ssh config into the typed
// sshconfig.Resolved, which the client and Exec use as it is. Exec runs
// one remote command.
//
// bootstrap only declares the interface. internal/sshclient implements
// it, so bootstrap imports no SSH library and the DAG stays a DAG
// (architecture.md §1). The client's tests give their own Transport,
// which runs the remote command with /bin/sh.
type Transport interface {
	Resolve(ctx context.Context, dest string, o SSHOptions) (sshconfig.Resolved, error)
	Exec(ctx context.Context, c sshconfig.Resolved, r ExecRequest) Cmd
}

// Jumper is a Transport that can carry its runs through a jump host
// (jump.md §7.1). Through returns the same Transport with each run's
// connection made by dial, in place of a TCP dial or a ProxyCommand: dial
// opens a byte stream to the host and port, which A connects. The host
// key check does not change (G21 (4)). mosey's own SSH is one; the client
// asks for it only when the config names a jump host.
type Jumper interface {
	Through(dial func(ctx context.Context, host string, port uint16) (net.Conn, error)) Transport
}

// ErrNoAgentAnswer is a SessionBind (ssh.md §6.5) on a run that ended
// before the agent request had its reply. The run's own failure says
// what went wrong, so the client says nothing more about the agent.
var ErrNoAgentAnswer = errors.New("the run ended before the agent request had its reply")

// ExecRequest is what the bootstrap asks the far side to run (ssh.md
// §2.3).
type ExecRequest struct {
	// Remote is the command for the exec request: SSH.RemoteCommand() or
	// the upload's command (§4.1, §4.7.6).
	Remote string
	// ForwardAgent asks for auth-agent-req@openssh.com (ssh.md §6.4).
	ForwardAgent bool
	// Batch is R3's reconnect: nothing may ask the user (§9.2.2).
	Batch bool
}

// Cmd is one run of a remote command, with the shape of the parts of
// *exec.Cmd that the client uses (ssh.md §2.3).
type Cmd interface {
	// SetStdio sets the streams; call it before Start. A nil stream is
	// empty input, or output that is dropped, as in *exec.Cmd.
	SetStdio(stdin io.Reader, stdout, stderr io.Writer)
	Start() error
	// Wait returns nil, or an error with ExitCode() int, as
	// *exec.ExitError has, so ExitStatus reads it.
	Wait() error
	Run() error
	// Signal ends the run; os.Kill is a kill.
	Signal(os.Signal) error
	// Pid is the process, or 0 for a run in this process: mosey's own
	// SSH.
	Pid() int
	// Name is for messages: "ssh", or "mosey's ssh".
	Name() string
}
