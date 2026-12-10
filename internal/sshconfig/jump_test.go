package sshconfig

import (
	"crypto/sha1"
	"encoding/hex"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAHopIsUserHostAndPortInEitherForm(t *testing.T) {
	for in, want := range map[string][]Hop{
		"j":                        {{Host: "j"}},
		"u@j:2201":                 {{User: "u", Host: "j", Port: 2201}},
		"ssh://u@j:022/":           {{User: "u", Host: "j", Port: 22}},
		"ssh://j":                  {{Host: "j"}},
		"ssh://j:":                 {{Host: "j"}},
		"j:":                       {{Host: "j"}},
		"a:+22":                    {{Host: "a", Port: 22}},
		"[::1]:2202":               {{Host: "::1", Port: 2202}},
		"u@[::1]":                  {{User: "u", Host: "::1"}},
		"[a]":                      {{Host: "a"}},
		"a@b@c":                    {{User: "a@b", Host: "c"}},
		"ssh://u:pw@j":             {{User: "u:pw", Host: "j"}},
		"u1@a:2201,[::1]:2202":     {{User: "u1", Host: "a", Port: 2201}, {Host: "::1", Port: 2202}},
		"none,a":                   {{Host: "none"}, {Host: "a"}},
		"j%h":                      {{Host: "j%h"}},
		"u%r@j":                    {{User: "u%r", Host: "j"}},
		"ssh://u@a:022/,b,[c:d]:1": {{User: "u", Host: "a", Port: 22}, {Host: "b"}, {Host: "c:d", Port: 1}},
	} {
		got, err := ParseProxyJump(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v %v, want %+v", in, got, err, want)
		}
	}
}

func TestNoneInAnyCaseIsNoJumpHost(t *testing.T) {
	for _, in := range []string{"none", "NONE", "None"} {
		if got, err := ParseProxyJump(in); got != nil || err != nil {
			t.Errorf("%q: %+v %v", in, got, err)
		}
	}
}

// Each of these is refused by ssh -J too [ssh: checked black-box, OpenSSH
// 10.6p2], except [] and [[a], which ssh takes as odd host names.
func TestAJumpHostThatIsNotADestinationIsRefused(t *testing.T) {
	for _, in := range []string{
		"", ",a", "a,", "a,,b", "a, b", "::1", "fe80::1", "a:22:33", "a:0", "a:65536", "a:-1", "j:%p",
		"ssh://[::1]:22", "ssh://[::1]", "ssh://", "ssh://a@", "ssh://j%h", "ssh://u%r@j", "ssh://j//", "ssh://u@a:22/x",
		"SSH://a", "@a", "a@", "[a", "[a]b", "[::1]x", "x[::1]", "a/b", "a:22/",
		"a;b", "a$b", "-a", "u@-a", "u;x@j", "a b", "a'b", "a\\b", "[a b]", "[]", "[[a]", "a]b", "a\tb", "none:", "[none]", "ssh://NONE", "ssh://ssh://@a",
	} {
		if got, err := ParseProxyJump(in); err == nil {
			t.Errorf("%q gave %+v", in, got)
		}
	}
}

func TestHopsPrintInTheFormThatSSHGPrintsTheLastHop(t *testing.T) {
	for in, want := range map[string]string{
		"ssh://u@a:022/": "u@a:22",
		"a:http":         "a:80",
		"[a]:2":          "a:2",
		"u@[::1]:22":     "u@[::1]:22",
		"[::1]":          "[::1]",
		"a,ssh://u@b:1/": "a,u@b:1",
	} {
		hops, err := ParseProxyJump(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatHops(hops); got != want {
			t.Errorf("%q prints %q, want %q", in, got, want)
		}
	}
}

func TestProxyJumpAndProxyCommandCompeteAndTheFirstWins(t *testing.T) {
	for _, c := range []struct {
		name, config string
		args         []string
		jump, proxy  string
	}{
		{"ProxyCommand first", "ProxyCommand x\nProxyJump j\n", nil, "", "x"},
		{"ProxyJump first", "ProxyJump j\nProxyCommand x\n", nil, "j", ""},
		{"-J before the files", "ProxyCommand x\n", []string{"-J", "j"}, "j", ""},
		{"-J before -o ProxyCommand", "", []string{"-J", "a", "-o", "ProxyCommand=x"}, "a", ""},
		{"-o ProxyJump before -o ProxyCommand", "", []string{"-o", "ProxyJump=a", "-o", "ProxyCommand=x"}, "a", ""},
		{"none blocks only a later ProxyJump", "ProxyJump j\nProxyCommand x\n", []string{"-J", "none"}, "", "x"},
		{"ProxyCommand none blocks a ProxyJump", "ProxyJump j\n", []string{"-o", "ProxyCommand=none"}, "", ""},
		{"-J a then -o ProxyJump b", "", []string{"-J", "a", "-o", "ProxyJump=b"}, "a", ""},
	} {
		r := resolve(t, c.config, "dest", c.args...)
		if r.ProxyJumpText != c.jump || r.ProxyCommand != c.proxy {
			t.Errorf("%s: jump %q proxy %q, want %q %q", c.name, r.ProxyJumpText, r.ProxyCommand, c.jump, c.proxy)
		}
	}
}

func TestDashJIsRefusedAfterAnotherJumpOrAProxyCommand(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-J", "a", "-J", "b"}, "only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyJump=b", "-J", "a"}, "only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyJump=none", "-J", "a"}, "only one -J is allowed; separate jump hosts with commas"},
		{[]string{"-o", "ProxyCommand=x", "-J", "a"}, "-J cannot be used with a ProxyCommand given before it"},
		{[]string{"-o", "ProxyCommand=none", "-J", "a"}, "-J cannot be used with a ProxyCommand given before it"},
	} {
		if msg := resolveErr(t, map[string]string{}, "dest", c.args...); msg != c.want {
			t.Errorf("%q: %q, want %q", c.args, msg, c.want)
		}
	}
}

// CommandLineJump gives a jump host for the first of ProxyJump and
// ProxyCommand on the command line, unless that is ProxyJump none
// (ssh.md §3.10); an -o that does not lex is left to Resolve.
func TestTheCommandLineGivesAJumpHostWhenAProxyJumpComesFirst(t *testing.T) {
	for _, c := range []struct {
		args []string
		jump bool
	}{
		{nil, false},
		{[]string{"-J", "a"}, true},
		{[]string{"-J", "none"}, false},
		{[]string{"-o", "proxyjump = a"}, true},
		{[]string{"-o", "ProxyJump=NONE", "-o", "ProxyJump=a"}, false},
		{[]string{"-J", "a", "-o", "ProxyCommand=x"}, true},
		{[]string{"-o", "ProxyCommand=x", "-o", "ProxyJump=a"}, false},
		{[]string{"-p", "22", "-o", "ProxyJump=\"a"}, false},
	} {
		if jump, err := CommandLineJump(c.args); err != nil || jump != c.jump {
			t.Errorf("%q: %v %v, want %v", c.args, jump, err, c.jump)
		}
	}
}

// ssh cuts a ProxyJump value at the first '#' from any source, so
// -J 'a#b' is the hop a to ssh. mosey refuses the '#' instead, from the
// command line as from a file (ssh.md §3.10).
func TestAHashInAJumpValueIsRefusedFromAnySource(t *testing.T) {
	resolveErr(t, map[string]string{}, "dest", "-J", "a#b")
	resolveErr(t, map[string]string{}, "dest", "-o", "ProxyJump=a#b")
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "ProxyJump a#b\n"}, "dest")
}

