package sshconfig

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// hostEnv is OSEnv with this machine's uid and name, which ssh -G reads
// for %i, %l, %L and %C, as app gives them from what main read. Each
// test sets the home and the user itself.
func hostEnv() Env {
	e := Env{UID: strconv.Itoa(os.Getuid())}
	e.LocalHost, _ = os.Hostname()
	return OSEnv(e)
}

// sshG runs `ssh -F config -G args -- dest`, which reads only config
// (-F makes ssh skip ~/.ssh/config and the system file) and connects to
// nothing. It returns the lines of ssh's answer by keyword.
func sshG(t *testing.T, ssh, config, dest string, args []string) map[string][]string {
	t.Helper()
	argv := append([]string{"-F", config, "-G"}, args...)
	cmd := exec.CommandContext(t.Context(), ssh, append(argv, "--", dest)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), testVar + "=" + testVarValue}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ssh -G %q: %v: %s", dest, err, stderr.Bytes())
	}
	m := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), " ")
		m[k] = append(m[k], v)
	}
	return m
}

// specOpenSSH is the OpenSSH release whose behaviour ssh.md documents
// and mosey follows (the "[ssh: checked black-box, OpenSSH 10.6p2]" tags
// in ssh.md §3). An older ssh is not wrong, but mosey does not follow it.
// For example, Apple's OpenSSH_9.9p2 on macOS 15 lists id_xmss and id_dsa
// as defaults. It also accepts $ and \ in a user from the command line,
// and a comma in a host [M: dan-mac, 2026-12-02]. So the agreement tests
// compare only with OpenSSH of this release or newer, and skip for any
// other ssh. If a newer ssh disagrees, the test fails: ssh.md must then
// record the change.
var specOpenSSH = [2]int{10, 6}

// openSSHVersion reads the major and minor release from `ssh -V`, such as
// "OpenSSH_10.6p2, OpenSSL 3.6.5 29 Sep 2026". It returns false for an
// ssh that is not OpenSSH.
func openSSHVersion(ssh string) ([2]int, bool) {
	out, err := exec.Command(ssh, "-V").CombinedOutput() // ssh -V writes to stderr
	if err != nil {
		return [2]int{}, false
	}
	m := regexp.MustCompile(`^OpenSSH_(\d+)\.(\d+)`).FindSubmatch(out)
	if m == nil {
		return [2]int{}, false
	}
	major, err1 := strconv.Atoi(string(m[1]))
	minor, err2 := strconv.Atoi(string(m[2]))
	if err1 != nil || err2 != nil {
		return [2]int{}, false
	}
	return [2]int{major, minor}, true
}

