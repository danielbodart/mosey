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
		u := refuseLocal(c, false, false)
		if u == nil || !strings.Contains(u.Msg, "Give a HOST") {
			t.Errorf("%q: %v", args, u)
		}
		if u := refuseLocal(c, true, false); u != nil {
			t.Errorf("%q with local sessions: %v", args, u)
		}
	}
	for _, args := range [][]string{{"blade"}, {"-new", "blade"}, {"-list", "blade"}, {"-J", "jump", "localhost"}} {
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		if u := refuseLocal(c, false, false); u != nil {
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

// Every command that the usage without local sessions shows names a
// HOST, so refuseLocal accepts each one as it is written there.
func TestEveryCommandInTheUsageWithoutLocalSessionsIsAccepted(t *testing.T) {
	n := 0
	for line := range strings.Lines(usageText(false)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "mosey" || strings.HasPrefix(f[1], "[") {
			continue
		}
		var args []string
		for _, w := range f[1:] {
			if w == "HOST" {
				args = append(args, "blade")
				break
			}
			args = append(args, strings.NewReplacer("NAME", "work", "CMD", "top").Replace(w))
		}
		if args[len(args)-1] != "blade" {
			t.Errorf("%q names no HOST", line)
			continue
		}
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		if u := refuseLocal(c, false, false); u != nil {
			t.Errorf("%q is refused: %v", line, u)
		}
		n++
	}
	if n != 6 {
		t.Errorf("%d commands, want 6", n)
	}
}

// The usage with local sessions (Linux, macOS) is the one that mosey
// had before the Windows client, byte for byte.
func TestTheUsageWithLocalSessionsIsUnchanged(t *testing.T) {
	if got := usageText(true); got != unixUsage {
		t.Errorf("got\n%s\nwant\n%s", got, unixUsage)
	}
}

const unixUsage = `mosey: a remote terminal for bad networks.

Usage:
  mosey [OPTIONS] [HOST] [COMMAND]

  mosey              Open a session on this computer.
  mosey HOST         Open a session on HOST. mosey connects with its own SSH.
  mosey HOST CMD     Run CMD on HOST. The session stops when CMD stops.
  mosey -s NAME      Open the session NAME. If it does not exist, make it.
  mosey -new         Make a new session.
  mosey -list        Show your sessions.
  mosey -kill NAME   Stop the session NAME.

To detach, close the terminal. To return, run the same command again.
To stop a session, type "exit" in its shell.
A detached session stops after 7 days.

Options:
  -dir DIR        Start a new session in DIR.
  -type TEXT      Type TEXT into a new session, then Enter.
  -close-if-idle  End a local session when the terminal closes, if its shell is idle.
  -a / -A         Do not send / send your ssh agent.
  -J HOST         Connect through the jump host HOST, as ssh -J.
  -predict M      Show your typing before the host echoes it: adaptive, always or never.
  -- OPTIONS      Use ssh options -o -p -l -i -F -J. Put them before HOST.
`

// The working directory goes to a server only as a POSIX absolute path.
func TestAWindowsDirectoryIsNotTheOriginsDirectory(t *testing.T) {
	for _, dir := range []string{`C:\Users\dan`, `\\srv\share`, `C:/x`} {
		if o := newOrigin("", userenv.Host{Dir: dir}); o.wd != "" {
			t.Errorf("%q gives wd %q", dir, o.wd)
		}
	}
}

// moseygui's hosts list is of this machine's files and runs no server, so
// a Windows moseygui shows it: -list with no HOST is not refused there.
func TestWithoutLocalSessionsTheHostsListIsNotRefused(t *testing.T) {
	c, err := parseArgs([]string{"-list"}, origin{})
	if err != nil {
		t.Fatal(err)
	}
	if u := refuseLocal(c, false, true); u != nil {
		t.Errorf("the hosts list is refused: %v", u)
	}
}

// The Windows moseygui's usage offers the hosts list and no local
// session, and it is a client only, as the Windows mosey's is.
func TestTheGUIUsageWithoutLocalSessionsOffersTheHostsListOnly(t *testing.T) {
	u := guiUsageText(false)
	for _, local := range []string{"on this computer", "-close-if-idle"} {
		if strings.Contains(u, local) {
			t.Errorf("the usage offers %q:\n%s", local, u)
		}
	}
	if !strings.Contains(u, "moseygui -list ") || !strings.Contains(u, "  moseygui           Show your hosts") || !strings.Contains(u, "mosey HOST ") || !strings.Contains(u, "client only") {
		t.Errorf("the usage lacks the hosts list or a HOST:\n%s", u)
	}
	if g := guiUsageText(true); !strings.Contains(g, "on this computer") || !strings.Contains(g, "moseygui -list ") {
		t.Error("the usage with local sessions lost them")
	}
}
