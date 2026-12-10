package sshconfig

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sshGOK is sshG for a case that ssh may refuse: it gives ssh's lines,
// or false when ssh exits with an error.
func sshGOK(t *testing.T, ssh, config, dest string, args []string) (map[string][]string, bool) {
	t.Helper()
	argv := append([]string{"-F", config, "-G"}, args...)
	cmd := exec.CommandContext(t.Context(), ssh, append(argv, "--", dest)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	m := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), " ")
		m[k] = append(m[k], v)
	}
	return m, true
}

// jumpEnv is the Env of the agreement tests: this machine's uid and name
// for %C, a home of the test's own, and no system file.
func jumpEnv(t *testing.T, local string) Env {
	env := hostEnv()
	env.Home, env.LocalUser, env.System = t.TempDir(), local, ""
	return env
}

// Each row of ssh.md §3.10's table, and the %j and %C facts of §3.3,
// against ssh -G. ssh -G prints every hop but the last as written, and
// the last in normal form, so both sides are compared in normal form.
// IdentityAgent shows %j and %C, because ssh -G prints it expanded.
func TestProxyJumpAgreesWithSSHG(t *testing.T) {
	ssh, local := lookSSH(t)
	cases := []struct {
		name, config, dest string
		args               []string
	}{
		{"config ProxyCommand, then ProxyJump", "ProxyCommand x\nProxyJump j\n", "dest", nil},
		{"config ProxyJump, then ProxyCommand", "ProxyJump j\nProxyCommand x\n", "dest", nil},
		{"-J, config ProxyCommand", "ProxyCommand x\n", "dest", []string{"-J", "j"}},
		{"-J, then -o ProxyCommand", "", "dest", []string{"-J", "a", "-o", "ProxyCommand=x"}},
		{"-o ProxyJump, then -o ProxyCommand", "", "dest", []string{"-o", "ProxyJump=a", "-o", "ProxyCommand=x"}},
		{"-o ProxyCommand, then -J", "", "dest", []string{"-o", "ProxyCommand=x", "-J", "a"}},
		{"-J none, config ProxyJump, then ProxyCommand", "ProxyJump j\nProxyCommand x\n", "dest", []string{"-J", "none"}},
		{"-o ProxyCommand=none, config ProxyJump", "ProxyJump j\n", "dest", []string{"-o", "ProxyCommand=none"}},
		{"two hops with a user, a port and IPv6", "", "c", []string{"-J", "u1@a:2201,[::1]:2202"}},
		{"-o ProxyCommand=none, then -J", "", "dest", []string{"-o", "ProxyCommand=none", "-J", "a"}},
		{"two -J", "", "dest", []string{"-J", "a", "-J", "b"}},
		{"-o ProxyJump, then -J", "", "dest", []string{"-o", "ProxyJump=b", "-J", "a"}},
		{"-o ProxyJump=none, then -J", "", "dest", []string{"-o", "ProxyJump=none", "-J", "a"}},
		{"-J, then -o ProxyJump", "", "dest", []string{"-J", "a", "-o", "ProxyJump=b"}},
		{"ssh:// in normal form", "", "dest", []string{"-J", "ssh://u@j:022/"}},
		{"a service name and an empty port", "ProxyJump a:,b:http\n", "dest", nil},
		{"none in capitals", "ProxyJump NONE\nProxyCommand x\n", "dest", nil},
		{"%j is the last hop's host as written", "Host dest\n ProxyJump u@a:1,V@[::1]:2\n", "dest", nil},
		{"%j keeps the tokens", "ProxyJump u%r@j%h\n", "dest", []string{"-l", "bob"}},
		{"a bad list in a block that does not apply", "Host nomatch\n ProxyJump a,,b\n", "dest", nil},
		{"a port with a token", "ProxyJump j:%p\n", "dest", nil},
		{"a bracket in ssh://", "", "dest", []string{"-J", "ssh://[::1]:22"}},
		{"a shell character from the command line", "", "dest", []string{"-J", "a;b"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := filepath.Join(t.TempDir(), "config")
			text := c.config + "IdentityAgent /agent/%j/%C\n"
			if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := Resolve(Request{Destination: c.dest, Args: append([]string{"-F", config}, c.args...)}, jumpEnv(t, local))
			g, ok := sshGOK(t, ssh, config, c.dest, c.args)
			if ok != (err == nil) {
				t.Fatalf("ssh -G ok %v, mosey: %v", ok, err)
			}
			if !ok {
				return
			}
			jump := ""
			if s := strings.Join(g["proxyjump"], "\n"); s != "" {
				hops, err := ParseProxyJump(s)
				if err != nil {
					t.Fatalf("ssh -G printed proxyjump %q: %v", s, err)
				}
				jump = FormatHops(hops)
			}
			for _, k := range []struct{ key, ssh, ours string }{
				{"proxyjump", jump, r.ProxyJumpText},
				{"proxycommand", strings.Join(g["proxycommand"], "\n"), r.ProxyCommand},
				{"identityagent", strings.Join(g["identityagent"], "\n"), r.IdentityAgent},
			} {
				if k.ssh != k.ours {
					t.Errorf("%s: ssh -G says %q, mosey says %q", k.key, k.ssh, k.ours)
				}
			}
		})
	}
}

