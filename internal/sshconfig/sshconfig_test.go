package sshconfig

import (
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// memEnv is an Env over files in memory: no test reads ~/.ssh or
// /etc/ssh (ssh.md §9).
func memEnv(files map[string]string) Env {
	return Env{
		Home:      "/home/u",
		LocalUser: "local",
		System:    "/etc/ssh/ssh_config",
		ReadFile: func(name string) ([]byte, error) {
			s, ok := files[name]
			if !ok {
				return nil, fs.ErrNotExist
			}
			return []byte(s), nil
		},
		Glob: func(pattern string) ([]string, error) {
			var out []string
			for name := range files {
				ok, err := path.Match(pattern, name)
				if err != nil {
					return nil, err
				}
				if ok {
					out = append(out, name)
				}
			}
			return out, nil
		},
	}
}

func resolve(t *testing.T, config, dest string, args ...string) Resolved {
	t.Helper()
	r, err := Resolve(Request{Destination: dest, Args: args}, memEnv(map[string]string{"/home/u/.ssh/config": config}))
	if err != nil {
		t.Fatalf("Resolve(%q): %v", dest, err)
	}
	return r
}

func resolveErr(t *testing.T, files map[string]string, dest string, args ...string) string {
	t.Helper()
	_, err := Resolve(Request{Destination: dest, Args: args}, memEnv(files))
	if err == nil {
		t.Fatalf("Resolve(%q) gave no error", dest)
	}
	return err.Error()
}

func TestTheFirstValueOfADirectiveWins(t *testing.T) {
	r := resolve(t, "User first\nHost h\n User second\n Port 2\nHost *\n Port 3\n", "h")
	if r.User != "first" || r.Port != 2 {
		t.Errorf("user %q port %d, want first 2", r.User, r.Port)
	}
}

func TestEveryIdentityFileIsKeptInOrder(t *testing.T) {
	r := resolve(t, "IdentityFile /a\nHost h\n IdentityFile /b\nHost *\n IdentityFile ~/c\n", "h", "-i", "/z")
	want := []string{"/z", "/a", "/b", "/home/u/c"}
	if !slices.Equal(r.IdentityFiles, want) {
		t.Errorf("identity files %q, want %q", r.IdentityFiles, want)
	}
}

func TestAHostLineMatchesWhenOnePatternMatchesAndNoNegatedPatternDoes(t *testing.T) {
	config := "Host a* b !ab\n User x\n"
	for host, want := range map[string]string{"a1": "x", "b": "x", "ab": "local", "c": "local", "A1": "local"} {
		if r := resolve(t, config, host); r.User != want {
			t.Errorf("host %q: user %q, want %q", host, r.User, want)
		}
	}
	if r := resolve(t, "Host !a\n User x\n", "b"); r.User != "local" {
		t.Errorf("a Host line of only negated patterns matched")
	}
}

func TestHostNameExpandsTheHostAsTypedAndIsLowerCased(t *testing.T) {
	r := resolve(t, "Host Dan*\n HostName %h.LAN\n", "Dan-Desktop")
	if r.Host != "Dan-Desktop" || r.HostName != "dan-desktop.lan" {
		t.Errorf("host %q hostname %q", r.Host, r.HostName)
	}
	if r := resolve(t, "", "MiXeD"); r.HostName != "mixed" {
		t.Errorf("hostname %q, want mixed", r.HostName)
	}
}

func TestProxyCommandExpandsTheHostNameThePortTheUserAndPercent(t *testing.T) {
	r := resolve(t, "ProxyCommand wake \"%h\" %p %r 100%% # not a comment\nHostName real\nPort 2200\nUser bob\n", "alias")
	want := `wake "real" 2200 bob 100% # not a comment`
	if r.ProxyCommand != want {
		t.Errorf("proxy command %q, want %q", r.ProxyCommand, want)
	}
	if r := resolve(t, "ProxyCommand none\nProxyCommand x\n", "h"); r.ProxyCommand != "" {
		t.Errorf("ProxyCommand none gave %q", r.ProxyCommand)
	}
}

func TestAnUnknownTokenIsAnError(t *testing.T) {
	for _, config := range []string{"ProxyCommand x %d\n", "HostName %p\n", "IdentityFile /k/%\n", "UserKnownHostsFile /%f\n", "IdentityAgent /%x\n",
		// memEnv knows no local user ID and no local host name.
		"IdentityFile /k/%i\n", "IdentityAgent /%C\n"} {
		msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
		if !strings.Contains(msg, "/home/u/.ssh/config:1") {
			t.Errorf("%q: the error %q does not name the line", config, msg)
		}
	}
	// A directive with no tokens takes % as a plain character.
	if r := resolve(t, "StrictHostKeyChecking yes\nGlobalKnownHostsFile /100%\n", "h"); r.GlobalKnownHosts[0] != "/100%" {
		t.Errorf("global known hosts %q", r.GlobalKnownHosts)
	}
}

func TestTokensTakeValuesFromLaterLines(t *testing.T) {
	r := resolve(t, "IdentityFile /k/%r@%h:%p\nUserKnownHostsFile ~/kh/%h /x/%p\nHost h\n User bob\n Port 7\n HostName H.example\n", "h")
	if want := "/k/bob@h.example:7"; r.IdentityFiles[0] != want {
		t.Errorf("identity file %q, want %q", r.IdentityFiles[0], want)
	}
	if want := []string{"/home/u/kh/h.example", "/x/7"}; !slices.Equal(r.UserKnownHosts, want) {
		t.Errorf("known hosts %q, want %q", r.UserKnownHosts, want)
	}
}

func TestTheDefaultsAreThoseOfSSHConfig(t *testing.T) {
	r := resolve(t, "", "h")
	want := Resolved{
		Host: "h", HostName: "h", Port: 22, User: "local",
		IdentityFiles:         []string{"/home/u/.ssh/id_rsa", "/home/u/.ssh/id_ecdsa", "/home/u/.ssh/id_ecdsa_sk", "/home/u/.ssh/id_ed25519", "/home/u/.ssh/id_ed25519_sk", "/home/u/.ssh/id_mldsa44_ed25519"},
		StrictHostKeyChecking: "ask",
		UserKnownHosts:        []string{"/home/u/.ssh/known_hosts", "/home/u/.ssh/known_hosts2"},
		GlobalKnownHosts:      []string{"/etc/ssh/ssh_known_hosts", "/etc/ssh/ssh_known_hosts2"},
		ForwardUI:             ForwardUIRefuse,
	}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("got %+v\nwant %+v", r, want)
	}
}

