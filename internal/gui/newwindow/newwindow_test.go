package newwindow

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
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
		// The nested client's mark ranks above the OSC 7 host: a stale
		// directory of this machine's never opens a window here
		// [D: Dan, 2026-12-28].
		{"a nested client under a stale local directory", Facts{Cwd: "file://dan-desktop/home/dan", FarRemote: "server", Here: "dan-desktop", Server: "dan-desktop"}, Launch{Args: []string{"-new", "--", "server"}}},
		{"a nested client whose shell names its host", Facts{Cwd: "file://server/srv", FarRemote: "server", Here: "dan-desktop"}, Launch{Args: desktop, From: "file://server/srv"}},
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

// A window whose top is B through the jump host A opens B through A
// (jump.md §14.4): A's host as typed, with the user and the port that
// the client resolved, -F after "--", and the OSC 7 path when its host is
// B. It never uses MOSEY_FROM, and never the rule of 2026-12-02.
func TestANewWindowThroughAJumpGoesThroughTheSameChain(t *testing.T) {
	a := sshconfig.Hop{User: "dan", Host: "a", Port: 22}
	on := func(hop sshconfig.Hop, config, dest string) *Chain {
		c := &Chain{Hop: hop, Destination: dest}
		if config != "" {
			c.Options = []string{"-F", config}
		}
		return c
	}
	cases := []struct {
		name string
		f    Facts
		want []string
	}{
		{"a hand-up, no OSC 7", Facts{Jump: on(a, "", "b"), Remote: "a", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "b"}},
		{"A on a port that is not 22", Facts{Jump: on(sshconfig.Hop{User: "dan", Host: "a", Port: 2222}, "", "b"), Here: "blade"},
			[]string{"-J", "dan@a:2222", "-new", "--", "b"}},
		{"A with another user", Facts{Jump: on(sshconfig.Hop{User: "ops", Host: "a.example", Port: 22}, "", "b"), Here: "blade"},
			[]string{"-J", "ops@a.example:22", "-new", "--", "b"}},
		{"B with a user", Facts{Jump: on(a, "", "root@b"), Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "root@b"}},
		{"-F", Facts{Jump: on(a, "/home/dan/far/ssh_config", "b"), Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "-F", "/home/dan/far/ssh_config", "b"}},
		// `mosey -J a -l root -p 2022 -A b`: B's own options apply to B
		// in the new window too.
		{"B's own options", Facts{Jump: &Chain{Hop: a, Options: []string{"-l", "root", "-p", "2022", "-i", "/k", "-o", "User=x", "-A"}, Destination: "b"}, Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "-l", "root", "-p", "2022", "-i", "/k", "-o", "User=x", "-A", "b"}},
		{"B's own options, with values that start with -", Facts{Jump: &Chain{Hop: a, Options: []string{"-l", "-x", "-o", "--", "-a"}, Destination: "b"}, Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "-l", "-x", "-o", "--", "-a", "b"}},
		{"A on IPv6, in brackets", Facts{Jump: on(sshconfig.Hop{User: "dan", Host: "::1", Port: 2200}, "", "b"), Here: "blade"},
			[]string{"-J", "dan@[::1]:2200", "-new", "--", "b"}},
		{"B's server writes its name", Facts{Jump: on(a, "", "b"), Cwd: "file://b-box/srv/x", Server: "b-box", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "-dir", "/srv/x", "--", "b"}},
		{"B's shell writes B as named", Facts{Jump: on(a, "", "ssh://root@b.lan:2022"), Cwd: "file://b/tmp", Server: "ip-10-0-0-2", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "-dir", "/tmp", "--", "ssh://root@b.lan:2022"}},
		{"B's shell writes no host", Facts{Jump: on(a, "-F", "b"), Cwd: "file:///tmp", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "-dir", "/tmp", "--", "-F", "-F", "b"}},
		{"a shell on another host", Facts{Jump: on(a, "", "b"), Cwd: "file://c/tmp", Server: "b", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "b"}},
		{"this machine's name is not B's", Facts{Jump: on(a, "", "b"), Cwd: "file://blade/home", Server: "b", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "b"}},
		{"a nested client on B", Facts{Jump: on(a, "", "b"), Cwd: "file:///tmp", FarRemote: "c", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "b"}},
		{"a container on B", Facts{Jump: on(a, "", "b"), Cwd: "file:///in/box", Container: "box", Here: "blade"},
			[]string{"-J", "dan@a:22", "-new", "--", "b"}},
	}
	for _, c := range cases {
		got := For(c.f)
		if !slices.Equal(got.Args, c.want) || got.From != "" || got.Dir != "" {
			t.Errorf("%s: got %+v, want %q", c.name, got, c.want)
		}
	}
}

