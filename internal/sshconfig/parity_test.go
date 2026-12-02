package sshconfig

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The values below are what OpenSSH 10.6p2 gives, checked black-box with
// ssh -G for each one (ssh.md provenance [ssh]).

// ssh puts %h and %r into ProxyCommand with no quoting and runs it with a
// shell (ssh.md §7). So it refuses a host or a user from the command line
// that holds a shell character, and mosey must refuse the same, or a
// destination it did not type itself runs a command.
func TestAHostOrUserFromTheCommandLineWithAShellCharacterIsRefused(t *testing.T) {
	config := map[string]string{"/home/u/.ssh/config": "Host *\n ProxyCommand nc %h %p %r\n"}
	for _, c := range []struct {
		dest string
		args []string
	}{
		{"h|id", nil},
		{"a;touch${IFS}/tmp/pwn", nil},
		{"ssh://[a;id]:22", nil},
		{"$(id)@h", nil},
		{"`id`@h", nil},
		{"u@-h", nil},
		{"-u@h", nil},
		{"ssh://-u@h", nil},
		{"a,b", nil},
		{"ssh://a;x@h", nil},
		{"h", []string{"-l", "x;id"}},
		{"h", []string{"-l", "-x"}},
		{"h", []string{"-l", "a\tb"}},
		{"h", []string{"-o", "User=x|id"}},
		{"h", []string{"-o", "User=-x"}},
	} {
		resolveErr(t, config, c.dest, c.args...)
	}
	// What ssh takes: a comma, a space and @ in the user, : in the host.
	for _, c := range []struct {
		dest, user, host string
		args             []string
	}{
		{"a,b@h", "a,b", "h", nil},
		{"a@b@h", "a@b", "h", nil},
		{"h:1", "local", "h:1", nil},
		{"h", "a b", "h", []string{"-l", "a b"}},
		{"h", "%h", "h", []string{"-l", "%h"}},
	} {
		r, err := Resolve(Request{Destination: c.dest, Args: c.args}, memEnv(nil))
		if err != nil || r.User != c.user || r.HostName != c.host {
			t.Errorf("%q %q: %q@%q %v, want %q@%q", c.dest, c.args, r.User, r.HostName, err, c.user, c.host)
		}
	}
}

// ssh expands tokens and ${VAR} in a User from config or -o. mosey does
// not, so it refuses them, rather than log in as the literal "%h".
func TestTokensAndVariablesInAConfigUserAreRefused(t *testing.T) {
	for _, config := range []string{"User %h\n", "User ${USER}\n", "User 100%\n"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
	}
	resolveErr(t, map[string]string{}, "h", "-o", "User=%r")
}

