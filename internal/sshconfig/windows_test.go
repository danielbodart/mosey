package sshconfig

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The Windows client reads the system files from %ProgramData%\ssh
// [M: OpenSSH_for_Windows_9.5p2, 2026-12-24; D: Dan, 2026-12-24].
func TestOSEnvTakesTheSystemFilesFromSystemDir(t *testing.T) {
	// The Windows rules join as this build's filepath does.
	dir := `C:\ProgramData\ssh`
	e := OSEnv(Env{SystemDir: dir, Windows: true})
	if e.System != filepath.Join(dir, "ssh_config") {
		t.Errorf("System = %q", e.System)
	}
	want := []string{filepath.Join(dir, "ssh_known_hosts"), filepath.Join(dir, "ssh_known_hosts2")}
	if !slices.Equal(e.GlobalKnownHosts, want) {
		t.Errorf("GlobalKnownHosts = %q", e.GlobalKnownHosts)
	}
	// The Unix rules join with /, on any OS.
	if e := OSEnv(Env{SystemDir: "/pd/ssh"}); e.System != "/pd/ssh/ssh_config" ||
		!slices.Equal(e.GlobalKnownHosts, []string{"/pd/ssh/ssh_known_hosts", "/pd/ssh/ssh_known_hosts2"}) {
		t.Errorf("unix: %q, %q", e.System, e.GlobalKnownHosts)
	}
	// The unix default is as before.
	if e := OSEnv(Env{}); e.System != "/etc/ssh/ssh_config" || e.GlobalKnownHosts != nil {
		t.Errorf("default: %q, %q", e.System, e.GlobalKnownHosts)
	}
	if e := OSEnv(Env{SystemDir: "/etc/ssh"}); e.System != "/etc/ssh/ssh_config" || e.GlobalKnownHosts != nil {
		t.Errorf("/etc/ssh: %q, %q", e.System, e.GlobalKnownHosts)
	}
}

func TestEnvGlobalKnownHostsIsTheDefaultOfGlobalKnownHostsFile(t *testing.T) {
	e := memEnv(nil)
	e.GlobalKnownHosts = []string{`C:\ProgramData\ssh/ssh_known_hosts`}
	r, err := Resolve(Request{Destination: "h"}, e)
	if err != nil || !slices.Equal(r.GlobalKnownHosts, e.GlobalKnownHosts) {
		t.Fatalf("got %q, %v", r.GlobalKnownHosts, err)
	}
	// The config still wins.
	r, err = Resolve(Request{Destination: "h", Args: []string{"-o", "GlobalKnownHostsFile=/g"}}, e)
	if err != nil || !slices.Equal(r.GlobalKnownHosts, []string{"/g"}) {
		t.Fatalf("got %q, %v", r.GlobalKnownHosts, err)
	}
}

// Home + "/.ssh/..." keeps the / as written: Win32-OpenSSH's ssh -G gives
// C:\Users\dan/.ssh/known_hosts [M: OpenSSH_for_Windows_9.5p2,
// 2026-12-24].
func TestOnWindowsTildeBackslashIsTheHomeToo(t *testing.T) {
	e := memEnv(nil)
	e.Home, e.Windows = `C:\Users\dan`, true
	r, err := Resolve(Request{Destination: "h", Args: []string{"-i", `~\.ssh\k`}}, e)
	if err != nil {
		t.Fatal(err)
	}
	if r.IdentityFiles[0] != `C:\Users\dan\.ssh\k` {
		t.Errorf("IdentityFile %q", r.IdentityFiles[0])
	}
	if r.UserKnownHosts[0] != `C:\Users\dan/.ssh/known_hosts` {
		t.Errorf("UserKnownHosts %q", r.UserKnownHosts[0])
	}
	e.Windows = false
	if _, err := Resolve(Request{Destination: "h", Args: []string{"-i", `~\.ssh\k`}}, e); err == nil || !strings.Contains(err.Error(), "expands only") {
		t.Errorf("off Windows ~\\ gave %v", err)
	}
}
