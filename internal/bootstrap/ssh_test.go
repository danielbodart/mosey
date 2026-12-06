package bootstrap

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/sshconfig"
)

func TestDestinationAndRemoteAreChecked(t *testing.T) {
	good := SSH{Destination: "me@far", Server: "mosey"}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"-oProxyCommand=x", "a b", "a\tb", "a\x7fb", "a\nb", strings.Repeat("h", 1025)} {
		s := good
		s.Destination = d
		var u *UsageError
		if err := s.Check(); !errors.As(err, &u) {
			t.Errorf("destination %q: %v", d, err)
		}
	}
	for _, r := range []string{"mosey", "/usr/local/bin/mosey", "~/.local/bin/0.1+x/mosey", "bin/mosey-1.0_rc"} {
		if !ValidServer(r) {
			t.Errorf("%q refused", r)
		}
	}
	for _, r := range []string{"", "~/", "~", "-mosey", "~/-x", "mo sey", "mosey;rm", "$HOME/mosey", "'mosey'", "~user/mosey", "a\\b", strings.Repeat("m", 257)} {
		if ValidServer(r) {
			t.Errorf("%q accepted", r)
		}
	}
}

// The remote command gives /bin/sh's exit status for a missing or
// unrunnable server whatever the login shell (§4.1), and leaves ~/ for the
// remote sh to expand. Each shell that is installed is tried as sshd would
// run it: SHELL -c COMMAND.
func TestTheRemoteCommandExitsAsShSaysUnderEveryShell(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "notexec"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "mosey"), []byte("#!/bin/sh\necho \"served $1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// POSIX says 127 for a missing file, and dash and bash 5 say so. macOS's
	// /bin/sh is bash 3.2, whose exec says 126 for it [M dan-mac, macOS
	// 15.7]. The client takes 126 and 127 alike as no server (§4.2), so
	// what matters is that the login shell does not change /bin/sh's status.
	missing := ExitStatus(exec.Command("/bin/sh", "-c", "exec "+filepath.Join(home, "nothing-here")).Run())
	if missing != 127 && missing != 126 {
		t.Fatalf("/bin/sh exits %d for a missing file, not 126 or 127", missing)
	}
	ran := 0
	for _, shell := range []string{"sh", "bash", "zsh", "fish", "tcsh", "nu"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		ran++
		for _, c := range []struct {
			server string
			status int
			out    string
		}{
			{"~/nothing-here", missing, ""},
			{"~/notexec", 126, ""},
			{"~/mosey", 0, "served --serve\n"},
		} {
			cmd := exec.Command(path, "-c", SSH{Server: c.server}.RemoteCommand())
			cmd.Env = []string{"HOME=" + home, "PATH=" + remotePath(t)}
			cmd.Dir = home
			out, err := cmd.Output()
			if got := ExitStatus(err); got != c.status || string(out) != c.out {
				t.Errorf("%s with %s: status %d, out %q; want %d, %q", shell, c.server, got, out, c.status, c.out)
			}
		}
	}
	if ran == 0 {
		t.Skip("no shell found")
	}
}

// execOf is the local launcher's *exec.Cmd behind a Cmd, for the tests
// that read its argv.
func execOf(c Cmd) *exec.Cmd { return c.(*ExecCmd).Cmd }

// recorder is a Transport that records what the bootstrap asks of it.
type recorder struct {
	dest string
	opts SSHOptions
	reqs []ExecRequest
}

func (r *recorder) Resolve(_ context.Context, dest string, o SSHOptions) (sshconfig.Resolved, error) {
	r.dest, r.opts = dest, o
	return sshconfig.Resolved{HostName: "192.0.2.7"}, nil
}

func (r *recorder) Exec(_ context.Context, _ sshconfig.Resolved, req ExecRequest) Cmd {
	r.reqs = append(r.reqs, req)
	return &ExecCmd{exec.Command("true")}
}

// Resolve asks the Transport with the destination as typed, the user's
// options and the agent flag (ssh.md §2.3).
func TestResolvePassesTheUsersOptionsAndAgentFlagToTheTransport(t *testing.T) {
	r := &recorder{}
	s := SSH{Destination: "me@far", Server: "mosey", Options: SSHOptions{Args: []string{"-p", "22"}, Agent: 'a'}, Transport: r}
	c, err := s.Resolve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.dest != "me@far" || !slices.Equal(r.opts.Args, []string{"-p", "22"}) || r.opts.Agent != 'a' || c.HostName != "192.0.2.7" {
		t.Errorf("resolved %q %+v: %v", r.dest, r.opts, c)
	}
}

// A remote destination with no Transport cannot be resolved, so nothing
// runs.
func TestARemoteDestinationNeedsATransport(t *testing.T) {
	_, err := SSH{Destination: "far", Server: "mosey"}.Resolve(context.Background())
	var re *ResolveError
	if !errors.As(err, &re) {
		t.Errorf("%v", err)
	}
}

// The bootstrap and the upload run their remote commands through the
// Transport (§4.1, §4.7.6), with R3's batch flag. Only the bootstrap may
// ask for the agent.
func TestTheBootstrapAndTheUploadRunThroughTheTransport(t *testing.T) {
	r := &recorder{}
	s := SSH{Destination: "far", Server: "~/.local/bin/dev/mosey", Batch: true, ForwardAgent: true, Transport: r}
	s.Command(context.Background(), sshconfig.Resolved{})
	s.UploadCommand(context.Background(), sshconfig.Resolved{}, [32]byte{}, 10)
	if len(r.reqs) != 2 {
		t.Fatalf("%d runs", len(r.reqs))
	}
	boot, up := r.reqs[0], r.reqs[1]
	if boot != (ExecRequest{Remote: "exec /bin/sh -c 'exec ~/.local/bin/dev/mosey --serve'", ForwardAgent: true, Batch: true}) {
		t.Errorf("bootstrap %+v", boot)
	}
	if up.ForwardAgent || !up.Batch || !strings.Contains(up.Remote, "--serve=install "+strings.Repeat("0", 64)+" 10 ") {
		t.Errorf("upload %+v", up)
	}
}
