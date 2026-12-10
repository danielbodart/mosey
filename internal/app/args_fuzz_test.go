package app

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// FuzzParseArgs reads any command line, from any origin. A rejected line
// is a usage error and gives the zero cli, so nothing of it is acted on;
// an accepted one is the same each time, and one that starts something
// names a destination that bootstrap.SSH.Check takes, with at most one of
// -s, -new, -list and -kill, and a -dir, -type and command the client
// line can carry. Through a jump host, localhost is not this machine, and
// a -J or a ProxyJump always has a DESTINATION of the user's (bootstrap.md §2, §2.2).
func FuzzParseArgs(f *testing.F) {
	for _, s := range []string{
		"far", "-A\x00--\x00-p2222\x00-l\x00me\x00far", "-s\x00work\x00far\x00echo hi",
		"-new\x00-dir\x00src\x00-type\x00make", "-list", "-kill\x00old", "-completion\x00zsh",
		"-version", "-h", "-upload\x00maybe\x00far", "-predict\x00always", "-close-if-idle",
		"--\x00-J\x00j\x00far", "localhost\x00top", "-J\x00a\x00localhost", "-J\x00a",
		"-J\x00a\x00--\x00-o\x00ProxyCommand=x\x00far", "--\x00-o\x00ProxyCommand=x\x00-J\x00a\x00far", "--\x00-o\x00ProxyJump=a",
	} {
		f.Add(s, "/home/u", "", false)
	}
	f.Add("", "/home/u", "file://blade/home/u/src", true)
	f.Add("-list", "", "file://blade/x", true)
	f.Fuzz(func(t *testing.T, joined, wd, from string, leader bool) {
		var args []string
		if joined != "" {
			args = strings.Split(joined, "\x00")
		}
		// The origin as currentOrigin makes it: a wd it could not send is
		// none.
		if !filepath.IsAbs(wd) || !bootstrap.ValidDir(wd) {
			wd = ""
		}
		o := origin{wd: wd, from: from, leader: leader, hostname: "desk"}
		c, err := parseArgs(args, o)
		again, err2 := parseArgs(args, o)
		if (err == nil) != (err2 == nil) || !reflect.DeepEqual(c, again) {
			t.Fatalf("%q: two parses differ: %+v %v, %+v %v", args, c, err, again, err2)
		}
		if err != nil {
			var u *bootstrap.UsageError
			if !errors.As(err, &u) {
				t.Fatalf("%q: %v is not a usage error", args, err)
			}
			if !reflect.DeepEqual(c, cli{}) {
				t.Fatalf("%q: rejected, but gave %+v", args, c)
			}
			return
		}
		if c.help || c.showVersion || c.completion != "" {
			return
		}
		if err := c.ssh.Check(); err != nil {
			t.Fatalf("%q: accepted, but %v", args, err)
		}
		if n := btoi(c.attach == bootstrap.AttachName) + btoi(c.attach == bootstrap.AttachNew) + btoi(c.list) + btoi(c.kill != ""); n > 1 {
			t.Fatalf("%q: %d of -s, -new, -list and -kill", args, n)
		}
		if c.dir != "" && !bootstrap.ValidDir(c.dir) || c.typ != "" && !bootstrap.ValidType(c.typ) || c.command != "" && !bootstrap.ValidCommand(c.command) {
			t.Fatalf("%q: dir %q, type %q, command %q", args, c.dir, c.typ, c.command)
		}
		if c.ssh.Options.Jump && c.ssh.Local() {
			t.Fatalf("%q: a jump host to this machine", args)
		}
		if (c.ssh.Options.Jump || c.ssh.Options.HasJ()) && !slices.Contains(args, c.ssh.Destination) {
			t.Fatalf("%q: -J to %q, which the user did not give", args, c.ssh.Destination)
		}
		if c.closeIfIdle && !c.ssh.Local() {
			t.Fatalf("%q: -close-if-idle for %s", args, c.ssh.Destination)
		}
	})
}