// ssh checks a ProxyJump from the command line as a destination, even
// when a ProxyCommand before it means it is not used.
func TestAJumpHostFromTheCommandLineIsCheckedWhenItIsNotUsed(t *testing.T) {
	resolveErr(t, map[string]string{}, "dest", "-o", "ProxyCommand=x", "-o", "ProxyJump=a;b")
	resolveErr(t, map[string]string{}, "dest", "-J", "a b")
	resolveErr(t, map[string]string{}, "dest", "-o", "ProxyJump=a b")
}

func TestTheTokensOfEachHopExpandWithTheDestinationsValues(t *testing.T) {
	r := resolve(t, "Host dest\n HostName Real\n Port 2200\n User ru\n ProxyJump u%r@j-%h-%n-%p-%r-%%:2201,b%n\n", "dest")
	want := []Hop{{User: "uru", Host: "j-real-dest-2200-ru-%", Port: 2201}, {Host: "bdest"}}
	if !reflect.DeepEqual(r.ProxyJump, want) {
		t.Errorf("hops %+v, want %+v", r.ProxyJump, want)
	}
	if r.ProxyJumpText != "u%r@j-%h-%n-%p-%r-%%:2201,b%n" {
		t.Errorf("text %q", r.ProxyJumpText)
	}
	// A comma or a shell character from a token makes no second hop and
	// no command: it is refused.
	for _, host := range []string{"a,b", "a;b", "a b"} {
		files := map[string]string{"/home/u/.ssh/config": "Host dest\n HostName \"" + host + "\"\n ProxyJump x%h\n"}
		resolveErr(t, files, "dest")
	}
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "ProxyJump j%x\n"}, "dest")
	// A ':' from %h is an IPv6 address, in brackets.
	if r := resolve(t, "HostName ::1\nProxyJump %h\n", "dest"); r.ProxyJump[0].String() != "[::1]" {
		t.Errorf("hop %+v", r.ProxyJump)
	}
}

