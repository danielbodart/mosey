package server

import (
	"os/exec"

	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// shellRole is the role that starts the login shell: `mosey
// --serve=shell PATH ARGV...` sets every signal to its default action,
// clears the signal mask, and execs PATH with ARGV (GO8 in
// docs/plans/gui-and-platforms.md §8).
//
// Exec keeps a signal that is ignored and keeps the mask. bash starts a
// background job with SIGINT and SIGQUIT ignored, so a mosey started from
// one gave its shell an ignored SIGINT, and Ctrl+C did nothing. os/exec
// cannot reset either: the child of Go's fork gets back the signal mask
// the parent's runtime started with, and keeps each signal the runtime
// does not catch, such as an ignored SIGINT or SIGTSTP. So the spawner
// starts mosey once more, which resets both and execs the shell. The
// shell keeps the pid, the session and the controlling terminal. A
// signal's default action is fixed by POSIX, so this is the same on every
// system.
const shellRole = "shell"

// ExecShell is the shell role: args are PATH and then ARGV, and environ
// is the environment it was started with (shellEnv's), which the shell
// takes on. It returns only if it fails.
func ExecShell(args []string, environ userenv.Environ) error { return execShell(args, environ) }

// shellWrap is pty.Shell's Wrap: it starts the shell's command through
// the shell role of this very mosey. It is nil where the role cannot
// reset the signals; the shell then starts directly.
func shellWrap(self startup.Process) func(*exec.Cmd) {
	if !shellResets {
		return nil
	}
	return func(cmd *exec.Cmd) {
		inner := append([]string{cmd.Path}, cmd.Args...)
		w := selfCommand(self, "--serve="+shellRole)
		cmd.Path, cmd.Args = w.Path, append(w.Args, inner...)
	}
}
