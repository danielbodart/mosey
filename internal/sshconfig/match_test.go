package sshconfig

import (
	"slices"
	"strings"
	"testing"
)

// Each row was checked black-box against `ssh -G` of OpenSSH 10.6p2 (ssh.md
// §3.7). The local user is "local", as memEnv gives it. port is the port
// that the config gives; 22 is "the block did not apply".
func TestMatchAppliesAsSSHDecides(t *testing.T) {
	cases := []struct {
		name, config, dest string
		port               int
	}{
		{"all", "Match all\n Port 5\n", "a", 5},
		{"not all", "Match !all\n Port 5\n", "a", 22},
		{"criteria in any case", "Match HOST a\n Port 5\n", "a", 5},
		{"name=argument", "Match host=a,b\n Port 5\n", "a", 5},
		{"a negated name=argument", "Match !host=b\n Port 5\n", "a", 5},
		{"host is the host name so far", "Host a\n HostName %h.lan\nMatch host a.lan\n Port 5\n", "a", 5},
		{"host before the HostName line is the host", "Match host a.lan\n Port 5\nHost a\n HostName %h.lan\n", "a", 22},
		{"host ignores case", "Match host A\n Port 5\n", "a", 5},
		{"host ignores the case of the host", "Match host a\n Port 5\n", "A", 5},
		{"a host list with a negated pattern", "Match host *,!b*\n Port 5\n", "b1", 22},
		{"a negated pattern ignores case", "Match host *,!B*\n Port 5\n", "b1", 22},
		{"a list of only negated patterns never matches", "Match host !b\n Port 5\n", "a", 22},
		{"a negated criterion", "Match !host b\n Port 5\n", "a", 5},
		{"a trailing comma", "Match host a,\n Port 5\n", "a", 5},
		{"originalhost is the host as typed", "Host a\n HostName b\nMatch originalhost a\n Port 5\n", "a", 5},
		{"originalhost ignores case", "Match originalhost a\n Port 5\n", "A", 5},
		{"user is the user so far", "User bob\nMatch user bob\n Port 5\n", "a", 5},
		{"a later User does not count", "Match user bob\n Port 5\nUser bob\n", "a", 22},
		{"user from the destination", "Match user bob\n Port 5\n", "bob@a", 5},
		{"user is the local user by default", "Match user local\n Port 5\n", "a", 5},
		{"user is case-sensitive", "Match user Bob\n Port 5\n", "bob@a", 22},
		{"localuser", "Match localuser local\n Port 5\n", "a", 5},
		{"localuser is case-sensitive", "Match localuser LOCAL\n Port 5\n", "a", 22},
		{"every criterion must match", "Match host a user x\n Port 5\n", "a", 22},
		{"comma lists in two criteria", "Match host a,b user x,local\n Port 5\n", "a", 5},
		{"a Match line ends a Host block", "Host nomatch\nMatch host a\n Port 5\n", "a", 5},
		{"a Host line ends a Match block", "Match host a\nHost nomatch\n Port 5\n", "a", 22},
		{"a quoted pattern with a space", "Match host \"a b\"\n Port 5\n", "a", 22},
		{"canonical alone never matches", "Match canonical\n Port 5\n", "a", 22},
		{"not canonical", "Match !canonical\n Port 5\n", "a", 5},
		{"canonical matches in the final pass", "Match canonical\n Port 5\nMatch final\n Port 6\n", "a", 5},
		{"canonical all and final all", "Match canonical all\n Port 5\nMatch final all\n Port 6\n", "a", 5},
		{"final applies in the second pass", "Match final\n Port 5\n", "a", 5},
		{"not final applies in the first pass", "Match !final\n Port 5\nMatch final\n Port 6\n", "a", 5},
		{"not final asks for no second pass", "Match !final\n User x\nMatch canonical\n Port 5\n", "a", 22},
		{"final where the block does not apply still asks", "Match host nomatch final\nMatch canonical\n Port 5\n", "a", 5},
		{"the first pass keeps its values", "Host a\n Port 7\nMatch final\n Port 5\n", "a", 7},
		{"the second pass matches Host lines to the host name", "Host b\n Port 7\nHost a\n HostName b\nMatch final\n", "a", 7},
		{"the second pass host name is lower case", "Host Q\n Port 7\nHost a\n HostName Q\nMatch final\n", "a", 22},
		{"final host is the host name of the first pass", "Host a\n HostName b\nMatch final host b\n Port 8\n", "a", 8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if r := resolve(t, c.config, c.dest); r.Port != c.port {
				t.Errorf("port %d, want %d", r.Port, c.port)
			}
		})
	}
}

