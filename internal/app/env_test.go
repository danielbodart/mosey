package app

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// MOSEY_FROM is the client's alone: it decides the origin, and no
// session's shell, no ssh and no later mosey gets it (bootstrap.md
// §9.2.4).
func TestTheClientKeepsMoseyFromToItself(t *testing.T) {
	// The Unix rules, whatever OS runs the test: HOME is the home there.
	c := parseClientEnv(userenv.NewFor([]string{"HOME=/h", bootstrap.FromVar + "=file://blade/x", "TERM=xterm-256color"}, "linux"))
	if c.from != "file://blade/x" {
		t.Errorf("from %q", c.from)
	}
	if _, ok := c.environ.Lookup(bootstrap.FromVar); ok {
		t.Error("MOSEY_FROM is passed on")
	}
	if c.environ.Get("HOME") != "/h" || c.dirs.Home != "/h" || c.sshHome != "/h" {
		t.Errorf("%+v", c)
	}
	if c.lineEnv["TERM"] != "xterm-256color" || !c.caps.Colors256 {
		t.Errorf("line env %v, capabilities %+v", c.lineEnv, c.caps)
	}
}

// ssh's default User is the user database's name, as ssh takes it, and
// $USER only when the database has none (ssh.md §3.2). %i, %l and %L
// come from the uid and the name main read.
func TestTheSSHEnvTakesTheHostFactsMainRead(t *testing.T) {
	ce := parseClientEnv(userenv.NewFor([]string{"HOME=/h", "USER=envname"}, "linux"))
	e := sshEnv(ce, userenv.Host{Name: "desk.example", UID: 1000, User: "dbname"})
	if e.Home != "/h" || e.LocalUser != "dbname" || e.UID != "1000" || e.LocalHost != "desk.example" {
		t.Errorf("%+v", e)
	}
	if e := sshEnv(ce, userenv.Host{UID: 1000}); e.LocalUser != "envname" || e.LocalHost != "" {
		t.Errorf("with no database name: %+v", e)
	}
	if v, ok := sshEnv(ce, userenv.Host{}).LookupEnv("USER"); !ok || v != "envname" {
		t.Error("${VAR} is not looked up in the environment main read")
	}
}

// The origin's directory is the one main read, when it can be sent as a
// dir (bootstrap.md §9.2.4), and its host name is the one main read.
func TestTheOriginIsTheHostFactsMainRead(t *testing.T) {
	o := newOrigin("file://blade/x", userenv.Host{Name: "desk", Dir: "/home/u/x"})
	if o.wd != "/home/u/x" || o.hostname != "desk" || o.from != "file://blade/x" {
		t.Errorf("%+v", o)
	}
	for _, dir := range []string{"", "relative/x"} {
		if o := newOrigin("", userenv.Host{Dir: dir}); o.wd != "" {
			t.Errorf("dir %q gives wd %q", dir, o.wd)
		}
	}
}

// On Windows the system ssh files are in %ProgramData%\ssh
// [M: OpenSSH_for_Windows_9.5p2, 2026-12-24].
func TestTheSSHEnvTakesTheSystemDirectoryFromTheDirs(t *testing.T) {
	ce := parseClientEnv(userenv.NewFor([]string{`USERPROFILE=C:\Users\dan`, `ProgramData=C:\ProgramData`}, "windows"))
	if e := sshEnv(ce, userenv.Host{}); e.SystemDir != `C:\ProgramData\ssh` || e.Home != `C:\Users\dan` {
		t.Errorf("%+v", e)
	}
	if e := sshEnv(parseClientEnv(userenv.NewFor([]string{"HOME=/h"}, "linux")), userenv.Host{}); e.SystemDir != "/etc/ssh" {
		t.Errorf("%+v", e)
	}
}

// The OS of the environment gives the Windows path rules, as it gives
// the system directory: ~\ is the home there, and only there.
func TestTheSSHEnvTakesTheWindowsRulesFromTheEnvironsOS(t *testing.T) {
	req := sshconfig.Request{Destination: "h", Args: []string{"-i", `~\.ssh\k`}}
	e := SSHEnv(userenv.NewFor([]string{`USERPROFILE=C:\Users\dan`, `ProgramData=C:\ProgramData`}, "windows"), userenv.Host{User: "dan"})
	r, err := sshconfig.Resolve(req, e)
	if err != nil || r.IdentityFiles[0] != `C:\Users\dan\.ssh\k` {
		t.Errorf("%q %v", r.IdentityFiles, err)
	}
	e = SSHEnv(userenv.NewFor([]string{"HOME=" + t.TempDir()}, "linux"), userenv.Host{User: "dan"})
	if _, err := sshconfig.Resolve(req, e); err == nil || !strings.Contains(err.Error(), "expands only") {
		t.Error("~\\ is the home on linux")
	}
}

// The server's shell gets a TERM from a Windows console, which sets
// none (render.ConsoleTERM). The line gets no COLORTERM and no LANG,
// and a TERM that is set stays as it is.
func TestAWindowsClientSendsTheConsolesTERM(t *testing.T) {
	c := parseClientEnv(userenv.NewFor([]string{`USERPROFILE=C:\Users\dan`}, "windows"))
	if c.lineEnv["TERM"] != "xterm-256color" || !c.caps.TrueColor || !c.caps.UTF8 {
		t.Errorf("line env %v, capabilities %+v", c.lineEnv, c.caps)
	}
	if _, ok := c.environ.Lookup("TERM"); ok {
		t.Error("the TERM default went into the environment of local programs")
	}
	if len(c.lineEnv) != 1 {
		t.Errorf("line env %v has more than TERM", c.lineEnv)
	}
	c = parseClientEnv(userenv.NewFor([]string{`USERPROFILE=C:\Users\dan`, "TERM=vt100"}, "windows"))
	if c.lineEnv["TERM"] != "vt100" {
		t.Errorf("line env %v", c.lineEnv)
	}
	if c := parseClientEnv(userenv.NewFor([]string{"HOME=/h"}, "linux")); len(c.lineEnv) != 0 {
		t.Errorf("linux line env %v", c.lineEnv)
	}
}
