package app

import (
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// MOSEY_FROM is the client's alone: it decides the origin, and no
// session's shell, no ssh and no later mosey gets it (bootstrap.md
// §9.2.4).
func TestTheClientKeepsMoseyFromToItself(t *testing.T) {
	c := parseClientEnv(userenv.New([]string{"HOME=/h", bootstrap.FromVar + "=file://blade/x", "TERM=xterm-256color"}))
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