// Dan's nix-config shape (ssh.md §9).
func TestDansConfigResolvesAPinnedHost(t *testing.T) {
	config := `Host dan-blade dan-desktop
  HostName %h.lan
  IdentityFile ~/.ssh/id_ed25519_sk.pub
  IdentitiesOnly yes
  ForwardAgent yes
  StrictHostKeyChecking yes
  UserKnownHostsFile none
  ConnectTimeout 5
  ProxyCommand wake-proxy %h %p

Host *
  ForwardAgent no
  ServerAliveInterval 30
`
	files := map[string]string{"/home/u/.ssh/config": config, "/etc/ssh/ssh_config": "Host *\nGlobalKnownHostsFile /etc/ssh/ssh_known_hosts\nForwardX11 no\n"}
	r, err := Resolve(Request{Destination: "dan-desktop"}, memEnv(files))
	if err != nil {
		t.Fatal(err)
	}
	want := Resolved{
		Host: "dan-desktop", HostName: "dan-desktop.lan", Port: 22, User: "local",
		IdentityFiles: []string{"/home/u/.ssh/id_ed25519_sk.pub"}, IdentitiesOnly: true,
		ForwardAgent: true, ConnectTimeout: 5 * time.Second, StrictHostKeyChecking: "true",
		GlobalKnownHosts: []string{"/etc/ssh/ssh_known_hosts"}, ProxyCommand: "wake-proxy dan-desktop.lan 22",
		ForwardUI: ForwardUIRefuse,
	}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("got %+v\nwant %+v", r, want)
	}
}