// The last row of ssh.md §3.10: with -F f, a hop defined only in f is
// resolved from f. mosey's hop request agrees with ssh -G -F f for the
// hop.
func TestAHopResolvesFromDashFAsSSHGResolvesIt(t *testing.T) {
	ssh, local := lookSSH(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "f")
	text := "Host a\n HostName A.Lan\n User au\n Port 2\n ProxyCommand wake %h %p\n IdentityFile " + dir + "/ka\n" +
		"Host b\n ProxyJump ju@a:7\n" +
		"Host *\n UserKnownHostsFile " + dir + "/kh\n GlobalKnownHostsFile " + dir + "/g\n IdentityAgent none\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	req := Request{Destination: "b", Args: []string{"-F", config, "-l", "cmd", "-p", "9"}}
	r, err := Resolve(req, jumpEnv(t, local))
	if err != nil || len(r.ProxyJump) != 1 {
		t.Fatalf("%+v %v", r.ProxyJump, err)
	}
	h, err := Resolve(req.ForHop(r.ProxyJump[0]), jumpEnv(t, local))
	if err != nil {
		t.Fatal(err)
	}
	// ssh -G for the hop, as ssh resolves it: the hop's user and port
	// from its text, and only -F from the command line.
	g := sshG(t, ssh, config, "a", []string{"-l", "ju", "-p", "7"})
	proxy, err := expand(strings.Join(g["proxycommand"], ""), tokens{'h': g["hostname"][0], 'p': g["port"][0]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct{ key, ssh, ours string }{
		{"hostname", g["hostname"][0], h.HostName},
		{"user", g["user"][0], h.User},
		{"port", g["port"][0], strconv.Itoa(h.Port)},
		{"proxycommand", proxy, h.ProxyCommand},
		{"identityfile", dir + "/ka", strings.Join(h.IdentityFiles, " ")},
	} {
		if k.ssh != k.ours {
			t.Errorf("%s: ssh -G says %q, mosey says %q", k.key, k.ssh, k.ours)
		}
	}
}

// ssh -G prints ProxyJump before its expansion, so this test runs ssh to
// see the hop it really makes. ssh runs a second ssh for the hop, with
// -F; the hop's ProxyCommand in f writes its arguments to a file and
// exits, and ssh then fails, as it reads no SSH banner. Every file ssh
// could read is under t.TempDir(), and the agent is off.
func TestAHopExpandsAndResolvesAsSSHRunsIt(t *testing.T) {
	ssh, local := lookSSH(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "proxy.sh")
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(script, []byte("printf '%s\\n' \"$*\" > "+out+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "f")
	text := "Host dest\n HostName Real\n Port 2200\n User ru\n ProxyJump u%r@j-%h-%n-%p-%r-%%:2201\n" +
		"Host j-*\n ProxyCommand /bin/sh " + script + " n=%n h=%h p=%p r=%r\n" +
		"Host *\n UserKnownHostsFile " + dir + "/kh\n GlobalKnownHostsFile " + dir + "/g\n IdentityFile " + dir + "/id\n" +
		" IdentityAgent none\n BatchMode yes\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), ssh, "-F", config, "--", "dest", "true")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	_ = cmd.Run() // ssh fails with no banner; the file is the result
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the hop's proxy did not run: %v", err)
	}
	req := Request{Destination: "dest", Args: []string{"-F", config}}
	r, err := Resolve(req, jumpEnv(t, local))
	if err != nil || len(r.ProxyJump) != 1 {
		t.Fatalf("%+v %v", r.ProxyJump, err)
	}
	h, err := Resolve(req.ForHop(r.ProxyJump[0]), jumpEnv(t, local))
	if err != nil {
		t.Fatal(err)
	}
	want := "/bin/sh " + script + " " + strings.TrimSuffix(string(got), "\n")
	if h.ProxyCommand != want {
		t.Errorf("mosey's hop ProxyCommand %q, ssh ran %q", h.ProxyCommand, want)
	}
}