// In the second pass, the host name is fixed: a HostName line changes
// nothing, and Host lines match the name the first pass gave [ssh: checked
// black-box, OpenSSH 10.6p2].
func TestTheFinalPassKeepsTheHostNameOfTheFirstPass(t *testing.T) {
	for _, c := range []struct{ config, want string }{
		{"Match final\n HostName x\n", "a"},
		{"Host a\n HostName %h.lan\nMatch final\nHost a.lan\n HostName %h.x\n", "a.lan"},
		{"Match host a\n HostName %h.x\nMatch final\n", "a.x"},
	} {
		if r := resolve(t, c.config, "a"); r.HostName != c.want {
			t.Errorf("%q: hostname %q, want %q", c.config, r.HostName, c.want)
		}
	}
	// The second pass reads the same IdentityFile lines, and adds each
	// path once.
	r := resolve(t, "Host a\n IdentityFile /k1\nHost b\n IdentityFile /k2\nHost a\n HostName b\nMatch final\n", "a")
	if want := []string{"/k1", "/k2"}; !slices.Equal(r.IdentityFiles, want) {
		t.Errorf("identity files %q, want %q", r.IdentityFiles, want)
	}
}

// A Match line that ssh refuses fails the file, wherever it is, as ssh
// fails it with "Bad Match condition" [ssh: checked black-box].
func TestABadMatchLineIsAnErrorInEveryBlock(t *testing.T) {
	for _, line := range []string{
		"Match", "Match bogus x", "Match host", "Match host=", "Match host= a", "Match host \"\"",
		"Match all host a", "Match host a all", "Match all all", "Match canonical final all",
		"Match final=x", "Match all=x", "Match !!host b", "Match ! host b", "Match host a, b", "Match exec",
	} {
		files := map[string]string{"/home/u/.ssh/config": "Host nomatch\n Include /inc\n", "/inc": line + "\n"}
		if msg := resolveErr(t, files, "h"); !strings.HasPrefix(msg, "/inc:1: ") {
			t.Errorf("%q: the error %q does not name the line", line, msg)
		}
	}
}

// Rule 1 of ssh.md §3.7: a criterion that mosey cannot test fails the
// connection only when the block may apply to it.
func TestACriterionMoseyCannotTestFailsOnlyWhenTheBlockMayApply(t *testing.T) {
	mayApply := []string{
		"Match exec true\n User x\n",
		"Match host h exec \"test -e /x\"\n User x\n",
		"Match exec true host h\n User x\n",
		"Match !exec true\n",
		"Match localnetwork 10.0.0.0/8\n",
		"Match tagged t\n",
		"Match version OpenSSH_10*\n",
		"Match command uptime\n",
		"Match sessiontype exec\n",
		"Match localuser local exec true\n",
	}
	for _, config := range mayApply {
		msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": "Port 2\n" + config}, "h")
		if !strings.HasPrefix(msg, "/home/u/.ssh/config:2: mosey's own SSH cannot test Match ") {
			t.Errorf("%q: error %q", config, msg)
		}
	}
	cannotApply := []string{
		"Match host other exec true\n User x\n",
		"Match exec true host other\n User x\n",
		"Match exec true !host h\n",
		"Match localuser root exec true\n",
		"Match !localuser local exec true\n",
		"Match canonical exec true\n",
		"Host other\n Include /inc\n",
	}
	for _, config := range cannotApply {
		files := map[string]string{"/home/u/.ssh/config": config, "/inc": "Match exec true\n User x\n"}
		if _, err := Resolve(Request{Destination: "h"}, memEnv(files)); err != nil {
			t.Errorf("%q: %v", config, err)
		}
	}
	// The message names the file, the line and the criterion.
	msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": "Match !exec \"on-vpn\"\n"}, "h")
	if want := "/home/u/.ssh/config:1: mosey's own SSH cannot test Match !exec on-vpn, so it cannot tell if this block applies to h"; msg != want {
		t.Errorf("error %q, want %q", msg, want)
	}
}

