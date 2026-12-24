package app

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// Where the OS runs no server (Windows), every command that means this
// machine is a usage error that asks for a HOST, and a HOST is not
// [D: Dan, 2026-12-24].
func TestWithoutLocalSessionsEveryCommandForThisMachineIsRefused(t *testing.T) {
	for _, args := range [][]string{
		{}, {"localhost"}, {"-new"}, {"-s", "work"}, {"-list"}, {"-kill", "work"}, {"-dir", "/x"},
	} {
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		u := refuseLocal(c, false)
		if u == nil || !strings.Contains(u.Msg, "Give a HOST") {
			t.Errorf("%q: %v", args, u)
		}
		if u := refuseLocal(c, true); u != nil {
			t.Errorf("%q with local sessions: %v", args, u)
		}
	}
	for _, args := range [][]string{{"blade"}, {"-new", "blade"}, {"-list", "blade"}, {"-J", "jump", "localhost"}} {
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		if u := refuseLocal(c, false); u != nil {
			t.Errorf("%q: %v", args, u)
		}
	}
}

func TestTheUsageWithoutLocalSessionsOffersNone(t *testing.T) {
	u := usageText(false)
	for _, local := range []string{"on this computer", "-close-if-idle", "  mosey -list        "} {
		if strings.Contains(u, local) {
			t.Errorf("the usage offers %q:\n%s", local, u)
		}
	}
	if !strings.Contains(u, "client only") || !strings.Contains(u, "mosey -list HOST") {
		t.Errorf("the usage does not say to give a HOST:\n%s", u)
	}
	if !strings.Contains(usageText(true), "on this computer") || !strings.Contains(usageText(true), "-close-if-idle") {
		t.Error("the usage with local sessions lost them")
	}
}

// The working directory goes to a server only as a POSIX absolute path.
func TestAWindowsDirectoryIsNotTheOriginsDirectory(t *testing.T) {
	for _, dir := range []string{`C:\Users\dan`, `\\srv\share`, `C:/x`} {
		if o := newOrigin("", userenv.Host{Dir: dir}); o.wd != "" {
			t.Errorf("%q gives wd %q", dir, o.wd)
		}
	}
}