func TestTheDestinationGivesTheUserAndThePort(t *testing.T) {
	for _, c := range []struct {
		dest, user, host string
		port             int
	}{
		{"a@b@h", "a@b", "h", 22},
		{"ssh://bob@h:2222", "bob", "h", 2222},
		{"ssh://[::1]:7", "local", "::1", 7},
		{"ssh://h", "local", "h", 22},
		{"h:8", "local", "h:8", 22},
	} {
		r := resolve(t, "Port 9\nUser cfg\n", c.dest)
		wantUser := c.user
		if wantUser == "local" {
			wantUser = "cfg"
		}
		wantPort := c.port
		if wantPort == 22 {
			wantPort = 9
		}
		if r.User != wantUser || r.HostName != c.host || r.Port != wantPort {
			t.Errorf("%q: %s@%s:%d, want %s@%s:%d", c.dest, r.User, r.HostName, r.Port, wantUser, c.host, wantPort)
		}
	}
	for _, dest := range []string{"", "-oProxyCommand=x", "@h", "a b", "ssh://h:", "ssh://h:0", "ssh://h/path", "ssh://[::1", "ssh://h:x"} {
		resolveErr(t, map[string]string{}, dest)
	}
}

func TestTheFirstCommandLineOptionWinsOverTheDestination(t *testing.T) {
	r := resolve(t, "", "ssh://d@h:5", "-l", "a", "-o", "User=b", "-o", "Port 6", "-p", "7")
	if r.User != "a" || r.Port != 6 {
		t.Errorf("user %q port %d, want a 6", r.User, r.Port)
	}
}

func TestDashAAndDashLowerAOverrideForwardAgent(t *testing.T) {
	files := map[string]string{"/home/u/.ssh/config": "ForwardAgent yes\n"}
	for agent, want := range map[byte]bool{0: true, 'A': true, 'a': false} {
		r, err := Resolve(Request{Destination: "h", Agent: agent}, memEnv(files))
		if err != nil || r.ForwardAgent != want {
			t.Errorf("agent %q: forward %v %v, want %v", agent, r.ForwardAgent, err, want)
		}
	}
}

func TestAnSSHOptionOutsideTheSubsetIsAnError(t *testing.T) {
	for _, args := range [][]string{{"-4"}, {"-o", "KnownHostsCommand=x"}, {"-o", "Host=x"}, {"-o", "Include=/x"}, {"-o", "=x"}, {"-p"}, {"-F", "/a", "-F", "/b"}} {
		resolveErr(t, map[string]string{}, "h", args...)
	}
	// An ignored directive is accepted on the command line (ssh.md §8).
	resolve(t, "", "h", "-o", "ServerAliveInterval=5")
}

func TestDashFReplacesTheUserAndTheSystemFiles(t *testing.T) {
	files := map[string]string{"/cfg": "User f\n", "/home/u/.ssh/config": "Port 1\n", "/etc/ssh/ssh_config": "Port 2\n"}
	r, err := Resolve(Request{Destination: "h", Args: []string{"-F", "/cfg"}}, memEnv(files))
	if err != nil || r.User != "f" || r.Port != 22 {
		t.Errorf("user %q port %d %v", r.User, r.Port, err)
	}
	resolveErr(t, map[string]string{}, "h", "-F", "/missing")
	// Without -F, the user file comes before the system file, and a
	// missing user file is skipped.
	r, err = Resolve(Request{Destination: "h"}, memEnv(map[string]string{"/etc/ssh/ssh_config": "Port 2\nUser s\n"}))
	if err != nil || r.User != "s" || r.Port != 2 {
		t.Errorf("user %q port %d %v", r.User, r.Port, err)
	}
}

func TestIncludeReadsGlobsInLexicalOrderAndRelativePathsFromDotSSH(t *testing.T) {
	files := map[string]string{
		"/home/u/.ssh/config":     "Include conf.d/* /abs ~/.ssh/missing\nUser main\n",
		"/home/u/.ssh/conf.d/b":   "IdentityFile /b\n",
		"/home/u/.ssh/conf.d/a":   "IdentityFile /a\n",
		"/abs":                    "IdentityFile /abs\n",
		"/etc/ssh/ssh_config":     "Include sys.d/*.conf\n",
		"/etc/ssh/sys.d/one.conf": "IdentityFile /sys\n",
	}
	r, err := Resolve(Request{Destination: "h"}, memEnv(files))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/a", "/b", "/abs", "/sys"}; !slices.Equal(r.IdentityFiles, want) {
		t.Errorf("identity files %q, want %q", r.IdentityFiles, want)
	}
}

