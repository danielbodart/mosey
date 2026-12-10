package bootstrap

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// mosey takes -F, -i, -J, -l, -o and -p with a value, and -A and -a (ssh.md
// §8). Every other option of ssh's is refused when the command line is
// read, with the message that names it.
func TestOnlyTheOptionsOfMoseysOwnSSHAreTaken(t *testing.T) {
	for _, l := range passValues {
		o, err := ParseSSHOptions([]string{"-" + string(l), "v"})
		if err != nil || !slices.Equal(o.Args, []string{"-" + string(l), "v"}) {
			t.Errorf("-%c v: %v %v", l, o.Args, err)
		}
	}
	// ssh's other letters: those the system ssh path once passed on, and
	// those it refused.
	for _, l := range "46CKkqvxBbcEImP" + "tTNnfsGVOWMSLRDXYgewQy1Z" {
		_, err := ParseSSHOptions([]string{"-" + string(l), "x"})
		var u *UsageError
		if want := "mosey: ssh option -" + string(l) + " is not supported by mosey's own SSH"; !errors.As(err, &u) || u.Msg != want {
			t.Errorf("-%c: %v, want %q", l, err, want)
		}
	}
	// In a cluster too, after an option that is taken.
	if _, err := ParseSSHOptions([]string{"-Av"}); err == nil || !strings.Contains(err.Error(), "-v") {
		t.Errorf("-Av: %v", err)
	}
}

func TestSSHOptionsAreNormalised(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want []string
	}{
		{[]string{"-p2222"}, []string{"-p", "2222"}},
		{[]string{"-p", "2222"}, []string{"-p", "2222"}},
		{[]string{"-oUser=x", "-o", "Port=1"}, []string{"-o", "User=x", "-o", "Port=1"}},
		{[]string{"-Ap22"}, []string{"-p", "22"}},
		{[]string{"-o", "-X"}, []string{"-o", "-X"}}, // a value, not an option
		{[]string{"-aFcfg", "-ik"}, []string{"-F", "cfg", "-i", "k"}},
		{[]string{"-l", "me"}, []string{"-l", "me"}},
		{nil, nil},
	} {
		o, err := ParseSSHOptions(c.in)
		if err != nil || !slices.Equal(o.Args, c.want) {
			t.Errorf("%q: %q %v", c.in, o.Args, err)
		}
	}
}

func TestTheLastAgentFlagWins(t *testing.T) {
	for in, want := range map[string]byte{
		"":         0,
		"-A":       'A',
		"-a":       'a',
		"-A -a":    'a',
		"-a -A":    'A',
		"-aA":      'A',
		"-p 1 -Aa": 'a',
	} {
		o, err := ParseSSHOptions(strings.Fields(in))
		if err != nil || o.Agent != want {
			t.Errorf("%q: %c %v", in, o.Agent, err)
		}
	}
}

