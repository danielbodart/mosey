package server

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/startup"
)

// A jump session (server.md §2.12) is the spawner and proto alone: no pty,
// no emu and no shell, and no attach socket, so -list does not see it. The
// launcher's line goes to the spawner as it is, and the credential line
// names the session jump. The stand-in proto (fakeJumpProto) checks that
// Start came with the UDP socket alone, so with no pty master, and that
// nothing else follows. The spawner is not dumpable, so its fds cannot be
// read from /proc: the Start it sent is the evidence.
func TestAJumpSessionHasNoPtyNoEmuAndNoShell(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Cleanup(func() { killSpawner(t, state) })
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: oneShotKey(t),
	})
	var stdout, stderr bytes.Buffer
	l := &Launcher{
		Stdin: bytes.NewReader(line), Stdout: &stdout, Stderr: &stderr,
		Self: startup.Process{Path: self},
		Env: envOf(
			"PATH="+os.Getenv("PATH"),
			"HOME="+home,
			"XDG_STATE_HOME="+state,
			"XDG_RUNTIME_DIR="+runtimeDir(t),
			"SHELL=/bin/sh",
			"SSH_CONNECTION=127.0.0.1 40000 127.0.0.1 22",
		),
	}
	l.sessions = testSessionsDir(l.Env.Dirs)
	if err := l.Run(context.Background()); err != nil {
		t.Fatalf("the launcher: %v\nstderr: %s\nlog:\n%s", err, stderr.String(), sessionLog(state))
	}
	cl, err := bootstrap.ParseCredentialLine(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout %q: %v", stdout.String(), err)
	}
	if cl.Name != "jump" {
		t.Errorf("the session is named %q, not jump", cl.Name)
	}

	m := jumpProtoWaiting.FindStringSubmatch(waitForLog(t, logPath(state), jumpProtoWaiting.MatchString))
	protoPid, _ := strconv.Atoi(m[1])
	spawner := spawnerPid.FindStringSubmatch(sessionLog(state))
	pid, _ := strconv.Atoi(spawner[1])
	kids := childrenOf(t, pid)
	if len(kids) != 1 || kids[protoPid] != "--serve=proto" {
		t.Errorf("the spawner's children are %v, not proto %d alone", kids, protoPid)
	}
	// No attach socket: a listing finds nothing, and the sessions
	// directory holds no session of it.
	if live := liveSessions(l.sessionsDir()); len(live) != 0 {
		for _, s := range live {
			s.f.Close()
		}
		t.Errorf("%d session(s) listed", len(live))
	}
	if entries, _ := os.ReadDir(l.sessionsDir()); len(entries) != 0 {
		t.Errorf("the sessions directory holds %v", entries)
	}

	if err := syscall.Kill(protoPid, syscall.SIGUSR1); err != nil {
		t.Fatalf("telling the stand-in proto to go on: %v", err)
	}
	log := waitForLog(t, logPath(state), func(s string) bool { return strings.Contains(s, "session ended") })
	if !strings.Contains(log, "exit code 6 nothing from the spawner") {
		t.Errorf("the session did not end with JumpEnded, or the spawner sent proto something:\n%s", log)
	}
	for _, bad := range []string{"emu pid=", "shell started", "attach socket", "agent socket"} {
		if strings.Contains(log, bad) {
			t.Errorf("the log says %q:\n%s", bad, log)
		}
	}
}
