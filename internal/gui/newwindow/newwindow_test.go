package newwindow

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

func local(dir string) Launch { return Launch{Args: desktop, Dir: dir} }

func TestANewWindowOpensWhereTheShellIs(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want Launch
	}{
		{"a local shell", Facts{Cwd: "file://blade/home/dan/src", Here: "blade"}, local("/home/dan/src")},
		{"a local shell, with the domain", Facts{Cwd: "file://Blade.lan/srv", Here: "blade"}, local("/srv")},
		{"a local shell, with no host", Facts{Cwd: "file:///srv", Here: "blade"}, local("/srv")},
		{"no OSC 7", Facts{Here: "blade"}, local("")},
		{"a URI that ParseFrom refuses", Facts{Cwd: "file://-oProxy/x", Here: "blade"}, local("")},
		{"ssh to a host that writes OSC 7", Facts{Cwd: "file://desk/home/dan", Here: "blade"}, Launch{Args: desktop, From: "file://desk/home/dan"}},
		{"a remote session", Facts{Cwd: "file://desk/tmp", Remote: "desk", Here: "blade"}, Launch{Args: desktop, From: "file://desk/tmp"}},
		{"a remote shell that writes localhost", Facts{Cwd: "file://localhost/tmp", Remote: "desk", Here: "blade"}, Launch{Args: desktop, From: "file://desk/tmp"}},
		{"a remote shell with no OSC 7", Facts{Remote: "desk", Here: "blade"}, Launch{Args: []string{"-new", "--", "desk"}}},
		{"a remote host with a user", Facts{Cwd: "file:///tmp", Remote: "dan@desk", Here: "blade"}, Launch{Args: []string{"-new", "--", "dan@desk"}}},
		{"a nested client", Facts{Cwd: "file:///tmp", FarRemote: "nest", Remote: "desk", Here: "blade"}, Launch{Args: desktop, From: "file://nest/tmp"}},
		{"a nested client that is not a hostname", Facts{FarRemote: "-oX", Here: "blade"}, local("")},
		{"a container here", Facts{Cwd: "file://localhost/in/box", Container: "box", Here: "blade"}, local("")},
		{"a container that writes its name", Facts{Cwd: "file://chase-trusted/w", Container: "trusted", Here: "blade"}, Launch{Args: desktop, From: "file://chase-trusted/w"}},
		{"a container on a remote host", Facts{Cwd: "file:///in/box", Container: "box", Remote: "desk", Here: "blade"}, Launch{Args: []string{"-new", "--", "desk"}}},
		{"a remote host that starts with -", Facts{Remote: "-oX", Here: "blade"}, local("")},
		// The server's machine writes its own name, which may not resolve
		// here: the new window uses the name the user typed.
		{"a remote shell that writes the server's name", Facts{Cwd: "file://ip-10-0-0-1/srv", Remote: "dev", Here: "blade", Server: "IP-10-0-0-1"}, Launch{Args: desktop, From: "file://dev/srv"}},
		{"ssh on from the server", Facts{Cwd: "file://other/srv", Remote: "dev", Here: "blade", Server: "ip-10-0-0-1"}, Launch{Args: desktop, From: "file://other/srv"}},
		{"a local session, with the server's name", Facts{Cwd: "file://blade/srv", Here: "blade", Server: "blade"}, local("/srv")},
	}
	for _, c := range cases {
		got := For(c.f)
		if !slices.Equal(got.Args, c.want.Args) || got.From != c.want.From || got.Dir != c.want.Dir {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestAPathTheWindowEscapesReadsBack: a directory with a space, a "?" or
// a "#" goes into MOSEY_FROM escaped, and mosey reads back the same one.
func TestAPathTheWindowEscapesReadsBack(t *testing.T) {
	for _, dir := range []string{"/a b", "/what?", "/c#d", "/ü/%41"} {
		l := remote("desk", dir)
		host, got, ok := bootstrap.ParseFrom(l.From)
		if !ok || host != "desk" || got != dir {
			t.Errorf("%q gives MOSEY_FROM %q, read back as %q %q %v", dir, l.From, host, got, ok)
		}
	}
}

// FuzzANewWindowNeverGivesMoseyAnOption: the remote program writes the
// URI and FarRemote, and the server's host comes from the far side too.
// Whatever they are, the launch's arguments are the
// desktop entry's, or "-new -- HOST" with a HOST that does not start
// with "-", and MOSEY_FROM is "" or a value that mosey accepts.
func FuzzANewWindowNeverGivesMoseyAnOption(f *testing.F) {
	f.Add("file://desk/x", "", "", "blade", "desk")
	f.Add("file:///x", "nest", "box", "", "")
	f.Add("file://localhost/%3F", "-x", "", "desk", "-x")
	f.Fuzz(func(t *testing.T, cwd, far, box, remote, server string) {
		if len(remote) > 0 && remote[0] == '-' {
			// The user types the remote host; mosey refuses one that is
			// an option before a window opens.
			remote = ""
		}
		l := For(Facts{Cwd: cwd, FarRemote: far, Container: box, Remote: remote, Here: "blade", Server: server})
		switch {
		case slices.Equal(l.Args, desktop):
		case len(l.Args) == 3 && l.Args[0] == "-new" && l.Args[1] == "--" && l.Args[2] != "" && l.Args[2][0] != '-':
			if l.From != "" || l.Dir != "" {
				t.Fatalf("a host on the command line with %+v", l)
			}
		default:
			t.Fatalf("arguments %q", l.Args)
		}
		if l.From != "" {
			if _, _, ok := bootstrap.ParseFrom(l.From); !ok {
				t.Fatalf("MOSEY_FROM %q is one that mosey refuses", l.From)
			}
		}
		if l.Dir != "" && !bootstrap.ValidDir(l.Dir) {
			t.Fatalf("directory %q", l.Dir)
		}
	})
}