// serverSystemConfig is /etc/ssh/ssh_config on Dan's host "server"
// (nix-config hosts/server/auto-upgrade.nix): NixOS's generated lines,
// systemd's include, and the Match block for root's pushes to GitHub.
var serverSystemConfig = map[string]string{
	"/etc/ssh/ssh_config": "# Generated options from other settings\nHost *\n\n" +
		"Include /nix/store/x-systemd/lib/systemd/ssh_config.d/20-systemd-ssh-proxy.conf\n\n" +
		"GlobalKnownHostsFile /etc/ssh/ssh_known_hosts\nForwardX11 no\n\n" +
		"Match localuser root host github.com\n" +
		"  IdentityAgent /run/ssh-tpm-host-agent/sock\n" +
		"  IdentityFile /nix/store/x-ssh-tpm.pub\n" +
		"  IdentitiesOnly yes\n",
	"/nix/store/x-systemd/lib/systemd/ssh_config.d/20-systemd-ssh-proxy.conf": "Host .host machine/.host\n" +
		"        ProxyCommand /nix/store/x-systemd/lib/systemd/systemd-ssh-proxy unix/run/ssh-unix-local/socket %p\n" +
		"        ProxyUseFdpass yes\n        CheckHostIP no\n\n" +
		"Host unix/* unix%* vsock/* vsock%* vsock-mux/* vsock-mux%* machine/* machine%*\n" +
		"        User root\n        ProxyCommand /nix/store/x-systemd/lib/systemd/systemd-ssh-proxy %h %p\n" +
		"        ProxyUseFdpass yes\n        CheckHostIP no\n" +
		"        StrictHostKeyChecking no\n        UserKnownHostsFile /dev/null\n",
	// Dan's own blocks, as home-manager writes them (features/ssh).
	"/home/u/.ssh/config": "Host github.com\n  IdentitiesOnly yes\n  IdentityFile /nix/store/k-dan-desktop.pub\n" +
		"Host dan-blade dan-desktop\n  ForwardAgent yes\n  HostName %h.lan\n  IdentitiesOnly yes\n  IdentityFile /nix/store/k-dan-desktop.pub\n",
}

func TestTheServersMatchBlockAppliesOnlyToRootPushingToGitHub(t *testing.T) {
	resolveAs := func(local, dest string) Resolved {
		t.Helper()
		e := memEnv(serverSystemConfig)
		e.LocalUser = local
		r, err := Resolve(Request{Destination: dest}, e)
		if err != nil {
			t.Fatalf("%s to %s: %v", local, dest, err)
		}
		return r
	}
	for _, dest := range []string{"dan-desktop", "github.com", "server"} {
		if r := resolveAs("dan", dest); r.IdentityAgent != "" || slices.Contains(r.IdentityFiles, "/nix/store/x-ssh-tpm.pub") {
			t.Errorf("dan to %s: identity agent %q, files %q", dest, r.IdentityAgent, r.IdentityFiles)
		}
	}
	r := resolveAs("root", "github.com")
	if r.IdentityAgent != "/run/ssh-tpm-host-agent/sock" || !r.IdentitiesOnly ||
		!slices.Equal(r.IdentityFiles, []string{"/nix/store/k-dan-desktop.pub", "/nix/store/x-ssh-tpm.pub"}) {
		t.Errorf("root to github.com: %+v", r)
	}
	if r := resolveAs("root", "dan-desktop"); r.IdentityAgent != "" {
		t.Errorf("root to dan-desktop: identity agent %q", r.IdentityAgent)
	}
}

// The modem's block (nix-config hosts/modem/ssh.nix) asks for what the Go
// path cannot do. Rule 1 of ssh.md §3.7: it fails the modem only.
func TestTheModemsBlockFailsOnlyTheModem(t *testing.T) {
	config := "Host modem\n  HostName 192.168.1.1\n  User admin\n  HostkeyAlgorithms +ssh-rsa\n" +
		"  PubkeyAcceptedAlgorithms +ssh-rsa\n  PubkeyAuthentication no\n  IdentityAgent none\n" +
		"Host server\n  HostName 10.0.0.4\n  User dan\n  ForwardAgent yes\n"
	if r := resolve(t, config, "server"); r.HostName != "10.0.0.4" || !r.ForwardAgent {
		t.Errorf("server: %+v", r)
	}
	msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "modem")
	if want := "/home/u/.ssh/config:6: mosey's own SSH does not support PubkeyAuthentication"; msg != want {
		t.Errorf("modem: %q, want %q", msg, want)
	}
}