func TestQuotesAndBackslashesAreReadAsSSHReadsThem(t *testing.T) {
	for in, want := range map[string][]string{
		`a\\b`:        {`a\b`},
		`a\b`:         {`a\b`},
		`a\ b`:        {`a b`},
		`"a\ b"`:      {`a\ b`},
		`"a\\b"`:      {`a\b`},
		`"a\"b"`:      {`a"b`},
		`'a\'b'`:      {`a'b`},
		`'a\b'`:       {`a\b`},
		`a\"b`:        {`a"b`},
		`a\'b`:        {`a'b`},
		`a\#b`:        {`a\#b`},
		`ab#c`:        {`ab#c`},
		`ab #c`:       {`ab`},
		`"a#b"`:       {`a#b`},
		`a\`:          {`a\`},
		`""`:          {``},
		`"a"b`:        {`ab`},
		`'a'"'"'b'`:   {`a'b`},
		`a"b c"d`:     {`ab cd`},
		`'x y' "z"`:   {`x y`, `z`},
		"a\\\tb":      {`a\`, `b`},
		`a\\\b`:       {`a\\b`},
		`'a"b' "a'b"`: {`a"b`, `a'b`},
	} {
		got, err := split(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("split(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{`"a\"`, `'a\'`, `a"`, `'ab`, `"a\\"b"`} {
		if _, err := split(in); err == nil {
			t.Errorf("split(%q) gave no error", in)
		}
	}
	r := resolve(t, "Host 'foo'\n HostName bar\n User 'x y'\n IdentityFile ~/a\\ b\n", "foo")
	if r.HostName != "bar" || r.User != "x y" || !slices.Equal(r.IdentityFiles, []string{"/home/u/a b"}) {
		t.Errorf("hostname %q user %q identity files %q", r.HostName, r.User, r.IdentityFiles)
	}
}

func TestTheDefaultIdentityFilesIncludeTheMLDSAKey(t *testing.T) {
	r := resolve(t, "", "h")
	if want := "/home/u/.ssh/id_mldsa44_ed25519"; !slices.Contains(r.IdentityFiles, want) {
		t.Errorf("identity files %q do not hold %s", r.IdentityFiles, want)
	}
}

func TestConnectTimeoutTakesSSHsTimeFormat(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"1m": time.Minute, "7200": 2 * time.Hour, "1h30m": 90 * time.Minute, "1H": time.Hour,
		"90S": 90 * time.Second, "1w": 7 * 24 * time.Hour, "5m5": 305 * time.Second,
		"1s1m": 61 * time.Second, "1h2h": 3 * time.Hour, "010": 10 * time.Second, "0s": 0,
		"2147483647": 2147483647 * time.Second, "24855d3h": 2147482800 * time.Second, "none": 0,
	} {
		if r := resolve(t, "ConnectTimeout "+in+"\n", "h"); r.ConnectTimeout != want {
			t.Errorf("%s: %v, want %v", in, r.ConnectTimeout, want)
		}
	}
	for _, in := range []string{"1s1s", "1s1", "None", "NONE", "-1", "+5", "0x10", "5x", "m", "1ss", "2147483648", "24855d4h", "99999999999999999999999"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": "ConnectTimeout " + in + "\n"}, "h")
	}
	// ssh takes 7200 in a block that does not apply, so it must not stop
	// resolution for every host.
	resolve(t, "Host nomatch\n ConnectTimeout 7200\n", "h")
}

func TestPortTakesAPlusSignAndAServiceName(t *testing.T) {
	for in, want := range map[string]int{"+22": 22, "00022": 22, "http": 80, "https": 443, "ssh": 22} {
		if r := resolve(t, "Port "+in+"\n", "h"); r.Port != want {
			t.Errorf("Port %s: %d, want %d", in, r.Port, want)
		}
	}
	if r := resolve(t, "", "ssh://h:http"); r.Port != 80 {
		t.Errorf("ssh://h:http: port %d", r.Port)
	}
	for _, in := range []string{"SSH", "+0", "++22", "0x16", "nosuchservice", "22a", "-1", "0", "65536"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": "Port " + in + "\n"}, "h")
	}
}

func envWith(files map[string]string, vars map[string]string) Env {
	e := memEnv(files)
	e.LookupEnv = func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	return e
}

func TestVariablesAreExpandedInIdentityFileUserKnownHostsFileAndInclude(t *testing.T) {
	files := map[string]string{
		"/home/u/.ssh/config": "Include ${D}/inc ${NOPE}/inc\nHost *\n IdentityFile ${D}/k%%${D}\n UserKnownHostsFile ${D}/kh $D/x ${E}/y\n HostName ${D}\n",
		"/d/inc":              "Port 7\n",
	}
	r, err := Resolve(Request{Destination: "h"}, envWith(files, map[string]string{"D": "/d", "E": ""}))
	if err != nil {
		t.Fatal(err)
	}
	if r.Port != 7 || !slices.Equal(r.IdentityFiles, []string{"/d/k%/d"}) ||
		!slices.Equal(r.UserKnownHosts, []string{"/d/kh", "$D/x", "/y"}) || r.HostName != "${d}" {
		t.Errorf("port %d identity %q known %q hostname %q", r.Port, r.IdentityFiles, r.UserKnownHosts, r.HostName)
	}
	for _, config := range []string{"IdentityFile ${NOPE}/k\n", "UserKnownHostsFile ${NOPE}/kh\n", "UserKnownHostsFile ${D\n", "UserKnownHostsFile ${}/x\n"} {
		_, err := Resolve(Request{Destination: "h"}, envWith(map[string]string{"/home/u/.ssh/config": config}, map[string]string{"D": "/d"}))
		if err == nil {
			t.Errorf("%q gave no error", config)
		}
	}
}

func TestGlobalKnownHostsFileIsTakenAsWritten(t *testing.T) {
	r := resolve(t, "GlobalKnownHostsFile /x/%h ~/g /x/100% ${D}\n", "h")
	if want := []string{"/x/%h", "~/g", "/x/100%", "${D}"}; !slices.Equal(r.GlobalKnownHosts, want) {
		t.Errorf("global known hosts %q, want %q", r.GlobalKnownHosts, want)
	}
}

func TestProxyCommandNoneIsNoProxyInAnyCase(t *testing.T) {
	for _, v := range []string{"none", "NONE", "None"} {
		if r := resolve(t, "ProxyCommand "+v+"\n", "h"); r.ProxyCommand != "" {
			t.Errorf("ProxyCommand %s gave %q", v, r.ProxyCommand)
		}
	}
	if r := resolve(t, "ProxyCommand none # c\n", "h"); r.ProxyCommand != "none # c" {
		t.Errorf("ProxyCommand none # c gave %q", r.ProxyCommand)
	}
}

// ssh reads an Include in a block that does not apply, and stops on a bad
// value in it. Nothing in the file applies, not even after a Host * in it.
func TestAnIncludeInABlockThatDoesNotApplyIsReadButAppliesNothing(t *testing.T) {
	files := map[string]string{
		"/home/u/.ssh/config": "Host nomatch\n Include /bad\n",
		"/bad":                "Port abc\n",
	}
	if msg := resolveErr(t, files, "h"); !strings.Contains(msg, "/bad:1") {
		t.Errorf("error %q does not name /bad:1", msg)
	}
	files["/bad"] = "Host *\n User star\n ProxyJump j\n"
	if r, err := Resolve(Request{Destination: "h"}, memEnv(files)); err != nil || r.User != "local" {
		t.Errorf("user %q %v, want local", r.User, err)
	}
}
