package bootstrap

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// With localhost there is no ssh (§2.2): the server binary is run
// directly as the launcher or a role, with no shell to quote for, so a
// path with a space is fine.
func TestLocalhostRunsTheServerHereWithNoSSH(t *testing.T) {
	s := SSH{Destination: "localhost", Server: "/opt/my tools/mosey"}
	if !s.Local() || s.Probes() {
		t.Fatalf("Local %v, Probes %v", s.Local(), s.Probes())
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		role, arg string
		want      []string
	}{
		{"", "", []string{"/opt/my tools/mosey", "--serve"}},
		{RoleList, "", []string{"/opt/my tools/mosey", "--serve=list"}},
		{RoleKill, "work", []string{"/opt/my tools/mosey", "--serve=kill", "work"}},
	} {
		s.Role, s.RoleArg = c.role, c.arg
		if got := execOf(s.Command(context.Background(), sshconfig.Resolved{})); !slices.Equal(got.Args, c.want) || got.Path != c.want[0] {
			t.Errorf("role %q: %q at %q, want %q", c.role, got.Args, got.Path, c.want)
		}
	}
}

// Resolve reads no ssh config locally: the only thing the rest of the
// bootstrap needs from a config is §7.2's fallback host, which is
// loopback.
// A local session's programs are this user's on this machine, so it
// allows the UI (ui.md §3.4).
func TestALocalResolveNeedsNoSSHAndNamesLoopbackAndAllowsTheUI(t *testing.T) {
	c, err := SSH{Destination: "LOCALHOST"}.Resolve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, sshconfig.Resolved{HostName: "127.0.0.1", ForwardUI: sshconfig.ForwardUIAllow}) {
		t.Errorf("%v", c)
	}
}

// With no -remote the local launcher is this very binary, as main found
// it.
func TestALocalServerIsThisBinaryUnlessNamed(t *testing.T) {
	const exe = "/opt/mosey/mosey"
	s := SSH{Destination: "localhost", Self: startup.Process{Path: exe}}
	if got := execOf(s.Command(context.Background(), sshconfig.Resolved{})); got.Path != exe || got.Err != nil {
		t.Errorf("%q (%v), want %q", got.Path, got.Err, exe)
	}
}

// When main could not find this binary's file, there is nothing to run,
// and the command says so when it starts.
func TestALocalServerOfNoKnownFileDoesNotStart(t *testing.T) {
	if got := execOf((SSH{Destination: "localhost"}).Command(context.Background(), sshconfig.Resolved{})); got.Err == nil {
		t.Errorf("%q starts", got.Path)
	}
}

// The launcher is not an ssh login, so it does not see the marks of one
// the client may be running under: they would bind the session to that
// login's address, and take the client's own agent for a forwarded one.
func TestTheLocalLauncherDropsTheMarksOfAnSSHLogin(t *testing.T) {
	got := localEnv(userenv.New([]string{"HOME=/h", "SSH_CONNECTION=1 2 3 4", "SSH_CLIENT=1 2 3", "SSH_TTY=/dev/pts/1", "SSH_AUTH_SOCK=/a", "XDG_RUNTIME_DIR=/r", "SSH_AUTH_SOCKET=kept"}))
	if want := []string{"HOME=/h", "XDG_RUNTIME_DIR=/r", "SSH_AUTH_SOCKET=kept"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// ssh options have no ssh to go to, and a role is still checked.
func TestALocalCommandLineIsChecked(t *testing.T) {
	var u *UsageError
	if err := (SSH{Destination: "localhost", Options: SSHOptions{Args: []string{"-p", "1"}}}).Check(); !errors.As(err, &u) {
		t.Errorf("ssh options: %v", err)
	}
	if err := (SSH{Destination: "localhost", Role: RoleKill, RoleArg: "-x"}).Check(); !errors.As(err, &u) {
		t.Errorf("a bad session name: %v", err)
	}
}

// Only the word localhost, in any case, is this machine: an address, a
// user@ or a longer name goes through ssh, so the ssh path can be run
// against this machine too.
func TestOnlyTheWordLocalhostIsThisMachine(t *testing.T) {
	for _, d := range []string{"localhost", "Localhost", "LOCALHOST"} {
		if !(SSH{Destination: d}).Local() {
			t.Errorf("%q is not this machine", d)
		}
	}
	for _, d := range []string{"", "127.0.0.1", "::1", "me@localhost", "localhost.", "localhost:22", "ssh://localhost"} {
		if (SSH{Destination: d}).Local() {
			t.Errorf("%q is this machine", d)
		}
	}
	var u *UsageError
	if err := (SSH{}).Check(); !errors.As(err, &u) {
		t.Errorf("no destination: %v", err)
	}
}
