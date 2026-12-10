package client

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// shSSH stands in for mosey's own SSH, the bootstrap.Transport. Resolve
// gives config, or fails as a bad ssh config does if bad is set. Exec
// runs the remote command on this machine with /bin/sh as the login
// shell, with env added to the environment, as sshd would run it. So the
// real §4.1 remote command runs against whatever server the test puts in
// dir. Each run appends its remote command to dir/remote, one line,
// "batch" or "ask" to dir/batch, and "agent" or "no agent" to dir/agent.
type shSSH struct {
	dir    string
	config sshconfig.Resolved
	bad    bool
	env    []string
}

var _ bootstrap.Transport = (*shSSH)(nil)

func (s *shSSH) Resolve(context.Context, string, bootstrap.SSHOptions) (sshconfig.Resolved, error) {
	if s.bad {
		err := errors.New("line 1: no such keyword")
		return sshconfig.Resolved{}, &bootstrap.ResolveError{Stderr: []byte("mosey: " + err.Error() + "\n"), Err: err}
	}
	return s.config, nil
}

func (s *shSSH) Exec(ctx context.Context, _ sshconfig.Resolved, r bootstrap.ExecRequest) bootstrap.Cmd {
	appendLine(filepath.Join(s.dir, "remote"), r.Remote)
	batch := "ask"
	if r.Batch {
		batch = "batch"
	}
	appendLine(filepath.Join(s.dir, "batch"), batch)
	agent := "no agent"
	if r.ForwardAgent {
		agent = "agent"
	}
	appendLine(filepath.Join(s.dir, "agent"), agent)
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", r.Remote)
	cmd.Env = append(os.Environ(), s.env...)
	cmd.WaitDelay = time.Second
	return &bootstrap.ExecCmd{Cmd: cmd}
}

// runs is what dir/name recorded, one entry for each run.
func (s *shSSH) runs(name string) []string {
	b, _ := os.ReadFile(filepath.Join(s.dir, name))
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(line + "\n")
}

// fakeSSH is an shSSH that records into dir, resolves config, or fails to
// resolve if bad, and gives the far side SSH_CONNECTION as sshd sets it.
func fakeSSH(t *testing.T, dir string, config sshconfig.Resolved, bad bool) *shSSH {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	return &shSSH{dir: dir, config: config, bad: bad, env: []string{"SSH_CONNECTION=127.0.0.1 40000 127.0.0.1 22"}}
}

// fakeServer writes a `mosey` stand-in that saves its stdin, writes what
// the test says to stdout and stderr, and exits with status.
func fakeServer(t *testing.T, dir string, stdout, stderr []byte, status string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "out"), stdout, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "err"), stderr, 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$1\" = --serve ] || exit 9\ncat > '" + dir + "/stdin'\ncat '" + dir + "/err' >&2\ncat '" + dir + "/out'\nexit " + status + "\n"
	path := filepath.Join(dir, "mosey")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func testLine() bootstrap.ClientLine {
	return bootstrap.ClientLine{
		Cols:   80,
		Rows:   24,
		Env:    map[string]string{"TERM": "xterm"},
		Dir:    "src/my project",
		Public: bytes.Repeat([]byte{5}, bootstrap.PublicKeySize),
	}
}

func credLine() []byte {
	return bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{
		Port:   60001,
		Name:   "work",
		Public: bytes.Repeat([]byte{6}, bootstrap.PublicKeySize),
	})
}

type run struct {
	dir    string
	stderr bytes.Buffer
	logged bytes.Buffer
	line   bootstrap.CredentialLine
	err    error
}

