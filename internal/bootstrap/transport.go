package bootstrap

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

// ExecCmd is a Cmd that is a process: the system ssh, or a local server
// (§2.2). The *exec.Cmd is open for tests and messages.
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

// Transport is how a bootstrap reaches the host when it is not the system
// ssh: mosey's own SSH (plan §5, ssh.md §2.3). Resolve fills the same
// Config that `ssh -G` prints, with the same keywords, so ChooseAddr,
// AgentSocket and Pin work with no change. Exec runs one remote command.
//
// bootstrap only declares the interface. internal/sshclient implements
// it, so bootstrap imports no SSH library and the DAG stays a DAG
// (architecture.md §1).
type Transport interface {
	Resolve(ctx context.Context, dest string, o SSHOptions) (Config, error)
	Exec(ctx context.Context, c Config, r ExecRequest) Cmd
}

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
	// Pid is the ssh process for D25's capture, or 0 if there is none.
	Pid() int
	// Name is for messages: "ssh", or "mosey's ssh".
	Name() string
}