func TestAHostLineInAnIncludedFileEndsWithThatFile(t *testing.T) {
	files := map[string]string{
		"/home/u/.ssh/config": "Host a\nInclude /inc\nUser after\nHost b\nInclude /inc\n",
		"/inc":                "Port 7\nHost other\nUser zz\n",
	}
	r, err := Resolve(Request{Destination: "a"}, memEnv(files))
	if err != nil || r.Port != 7 || r.User != "after" {
		t.Errorf("a: port %d user %q %v, want 7 after", r.Port, r.User, err)
	}
	r, err = Resolve(Request{Destination: "c"}, memEnv(files))
	if err != nil || r.Port != 22 {
		t.Errorf("c: an Include in a block that does not apply was read: port %d %v", r.Port, err)
	}
}

func TestAnIncludeLoopIsAnError(t *testing.T) {
	msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": "Include /x\n", "/x": "Include /y\n", "/y": "Include /x\n"}, "h")
	if !strings.Contains(msg, "includes itself") {
		t.Errorf("error %q", msg)
	}
}

func TestIncludeDepthIsBounded(t *testing.T) {
	// A chain of different files, each including the next.
	files := map[string]string{"/home/u/.ssh/config": "Include /f0\n"}
	for i := range maxDepth + 2 {
		files[fmt.Sprintf("/f%d", i)] = fmt.Sprintf("Include /f%d\n", i+1)
	}
	if msg := resolveErr(t, files, "h"); !strings.Contains(msg, "nested more than") {
		t.Errorf("error %q", msg)
	}
}

func TestAnUnsupportedDirectiveIsAnErrorOnlyInABlockThatApplies(t *testing.T) {
	config := "Host unix/* vsock/*\n ProxyUseFdpass yes\n HostKeyAlias x\nHost h\n CertificateFile j\n"
	resolve(t, config, "ok")
	msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
	if want := "/home/u/.ssh/config:5: mosey's own SSH does not support CertificateFile"; msg != want {
		t.Errorf("error %q, want %q", msg, want)
	}
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "AddressFamily inet\n"}, "h")
	resolve(t, "AddressFamily any\nForwardX11 no\nControlMaster auto\n", "h")
}

// NixOS's /etc/ssh/ssh_config includes systemd's file, whose block for
// unix/* has ProxyUseFdpass (ssh.md §3.5).
func TestTheSystemdBlockInNixOSSystemConfigIsNoError(t *testing.T) {
	files := map[string]string{
		"/etc/ssh/ssh_config":                    "Host *\nInclude /nix/store/x/20-systemd-ssh-proxy.conf\nGlobalKnownHostsFile /etc/ssh/ssh_known_hosts\nForwardX11 no\n",
		"/nix/store/x/20-systemd-ssh-proxy.conf": "Host unix/* vsock/* vsock-mux/*\n    ProxyCommand /run/current-system/systemd/lib/systemd/systemd-ssh-proxy %h %p\n    ProxyUseFdpass yes\n    CheckHostIP no\nHost .host\n    ProxyCommand /x %h\n",
	}
	r, err := Resolve(Request{Destination: "dan-desktop"}, memEnv(files))
	if err != nil || r.ProxyCommand != "" || !slices.Equal(r.GlobalKnownHosts, []string{"/etc/ssh/ssh_known_hosts"}) {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := Resolve(Request{Destination: "unix/run/x"}, memEnv(files)); err == nil {
		t.Errorf("ProxyUseFdpass in a block that applies gave no error")
	}
}

func TestASupportedValueIsCheckedInEveryBlock(t *testing.T) {
	for _, line := range []string{"Port abc", "Port 0", "Port 65536", "ForwardAgent maybe", "ConnectTimeout 1s1s", "StrictHostKeyChecking sometimes", "User", "User a b", "UserKnownHostsFile none /x", "ProxyCommand"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": "Host other\n " + line + "\n"}, "h")
	}
}

func TestStrictHostKeyCheckingIsKeptAsSSHPrintsIt(t *testing.T) {
	for in, want := range map[string]string{"yes": "true", "no": "false", "off": "false", "ask": "ask", "accept-new": "accept-new", "TRUE": "true"} {
		if r := resolve(t, "StrictHostKeyChecking "+in+"\n", "h"); r.StrictHostKeyChecking != want {
			t.Errorf("%s: %q, want %q", in, r.StrictHostKeyChecking, want)
		}
	}
}

func TestConnectTimeoutNoneAndZeroAreTheOSDefault(t *testing.T) {
	for in, want := range map[string]time.Duration{"none": 0, "0": 0, "10": 10 * time.Second} {
		if r := resolve(t, "ConnectTimeout "+in+"\n", "h"); r.ConnectTimeout != want {
			t.Errorf("%s: %v, want %v", in, r.ConnectTimeout, want)
		}
	}
}

func TestTildeUserIsRefused(t *testing.T) {
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "IdentityFile ~root/k\n"}, "h")
}