func bootstrapWith(t *testing.T, config sshconfig.Resolved, badConfig bool, server string, stdout, stderr []byte, status string) *run {
	t.Helper()
	r := &run{dir: t.TempDir()}
	ssh := fakeSSH(t, r.dir, config, badConfig)
	if server == "" {
		server = fakeServer(t, r.dir, stdout, stderr, status)
	}
	b := &spawn{
		ssh:    bootstrap.SSH{Transport: ssh, Destination: "far", Server: server},
		line:   testLine(),
		stderr: &r.stderr,
		log:    slog.New(slog.NewTextHandler(&r.logged, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	r.line, _, r.err = b.run(context.Background())
	return r
}

func TestTheLinesAreExchangedThroughSSH(t *testing.T) {
	noise := []byte("Welcome!\n\x1b]0;owned\x07\n")
	r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, false, "", append(noise, credLine()...), []byte("rc says hi\x1b[2J\n"), "0")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.line.Port != 60001 {
		t.Errorf("line %+v", r.line)
	}
	stdin, err := os.ReadFile(filepath.Join(r.dir, "stdin"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := bootstrap.ParseClientLine(stdin); err != nil || got.Cols != 80 || got.Env["TERM"] != "xterm" || got.Dir != "src/my project" {
		t.Errorf("the server read %q: %v", stdin, err)
	}
	server := filepath.Join(r.dir, "mosey")
	if got := (&shSSH{dir: r.dir}).runs("remote"); len(got) != 1 || got[0] != "exec /bin/sh -c 'exec "+server+" --serve'" {
		t.Errorf("ssh ran %q", got)
	}
	// ssh's stderr reached the user, filtered; nothing from stdout did.
	if !strings.Contains(r.stderr.String(), `rc says hi\x1b[2J`) || strings.Contains(r.stderr.String(), "\x1b") {
		t.Errorf("stderr %q", r.stderr.String())
	}
}

func TestAMissingServerIsReportedAsSuch(t *testing.T) {
	r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, false, "/nonexistent/mosey", nil, nil, "")
	var f *Failure
	if !errors.Is(r.err, bootstrap.ErrNoServer) || !errors.As(r.err, &f) ||
		f.Msg != "no mosey at /nonexistent/mosey on far: install it there or pass -remote" {
		t.Errorf("%v", r.err)
	}
}

func TestTheServersRefusalIsExplained(t *testing.T) {
	for line, want := range map[string]string{
		"MOSEY-ERROR 3 !code=version\n":                "far's mosey speaks protocol 3; this mosey speaks 1",
		"MOSEY-ERROR 1 !code=attach detail=2-1\n":      "the session on far speaks attach protocol 2; far's mosey speaks 1",
		"MOSEY-ERROR 1 !code=attach detail=2\n":        "the session on far speaks attach protocol 2, which far's mosey cannot attach",
		"MOSEY-ERROR 1 !code=line\n":                   "the server could not read this client's request: a bug, please report it",
		"MOSEY-ERROR 1 !code=unsupported detail=cmd\n": "far's mosey can't do cmd yet",
		"MOSEY-ERROR 1 !code=internal\n":               "the server failed to start (see above)",
		"MOSEY-ERROR 1 !code=platform detail=attach\n": "far cannot be a jump host on this platform yet",
		"MOSEY-ERROR 1 !code=dir\n":                    "src/my project is not a directory on far, so no session was started",
		"MOSEY-ERROR 1 !code=overloaded later=yes\n":   "the server refused: overloaded (see above)",
		"MOSEY-ERROR 1 !code=overloaded !later=yes\n":  "far sent a malformed mosey line",
		"MOSEY-CONNECT 1 nope\n":                       "far sent a malformed mosey line",
		"MOSEY-CONNECT 9 later\n":                      "far's mosey speaks protocol 9; this mosey speaks 1",
	} {
		r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, false, "", []byte(line), nil, "1")
		var f *Failure
		if !errors.As(r.err, &f) || f.Msg != want {
			t.Errorf("%q: %v", line, r.err)
		}
	}
}

func TestNoLineShowsWhatTheFarSideSaid(t *testing.T) {
	r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, false, "", []byte("oops: \x1b[31mbroken\n"), nil, "3")
	var f *Failure
	if !errors.As(r.err, &f) || f.Msg != "the remote mosey exited with status 3" {
		t.Errorf("%v", r.err)
	}
	if !strings.Contains(r.stderr.String(), `oops: \x1b[31mbroken`) {
		t.Errorf("stderr %q", r.stderr.String())
	}
}

func TestSSHFailingIsReportedAsSSHFailing(t *testing.T) {
	r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, false, "", nil, []byte("Permission denied\n"), "255")
	var f *Failure
	if !errors.As(r.err, &f) || f.Msg != "ssh to far failed" || !strings.Contains(r.stderr.String(), "Permission denied") {
		t.Errorf("%v; stderr %q", r.err, r.stderr.String())
	}
}

func TestABadSSHConfigStopsBeforeConnecting(t *testing.T) {
	r := bootstrapWith(t, sshconfig.Resolved{HostName: "far"}, true, "", credLine(), nil, "0")
	var f *Failure
	if !errors.As(r.err, &f) || f.Msg != "reading the ssh config for far failed" || !strings.Contains(r.stderr.String(), "no such keyword") {
		t.Errorf("%v; stderr %q", r.err, r.stderr.String())
	}
	if _, err := os.Stat(filepath.Join(r.dir, "remote")); err == nil {
		t.Error("the bootstrap ssh ran after reading the config failed")
	}
}

// After the line, ssh's stderr goes to the log and never to the terminal,
// which is about to belong to the session's screen (bootstrap.md §7.4).
func TestLateSSHOutputGoesOnlyToTheLog(t *testing.T) {
	dir := t.TempDir()
	ssh := fakeSSH(t, dir, sshconfig.Resolved{HostName: "far"}, false)
	script := "#!/bin/sh\ncat > /dev/null\ncat '" + dir + "/out'\nexec 1>&-\nsleep 0.2\necho 'late \x1b[2J news' >&2\n"
	if err := os.WriteFile(filepath.Join(dir, "out"), credLine(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mosey"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr, logged syncBuffer
	b := &spawn{
		ssh:    bootstrap.SSH{Transport: ssh, Destination: "far", Server: filepath.Join(dir, "mosey")},
		line:   testLine(),
		stderr: &stderr,
		log:    slog.New(slog.NewTextHandler(&logged, nil)),
	}
	if _, _, err := b.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The late line arrives when it arrives; the test's own timeout bounds
	// the wait (D18: no elapsed time is asserted).
	for !strings.Contains(logged.String(), "late") {
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(stderr.String(), "late") {
		t.Errorf("late output reached the terminal: %q", stderr.String())
	}
	if !strings.Contains(logged.String(), `late \\x1b[2J news`) {
		t.Errorf("late output not logged, filtered: %q", logged.String())
	}
}

// syncBuffer is a bytes.Buffer safe to write from one goroutine while
// another reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The terminal is marked remote with DESTINATION as typed, unless it is
// the word localhost in any case, this machine with no ssh (screen.md
// §8.8); anything that goes through ssh counts, as ssh would.
func TestOnlyLocalhostIsNotMarkedRemote(t *testing.T) {
	for dest, want := range map[string]string{
		"localhost":        "",
		"LocalHost":        "",
		"dan@blade":        "dan@blade",
		"blade":            "blade",
		"me@localhost":     "me@localhost",
		"127.0.0.1":        "127.0.0.1",
		"ssh://blade:2222": "ssh://blade:2222",
	} {
		if got := remoteMark(bootstrap.SSH{Destination: dest}); got != want {
			t.Errorf("%q: marked %q, want %q", dest, got, want)
		}
	}
}