// ssh reads a ProxyJump from a file as the rest of the line up to a #,
// with its quotes and backslashes. mosey refuses such a value where it
// applies, and takes it where it does not, as ssh does.
func TestAProxyJumpThatSSHReadsAsTextIsRefusedOnlyWhereItApplies(t *testing.T) {
	for _, v := range []string{`"a"`, `a\ b`, "a b", "a#b", `'a'`, "a;b", "-a"} {
		config := "Host other\n ProxyJump " + v + "\nHost dest\n ProxyJump " + v + "\n"
		resolve(t, config, "other2")
		resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "dest")
	}
	if r := resolve(t, "ProxyJump a # c\n", "dest"); r.ProxyJumpText != "a" {
		t.Errorf("text %q", r.ProxyJumpText)
	}
	// ssh refuses a bad list in every block.
	for _, v := range []string{"a,,b", "j:%p", "fe80::1", "ssh://[::1]", ""} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": "Host nomatch\n ProxyJump " + v + "\n"}, "dest")
	}
}

// %j is the host of the last hop as written, and %C hashes it with
// %l%h%p%r [ssh: checked black-box, OpenSSH 10.6p2].
func TestPercentJIsTheLastHopsHostAndPercentCHashesIt(t *testing.T) {
	for v, j := range map[string]string{
		"u@a:1,v@b:2": "b", "u@[::1]:22": "::1", "j%h": "j%h", "A": "A", "none": "",
	} {
		e := memEnv(map[string]string{"/home/u/.ssh/config": "ProxyJump " + v + "\nIdentityAgent /x/%j/%C\n"})
		e.LocalHost = "box"
		r, err := Resolve(Request{Destination: "dest"}, e)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha1.Sum([]byte("box" + "dest" + "22" + "local" + j))
		if want := "/x/" + j + "/" + hex.EncodeToString(sum[:]); r.IdentityAgent != want {
			t.Errorf("%q: %q, want %q", v, r.IdentityAgent, want)
		}
	}
}

func TestAHopIsResolvedWithItsOwnConfigAndTheFileOfDashF(t *testing.T) {
	files := map[string]string{
		"/f":                  "Host a\n HostName a.lan\n User au\n Port 2\n ProxyCommand wake %h %p\nHost b\n ProxyJump ju@a:7\n User bu\n IdentityFile /kb\n",
		"/home/u/.ssh/config": "Host a\n User wrong\n",
	}
	req := Request{Destination: "b", Args: []string{"-F", "/f", "-l", "cmd", "-i", "/ki", "-p", "9"}}
	r, err := Resolve(req, memEnv(files))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ProxyJump) != 1 {
		t.Fatalf("hops %+v", r.ProxyJump)
	}
	hr := req.ForHop(r.ProxyJump[0])
	if want := (Request{Destination: "ssh://ju@a:7", Args: []string{"-F", "/f"}}); !reflect.DeepEqual(hr, want) {
		t.Fatalf("hop request %+v, want %+v", hr, want)
	}
	h, err := Resolve(hr, memEnv(files))
	if err != nil {
		t.Fatal(err)
	}
	// The hop's user and port win over its own lines; the destination's
	// -l, -i and -p do not reach it.
	if h.Host != "a" || h.HostName != "a.lan" || h.User != "ju" || h.Port != 7 || h.ProxyCommand != "wake a.lan 7" ||
		strings.Contains(strings.Join(h.IdentityFiles, " "), "/k") || h.ProxyJump != nil {
		t.Errorf("hop resolved as %+v", h)
	}
	// Without -F, the hop reads the user's file.
	h, err = Resolve(Request{Destination: "b"}.ForHop(Hop{Host: "a"}), memEnv(files))
	if err != nil || h.User != "wrong" {
		t.Errorf("hop without -F: %q %v", h.User, err)
	}
	// An IPv6 hop is a destination in brackets.
	if d := (Request{}).ForHop(Hop{User: "u", Host: "::1", Port: 2202}).Destination; d != "ssh://u@[::1]:2202" {
		t.Errorf("destination %q", d)
	}
}

// A new window through the jump host keeps the destination's own options
// and drops what says how to reach it (jump.md §14.4).
func TestOwnArgsKeepEveryOptionButTheWayToTheDestination(t *testing.T) {
	in := []string{"-J", "a", "-l", "root", "-p", "2022", "-i", "/k", "-o", "proxyjump = c", "-o", "ProxyCommand=x %h",
		"-o", "User=ops", "-F", "/f", "-o", "\x01bad"}
	want := []string{"-l", "root", "-p", "2022", "-i", "/k", "-o", "User=ops", "-F", "/f", "-o", "\x01bad"}
	if got := OwnArgs(in); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