func TestTheBoundsHold(t *testing.T) {
	big := strings.Repeat("# x\n", MaxFile/4+1)
	resolveErr(t, map[string]string{"/home/u/.ssh/config": big}, "h")
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "User " + strings.Repeat("u", maxLine) + "\n"}, "h")
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "Host" + strings.Repeat(" p", maxPatterns+1) + "\n"}, "h")
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "HostName " + strings.Repeat("%h", 1000) + "\n"}, strings.Repeat("h", 100))
	files := map[string]string{"/home/u/.ssh/config": "Include /f/*\n"}
	for i := range maxFiles + 1 {
		files["/f/"+strings.Repeat("x", i+1)] = ""
	}
	resolveErr(t, files, "h")
}

func TestLexReadsKeywordsQuotesEqualsAndComments(t *testing.T) {
	for in, want := range map[string]line{
		"  User = bob":             {keyword: "User", key: "user", args: []string{"bob"}, rest: "bob"},
		"HOST=a b":                 {keyword: "HOST", key: "host", args: []string{"a", "b"}, rest: "a b"},
		"\tIdentityFile \"/a b\" ": {keyword: "IdentityFile", key: "identityfile", args: []string{"/a b"}, rest: `"/a b"`},
		"User bob # comment":       {keyword: "User", key: "user", args: []string{"bob"}, rest: "bob # comment"},
		"HostName h#x\r":           {keyword: "HostName", key: "hostname", args: []string{"h#x"}, rest: "h#x"},
		`ProxyCommand a "b # c`:    {keyword: "ProxyCommand", key: "proxycommand", rest: `a "b # c`},
	} {
		got, err := lex(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("lex(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "   ", "# c", "  #c"} {
		if _, err := lex(in); err != errEmpty {
			t.Errorf("lex(%q): %v, want errEmpty", in, err)
		}
	}
	for _, in := range []string{"User \"a", "User a\"b", "User 'a", "1User x", "User\x00x", "Us-er x"} {
		if _, err := lex(in); err == nil || err == errEmpty {
			t.Errorf("lex(%q) gave no error", in)
		}
	}
}

func TestMatchPatternTakesStarAndQuestionMark(t *testing.T) {
	for _, c := range []struct {
		p, s string
		want bool
	}{
		{"*", "", true}, {"*", "abc", true}, {"a*c", "abbbc", true}, {"a*c", "abcd", false},
		{"?", "", false}, {"?", "a", true}, {"a?c", "abc", true}, {"*.lan", "x.lan", true},
		{"**a**", "bab", true}, {"*a*b", "xaxbxb", true}, {"a", "A", false}, {"", "", true}, {"", "a", false},
	} {
		if got := matchPattern(c.p, c.s); got != c.want {
			t.Errorf("matchPattern(%q, %q) = %v", c.p, c.s, got)
		}
	}
}