func TestBadSSHOptionsAreUsageErrors(t *testing.T) {
	for _, in := range [][]string{
		{"host"},
		{"-p1", "host"},
		{"--"},
		{"-"},
		{"-p"},
		{"-A", "-o"},
		{"-v"},
		{"-t"},
		{"-L8080:localhost:80"},
	} {
		_, err := ParseSSHOptions(in)
		var u *UsageError
		if !errors.As(err, &u) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// What follows mosey's -- is ssh's options up to DESTINATION, which is the
// first word that is neither an option nor an option's value, by ssh's
// own getopt rules; everything from it on is the rest (§2).
func TestSSHOptionsEndAtTheDestination(t *testing.T) {
	for _, c := range []struct {
		in, opts, rest []string
	}{
		{nil, nil, nil},
		{[]string{"far"}, []string{}, []string{"far"}},
		{[]string{"-p", "2222", "far", "ls", "-la"}, []string{"-p", "2222"}, []string{"far", "ls", "-la"}},
		{[]string{"-p2222", "-v", "far"}, []string{"-p2222", "-v"}, []string{"far"}},
		{[]string{"-vo", "User=x", "far"}, []string{"-vo", "User=x"}, []string{"far"}},
		{[]string{"-o", "-X", "far"}, []string{"-o", "-X"}, []string{"far"}}, // a value, not an option
		{[]string{"-v", "-", "x"}, []string{"-v"}, []string{"-", "x"}},
		{[]string{"-p"}, []string{"-p"}, []string{}},
		{[]string{"-v", "--", "far"}, []string{"-v", "--"}, []string{"far"}}, // ParseSSHOptions refuses the second --
		{[]string{"-J", "jump", "far"}, []string{"-J", "jump"}, []string{"far"}},
		{[]string{"-AJjump", "far"}, []string{"-AJjump"}, []string{"far"}},
	} {
		opts, rest := SplitSSHOptions(c.in)
		if !slices.Equal(opts, c.opts) || !slices.Equal(rest, c.rest) {
			t.Errorf("%q: %q then %q", c.in, opts, rest)
		}
	}
}

// -J is ssh's (G21 (2), ssh.md §3.10): -o ProxyJump at its place, with
// only one -J and no -o ProxyJump or ProxyCommand of any value before it.
// ssh refuses the others when it reads its command line, and so does
// mosey, with jump.md §9's lines.
func TestJIsTakenOnceAndBeforeAnyProxyCommand(t *testing.T) {
	for _, c := range []struct {
		in   []string
		args []string
		jump bool
	}{
		{[]string{"-J", "a"}, []string{"-J", "a"}, true},
		{[]string{"-Ja"}, []string{"-J", "a"}, true},
		{[]string{"-AJ", "u1@a:2201,[::1]:2202"}, []string{"-J", "u1@a:2201,[::1]:2202"}, true},
		{[]string{"-J", "a", "-o", "ProxyCommand=x"}, []string{"-J", "a", "-o", "ProxyCommand=x"}, true},
		{[]string{"-o", "ProxyJump=a"}, []string{"-o", "ProxyJump=a"}, true},
		{[]string{"-o", "proxyjump a", "-o", "ProxyCommand=x"}, []string{"-o", "proxyjump a", "-o", "ProxyCommand=x"}, true},
		// The first of ProxyJump and ProxyCommand wins, and none is no
		// jump host.
		{[]string{"-o", "ProxyCommand=x", "-o", "ProxyJump=a"}, []string{"-o", "ProxyCommand=x", "-o", "ProxyJump=a"}, false},
		{[]string{"-J", "none"}, []string{"-J", "none"}, false},
		{[]string{"-J", "NONE", "-o", "ProxyJump=a"}, []string{"-J", "NONE", "-o", "ProxyJump=a"}, false},
		{[]string{"-p", "22"}, []string{"-p", "22"}, false},
	} {
		o, err := ParseSSHOptions(c.in)
		if err != nil || !slices.Equal(o.Args, c.args) || o.Jump != c.jump || !o.HasJ() != (c.args[0] != "-J") {
			t.Errorf("%q: %q jump %v %v", c.in, o.Args, o.Jump, err)
		}
	}
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"-J", "a", "-J", "b"}, "mosey: only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-Ja", "-AJb"}, "mosey: only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyJump=b", "-J", "a"}, "mosey: only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyJump=none", "-J", "a"}, "mosey: only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyCommand=x", "-J", "a"}, "mosey: -J cannot be used with a ProxyCommand given before it"},
		{[]string{"-o", "ProxyCommand=none", "-J", "a"}, "mosey: -J cannot be used with a ProxyCommand given before it"},
		{[]string{"-oproxycommand x", "-J", "a"}, "mosey: -J cannot be used with a ProxyCommand given before it"},
	} {
		o, err := ParseSSHOptions(c.in)
		var u *UsageError
		if !errors.As(err, &u) || u.Msg != c.want || o.Args != nil {
			t.Errorf("%q: %+v %v, want %q", c.in, o, err, c.want)
		}
	}
}

// localhost is this machine, unless the options give a jump host: then
// it is the jump host's own loopback, as in OpenSSH (§2.2).
func TestLocalhostThroughAJumpHostIsNotThisMachine(t *testing.T) {
	for _, c := range []struct {
		in    []string
		local bool
	}{
		{nil, true},
		{[]string{"-J", "a"}, false},
		{[]string{"-o", "ProxyJump=a"}, false},
		{[]string{"-J", "none"}, true},
		{[]string{"-o", "ProxyCommand=x", "-o", "ProxyJump=a"}, true},
	} {
		o, err := ParseSSHOptions(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		for _, d := range []string{"localhost", "LOCALHOST"} {
			if got := (SSH{Destination: d, Options: o}).Local(); got != c.local {
				t.Errorf("%q %s: local %v", c.in, d, got)
			}
		}
		if (SSH{Destination: "far", Options: o}).Local() {
			t.Errorf("%q far: local", c.in)
		}
	}
}