// lookSSH finds the ssh to compare with. It skips the test unless that
// ssh is OpenSSH specOpenSSH or newer, on a Unix host.
//
// On Windows it always skips. The tests give mosey the Unix rules (a
// slash home, a bare user name), and ssh.md documents the Unix OpenSSH.
// An ssh on a Windows PATH is a port with other rules: CI's runner has
// Git for Windows' OpenSSH 10, which gives Windows paths, while
// user.Current gives DOMAIN\user there. A difference says nothing about
// the rules these tests check.
func lookSSH(t *testing.T) (string, string) {
	if runtime.GOOS == "windows" {
		t.Skip("the ssh of a Windows host is a port whose rules differ from the Unix rules these tests pin")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh on PATH")
	}
	v, ok := openSSHVersion(ssh)
	if !ok {
		t.Skipf("%s is not OpenSSH; ssh.md documents OpenSSH %d.%d", ssh, specOpenSSH[0], specOpenSSH[1])
	}
	if v[0] < specOpenSSH[0] || v[0] == specOpenSSH[0] && v[1] < specOpenSSH[1] {
		t.Skipf("%s is OpenSSH %d.%d; ssh.md documents OpenSSH %d.%d, so the tests compare only with that release or newer",
			ssh, v[0], v[1], specOpenSSH[0], specOpenSSH[1])
	}
	u, err := user.Current()
	if err != nil {
		t.Skipf("no local user name to compare with ssh's: %v", err)
	}
	return ssh, u.Username
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// The fixtures use absolute paths only: ssh expands ~ from the password
// database, and these tests give Env a home of their own (ssh.md §9).
// Each ends with the known-hosts files and an IdentityFile, so that no
// value of ssh's comes from the real home directory.
func TestResolveAgreesWithSSHG(t *testing.T) {
	ssh, local := lookSSH(t)
	dir := t.TempDir()
	id := filepath.Join(dir, "id")
	if err := os.WriteFile(id, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inc"), []byte("Port 7\nHost other\nUser zz\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"b", "a"} {
		if err := os.WriteFile(filepath.Join(dir, "d", n), []byte("IdentityFile "+filepath.Join(dir, n)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tail := "\nHost *\n UserKnownHostsFile D/kh/%h D/kh2\n GlobalKnownHostsFile D/g\n IdentityFile D/k/%r@%h:%p\n"
	cases := []struct {
		name, config, dest string
		args               []string
	}{
		{"nix-config", "Host dan-blade dan-desktop\n HostName %h.lan\n IdentityFile D/sk.pub\n IdentitiesOnly yes\n ForwardAgent yes\n StrictHostKeyChecking yes\n ConnectTimeout 5\n ProxyCommand wake %h %p %r 100%% \"q\" # c\n", "dan-desktop", nil},
		{"the case of the host", "Host Dan*\n HostName %h.LAN\n Port 1\nHost dan*\n Port 2\n", "Dan-Desktop", nil},
		{"negated patterns", "Host a* !ab\n User x\nHost !c\n Port 3\n", "ab", nil},
		{"command line first", "User cfg\nPort 9\n", "ssh://d@h:5", []string{"-l", "a", "-o", "User=b", "-o", "Port 6", "-p", "7", "-i", id}},
		{"destination before files", "User cfg\nPort 9\n", "d@h", nil},
		{"include ends its block", "Host a\nInclude D/inc\nUser after\nInclude D/d/*\n", "a", nil},
		{"include not read", "Host a\nInclude D/inc\n", "b", nil},
		{"agent off", "ForwardAgent yes\nStrictHostKeyChecking off\nConnectTimeout 0\nUserKnownHostsFile none\nGlobalKnownHostsFile none\n", "h", []string{"-a"}},
		{"agent on", "ForwardAgent no\nStrictHostKeyChecking accept-new\nProxyCommand none\n", "H", []string{"-A"}},
		{"quotes and escapes", "Host 'quoted' \"other\"\n HostName 'Real'\n User a\\ b\n Port '2'2\n", "quoted", nil},
		{"time formats and none in capitals", "ConnectTimeout 1h30m\nProxyCommand NONE\nPort +22\n", "h", nil},
		{"a timeout in a block that does not apply", "Host nomatch\n ConnectTimeout 7200\n", "h", nil},
		{"global files as written, variables in user files", "GlobalKnownHostsFile /x/%h ~/g\nUserKnownHostsFile ${" + testVar + "}/kh %%${" + testVar + "}\nIdentityFile ${" + testVar + "}/k\n", "h", nil},
		{"an include in a block that does not apply", "Host nomatch\n Include D/inc\n", "a", nil},
		{"match criteria", "Host a\n HostName %h.lan\nMatch host A.LAN user LOCAL\n Port 5\nMatch originalhost A,!b localuser LOCAL\n User m\n" +
			"Match !host x canonical\n Port 6\nMatch host=a.lan !localuser=LOCAL\n ConnectTimeout 3\n", "A", nil},
		{"a match that cannot apply holds anything", "Match localuser nobody-LOCAL exec false\n ProxyJump x\n HostkeyAlgorithms +ssh-rsa\n", "a", nil},
		{"the final pass", "Host a\n HostName b\nHost b\n Port 7\n IdentityFile D/k1\nHost a\n IdentityFile D/k1\n" +
			"Match final host b\n User fin\nMatch canonical\n ConnectTimeout 9\n", "a", nil},
		{"identity agent tokens", "IdentityAgent D/%C/%h/%i/%j/%k/%L/%l/%n/%p/%r/%u/${" + testVar + "}\nHostKeyAlias Alias\nHostName Real\n", "Typed", []string{"-p", "23", "-l", "bob"}},
		{"identity agent tokens with no alias", "IdentityAgent D/%k/%n\n", "Typed", nil},
		{"identity agent none and batch mode", "IdentityAgent none\nBatchMode yes\nPubkeyAuthentication yes\n", "h", nil},
		{"identity agent from a variable", "IdentityAgent $SOME_AGENT\nHostKeyAlias NONE\n", "h", nil},
		{"identity agent from SSH_AUTH_SOCK", "IdentityAgent SSH_AUTH_SOCK\n", "h", nil},
		{"add keys yes and batch mode no", "AddKeysToAgent yes\nBatchMode no\n", "h", nil},
		{"add keys ask", "AddKeysToAgent ASK\nBatchMode TRUE\n", "h", nil},
		{"add keys confirm", "AddKeysToAgent confirm\n", "h", nil},
		{"add keys confirm with a time", "AddKeysToAgent confirm 1h1m\n", "h", nil},
		{"add keys confirm 0", "AddKeysToAgent confirm 0\n", "h", nil},
		{"add keys a time", "AddKeysToAgent 1w\n", "h", nil},
		{"add keys 0", "AddKeysToAgent 00\n", "h", nil},
		{"add keys the largest time", "AddKeysToAgent 2147483647\n", "h", nil},
		{"add keys false", "AddKeysToAgent false\n", "h", nil},
		{"an identity file once", "IdentityFile D/k1\nIdentityFile D/k1\nIdentityFile D/k/%h\nIdentityFile D/k/h\n", "h", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := filepath.Join(t.TempDir(), "config")
			text := strings.ReplaceAll(strings.ReplaceAll(c.config+tail, "D/", dir+"/"), "LOCAL", local)
			if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			req := Request{Destination: c.dest}
			var plain []string
			for i := 0; i < len(c.args); i++ {
				if a := c.args[i]; a == "-A" || a == "-a" {
					req.Agent = a[1]
				} else {
					plain = append(plain, a)
				}
			}
			req.Args = append([]string{"-F", config}, plain...)
			env := hostEnv()
			env.Home, env.LocalUser, env.System = t.TempDir(), local, ""
			env.LookupEnv = testLookupEnv
			r, err := Resolve(req, env)
			if err != nil {
				t.Fatal(err)
			}
			g := sshG(t, ssh, config, c.dest, c.args)
			one := func(k string) string { return strings.Join(g[k], "\n") }
			files := func(fs []string) string {
				if len(fs) == 0 {
					return "none"
				}
				return strings.Join(fs, " ")
			}
			// ssh -G prints IdentityFile and ProxyCommand before their
			// expansion, with its own host name, port and user.
			t3 := tokens{'h': one("hostname"), 'p': one("port"), 'r': one("user")}
			var ids []string
			for _, s := range g["identityfile"] {
				p, err := expand(s, t3, testLookupEnv)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, p)
			}
			proxy := one("proxycommand")
			if proxy != "" {
				if proxy, err = expand(proxy, t3, nil); err != nil {
					t.Fatal(err)
				}
			}
			timeout := one("connecttimeout")
			if timeout == "none" {
				timeout = "0"
			}
			for _, k := range []struct{ key, ssh, ours string }{
				{"host", one("host"), r.Host},
				{"hostname", one("hostname"), r.HostName},
				{"port", one("port"), strconv.Itoa(r.Port)},
				{"user", one("user"), r.User},
				{"identityfile", strings.Join(ids, " "), strings.Join(r.IdentityFiles, " ")},
				{"identitiesonly", one("identitiesonly"), yesNo(r.IdentitiesOnly)},
				{"forwardagent", one("forwardagent"), yesNo(r.ForwardAgent)},
				{"connecttimeout", timeout, strconv.Itoa(int(r.ConnectTimeout.Seconds()))},
				{"stricthostkeychecking", one("stricthostkeychecking"), r.StrictHostKeyChecking},
				{"userknownhostsfile", one("userknownhostsfile"), files(r.UserKnownHosts)},
				{"globalknownhostsfile", one("globalknownhostsfile"), files(r.GlobalKnownHosts)},
				{"proxycommand", proxy, r.ProxyCommand},
				{"identityagent", one("identityagent"), r.IdentityAgent},
				{"hostkeyalias", one("hostkeyalias"), r.HostKeyAlias},
				{"addkeystoagent", one("addkeystoagent"), r.AddKeysToAgent.String()},
				{"batchmode", one("batchmode"), yesNo(r.BatchMode)},
			} {
				if k.ssh != k.ours {
					t.Errorf("%s: ssh -G says %q, mosey says %q", k.key, k.ssh, k.ours)
				}
			}
		})
	}
}

// ssh -G prints ProxyCommand before its expansion, so this test runs the
// command through ssh to see the expansion ssh really makes. The proxy
// writes its arguments to a file and exits; ssh then fails, as it reads
// no SSH banner. Every file ssh could read is under t.TempDir(), and the
// agent is off.
func TestProxyCommandExpandsAsSSHRunsIt(t *testing.T) {
	ssh, local := lookSSH(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "proxy.sh")
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(script, []byte("printf '%s\\n' \"$*\" > "+out+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	text := "Host alias\n HostName Real.Example\n Port 2200\n" +
		"Host *\n ProxyCommand /bin/sh " + script + " %h %n %p %r 100%%\n" +
		" UserKnownHostsFile " + dir + "/kh\n GlobalKnownHostsFile " + dir + "/g\n IdentityFile " + dir + "/id\n" +
		" IdentityAgent none\n BatchMode yes\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), ssh, "-F", config, "--", "alias", "true")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	_ = cmd.Run() // ssh fails with no banner; the file is the result
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the proxy did not run: %v", err)
	}
	env := hostEnv()
	env.Home, env.LocalUser, env.System = t.TempDir(), local, ""
	env.ReadFile = func(string) ([]byte, error) { return []byte(text), nil }
	r, err := Resolve(Request{Destination: "alias", Args: []string{"-F", config}}, env)
	if err != nil {
		t.Fatal(err)
	}
	want := "/bin/sh " + script + " " + strings.TrimSuffix(string(got), "\n")
	if r.ProxyCommand != want {
		t.Errorf("mosey's ProxyCommand %q, ssh ran %q", r.ProxyCommand, want)
	}
}
