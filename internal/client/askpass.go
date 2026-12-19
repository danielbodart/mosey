package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/danielbodart/mosey/internal/userenv"
)

// Askpass runs the user's askpass program for a prompt, as ssh does
// (ssh.md §4.3.4) [ssh: ssh(1); checked black-box, OpenSSH 10.6p2]: the
// program that $SSH_ASKPASS names, with the prompt as its only argument,
// no shell, stdin from /dev/null, and the client's environment.
type Askpass struct {
	Program string
	// Environ is the client's environment, as main read it.
	Environ userenv.Environ
}

// UseAskpass says whether a prompt goes to the askpass program, by ssh's
// rules (ssh.md §4.3.4) [ssh: checked black-box]: never with no program
// or with never; always with force; with prefer, when there is a
// display; else only when there is no terminal and there is a display.
// terminal says that the frontend has a terminal to ask on.
func UseAskpass(a userenv.Askpass, terminal bool) bool {
	switch {
	case a.Program == "" || a.Require == "never":
		return false
	case a.Require == "force":
		return true
	case a.Require == "prefer":
		return a.Display
	}
	return a.Display && !terminal
}

// Passphrase runs the program and gives the first line of its stdout,
// at most MaxSecret bytes, without its end. The read buffer is zeroed;
// the caller zeroes the passphrase. A program that exits with a status
// other than 0 gives an empty passphrase, which declines the key.
func (a Askpass) Passphrase(ctx context.Context, prompt string) ([]byte, error) {
	line, ok, err := a.run(ctx, prompt, false)
	if err != nil || !ok {
		clear(line)
		if err != nil {
			return nil, err
		}
		return []byte{}, nil
	}
	return line, nil
}

// Confirm puts AddKeysToAgent's ask question with SSH_ASKPASS_PROMPT=
// confirm, and agrees as ssh does [ssh: checked black-box]: an exit
// status of 0 with an empty answer or yes, in any case. y, no and any
// other status do not.
func (a Askpass) Confirm(ctx context.Context, question string) (bool, error) {
	line, ok, err := a.run(ctx, question, true)
	defer clear(line)
	if err != nil || !ok {
		return false, err
	}
	return len(line) == 0 || strings.EqualFold(string(line), "yes"), nil
}

// run runs the program, and gives the first line of its stdout and
// whether it exited 0. An error is a program that could not run, or
// whose line is over MaxSecret bytes.
func (a Askpass) run(ctx context.Context, prompt string, confirm bool) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, a.Program, prompt)
	cmd.Env = a.Environ.List()
	if confirm {
		cmd.Env = append(a.Environ.Without("SSH_ASKPASS_PROMPT").List(), "SSH_ASKPASS_PROMPT=confirm")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, fmt.Errorf("running SSH_ASKPASS %s: %w", a.Program, err)
	}
	line, rerr := readLine(out, MaxSecret)
	// The rest of the output is not read: drop it, so the program never
	// waits on a full pipe.
	io.Copy(io.Discard, out)
	werr := cmd.Wait()
	if ctx.Err() != nil {
		clear(line)
		return nil, false, ctx.Err()
	}
	if rerr != nil && !errors.Is(rerr, io.EOF) {
		clear(line)
		return nil, false, fmt.Errorf("SSH_ASKPASS %s: %w", a.Program, rerr)
	}
	var exit *exec.ExitError
	if errors.As(werr, &exit) {
		return line, false, nil
	}
	if werr != nil {
		clear(line)
		return nil, false, fmt.Errorf("SSH_ASKPASS %s: %w", a.Program, werr)
	}
	return bytes.TrimSuffix(line, []byte{'\r'}), true, nil
}