// A chain that the new process would not read as this one meant it opens
// no window: not the rule of 2026-12-02 either, which could reach another
// machine of B's name (jump.md §14.4).
func TestAChainThatDoesNotReadBackOpensNoWindow(t *testing.T) {
	a := sshconfig.Hop{User: "dan", Host: "a", Port: 22}
	for name, c := range map[string]Chain{
		"A not resolved":          {Hop: sshconfig.Hop{Host: "a"}, Destination: "b"},
		"no port":                 {Hop: sshconfig.Hop{User: "dan", Host: "a"}, Destination: "b"},
		"a port out of range":     {Hop: sshconfig.Hop{User: "dan", Host: "a", Port: 65536}, Destination: "b"},
		"a user with a ;":         {Hop: sshconfig.Hop{User: "d;n", Host: "a", Port: 22}, Destination: "b"},
		"a host with a /":         {Hop: sshconfig.Hop{User: "dan", Host: "a/b", Port: 22}, Destination: "b"},
		"a host that is -":        {Hop: sshconfig.Hop{User: "dan", Host: "-oX", Port: 22}, Destination: "b"},
		"no destination":          {Hop: a},
		"a destination with -":    {Hop: a, Destination: "-oProxyCommand=x"},
		"a second jump host":      {Hop: a, Options: []string{"-J", "c"}, Destination: "b"},
		"a ProxyJump for B":       {Hop: a, Options: []string{"-o", "ProxyJump=c"}, Destination: "b"},
		"a ProxyCommand for B":    {Hop: a, Options: []string{"-o", "proxycommand nc c 22"}, Destination: "b"},
		"an option with no value": {Hop: a, Options: []string{"-p"}, Destination: "b"},
		"a clustered option":      {Hop: a, Options: []string{"-Ap", "22"}, Destination: "b"},
		"an option mosey refuses": {Hop: a, Options: []string{"-L", "80:x:80"}, Destination: "b"},
		"a bare word":             {Hop: a, Options: []string{"c"}, Destination: "b"},
		"two agent letters":       {Hop: a, Options: []string{"-A", "-a"}, Destination: "b"},
		"a second --":             {Hop: a, Options: []string{"--"}, Destination: "b"},
	} {
		l := For(Facts{Jump: &c, Remote: "a", Cwd: "file://desk/x", Here: "blade"})
		if l.Args != nil || l.From != "" || l.Dir != "" || l.Refused == "" {
			t.Errorf("%s: %+v", name, l)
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

// FuzzANewWindowThroughAJumpGivesOneHopAndNoOption: A's request names B,
// and the remote program writes the URI, FarRemote and the server's
// host. B's options are fuzzed too, as three words. Whatever they are,
// the launch is no window, or `-J HOP -new [-dir DIR] -- [OPTIONS] B`,
// where HOP reads back as A's hop, DIR is a valid absolute directory,
// OPTIONS are the ones given, read by mosey as B's own ssh options with
// no other jump host, and B is the one named and does not start with
// "-". It never sets MOSEY_FROM or a local directory.
func FuzzANewWindowThroughAJumpGivesOneHopAndNoOption(f *testing.F) {
	f.Add("b", "dan", "a", 22, "", "", "", "file://b/x", "", "", "b")
	f.Add("ssh://u@b:2", "u", "::1", 2222, "-F", "/c", "", "file:///%2D", "", "", "")
	f.Add("-x", "d;n", "a", 0, "-F", "-F", "", "file://localhost/y", "nest", "box", "z")
	f.Add("b", "dan", "a", 22, "-l", "root", "-A", "", "", "", "")
	f.Add("b", "dan", "a", 22, "-o", "ProxyJump=c", "", "", "", "", "")
	f.Fuzz(func(t *testing.T, dest, user, host string, port int, o1, o2, o3, cwd, far, box, server string) {
		hop := sshconfig.Hop{User: user, Host: host, Port: port}
		var opts []string
		for _, o := range []string{o1, o2, o3} {
			if o != "" {
				opts = append(opts, o)
			}
		}
		l := For(Facts{Jump: &Chain{Hop: hop, Options: opts, Destination: dest}, Cwd: cwd, FarRemote: far, Container: box, Remote: "a", Here: "blade", Server: server})
		if l.From != "" || l.Dir != "" {
			t.Fatalf("MOSEY_FROM or a directory: %+v", l)
		}
		if l.Args == nil {
			if l.Refused == "" {
				t.Fatal("no window and no reason")
			}
			return
		}
		args := l.Args
		if len(args) < 5 || args[0] != "-J" || args[2] != "-new" {
			t.Fatalf("arguments %q", args)
		}
		hops, err := sshconfig.ParseProxyJump(args[1])
		if err != nil || len(hops) != 1 || hops[0] != hop {
			t.Fatalf("-J %q reads as %+v, %v, want %+v", args[1], hops, err, hop)
		}
		rest := args[3:]
		if rest[0] == "-dir" {
			if len(rest) < 3 || !bootstrap.ValidDir(rest[1]) || !strings.HasPrefix(rest[1], "/") {
				t.Fatalf("arguments %q", args)
			}
			rest = rest[2:]
		}
		if rest[0] != "--" {
			t.Fatalf("arguments %q", args)
		}
		rest = rest[1:]
		if len(rest) != len(opts)+1 || !slices.Equal(rest[:len(opts)], opts) {
			t.Fatalf("arguments %q, want options %q", args, opts)
		}
		if b := rest[len(opts)]; b != dest || dest == "" || dest[0] == '-' {
			t.Fatalf("arguments %q", args)
		}
		// mosey reads the words after "--" as ssh options up to B, and
		// with its own -J first they give only A as the jump host.
		split, tail := bootstrap.SplitSSHOptions(rest)
		if len(tail) != 1 || tail[0] != dest || !slices.Equal(split, opts) {
			t.Fatalf("ssh options %q and %q from %q", split, tail, args)
		}
		parsed, err := bootstrap.ParseSSHOptions(append([]string{"-J", args[1]}, split...))
		if err != nil || !parsed.Jump || !slices.Equal(sshconfig.OwnArgs(parsed.Args), parsed.Args[2:]) {
			t.Fatalf("ssh options %q read as %+v, %v", split, parsed, err)
		}
	})
}
