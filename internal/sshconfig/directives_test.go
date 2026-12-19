package sshconfig

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The directives that Dan's nix-config uses beyond the first subset
// (ssh.md §3.1, §3.5). The values are what OpenSSH 10.6p2 gives, checked
// black-box with ssh -G.

func TestIdentityAgentIsKeptAsSSHPrintsIt(t *testing.T) {
	vars := map[string]string{"D": "/run/user/1000"}
	for in, want := range map[string]string{
		"none":                "none",
		"SSH_AUTH_SOCK":       "SSH_AUTH_SOCK",
		"$AGENT":              "$AGENT",
		"None":                "None", // a path, as ssh takes it
		"~/agent.sock":        "/home/u/agent.sock",
		"${D}/agent-%r@%h:%p": "/run/user/1000/agent-bob@h.lan:7",
		"/a/%n/%k/%d/%u/%%":   "/a/H/H//home/u/local/%",
	} {
		e := envWith(map[string]string{"/home/u/.ssh/config": "IdentityAgent " + in + "\nHostName %h.lan\nUser bob\nPort 7\n"}, vars)
		r, err := Resolve(Request{Destination: "H"}, e)
		if err != nil || r.IdentityAgent != want {
			t.Errorf("IdentityAgent %s: %q %v, want %q", in, r.IdentityAgent, err, want)
		}
	}
	if r := resolve(t, "Port 2\n", "h"); r.IdentityAgent != "" {
		t.Errorf("with no IdentityAgent: %q", r.IdentityAgent)
	}
	if r := resolve(t, "Host h\n IdentityAgent /first\nIdentityAgent /second\n", "h", "-o", "IdentityAgent=none"); r.IdentityAgent != "none" {
		t.Errorf("-o IdentityAgent=none gave %q", r.IdentityAgent)
	}
	for _, config := range []string{"IdentityAgent ${NOPE}/s\n", "IdentityAgent /s/%x\n", "IdentityAgent\n", "IdentityAgent a b\n"} {
		if _, err := Resolve(Request{Destination: "h"}, envWith(map[string]string{"/home/u/.ssh/config": config}, vars)); err == nil {
			t.Errorf("%q gave no error", config)
		}
	}
}

func TestTheLocalTokensComeFromEnv(t *testing.T) {
	e := memEnv(map[string]string{"/home/u/.ssh/config": "IdentityFile /k/%i/%l/%L/%C/%j.\nHostKeyAlias Alias\nUserKnownHostsFile /kh/%k\n"})
	e.UID, e.LocalHost = "1000", "box.example"
	r, err := Resolve(Request{Destination: "bob@h", Args: []string{"-p", "23"}}, e)
	if err != nil {
		t.Fatal(err)
	}
	// %C is the SHA-1 of %l%h%p%r%j: sha1("box.exampleh23bob").
	if want := "/k/1000/box.example/box/4605fd599694cdf9f4ddfb13cc6387553908c805/."; r.IdentityFiles[0] != want {
		t.Errorf("identity file %q, want %q", r.IdentityFiles[0], want)
	}
	if r.HostKeyAlias != "alias" || r.UserKnownHosts[0] != "/kh/alias" {
		t.Errorf("alias %q, known hosts %q", r.HostKeyAlias, r.UserKnownHosts)
	}
}

func TestProxyCommandTakesTheOriginalHost(t *testing.T) {
	if r := resolve(t, "HostName x.lan\nProxyCommand nc %n %h\n", "H"); r.ProxyCommand != "nc H x.lan" {
		t.Errorf("proxy command %q", r.ProxyCommand)
	}
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "ProxyCommand nc %u\n"}, "h")
}

func TestHostKeyAliasIsLowerCasedWithNoExpansion(t *testing.T) {
	if r := resolve(t, "HostKeyAlias Dan-Phone/%h${X}\n", "h"); r.HostKeyAlias != "dan-phone/%h${x}" {
		t.Errorf("alias %q", r.HostKeyAlias)
	}
	resolveErr(t, map[string]string{"/home/u/.ssh/config": "Host other\n HostKeyAlias a b\n"}, "h")
}

func TestAnIdentityFileIsAddedOnce(t *testing.T) {
	r := resolve(t, "IdentityFile /k1\nIdentityFile /k/%h\nHost h\n IdentityFile /k1\n IdentityFile /k/h\n", "h", "-i", "/k1")
	if want := []string{"/k1", "/k/h", "/k/h"}; !slices.Equal(r.IdentityFiles, want) {
		t.Errorf("identity files %q, want %q", r.IdentityFiles, want)
	}
}

func TestBatchModeIsIgnoredAndPubkeyAuthenticationMustBeYes(t *testing.T) {
	resolve(t, "BatchMode yes\nPubkeyAuthentication yes\n", "h")
	resolve(t, "BatchMode no\nPubkeyAuthentication TRUE\n", "h")
	msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": "PubkeyAuthentication no\n"}, "h")
	if !strings.Contains(msg, "does not support PubkeyAuthentication") {
		t.Errorf("error %q", msg)
	}
}

// Stock Ubuntu's /etc/ssh/ssh_config has GSSAPIAuthentication yes under
// Host * (ssh.md §3.5) [D: Dan, 2026-12-16].
func TestStockUbuntuGSSAPIAuthenticationResolvesInAllItsValues(t *testing.T) {
	for _, v := range []string{"yes", "no", "Yes"} {
		if r := resolve(t, "Host *\n    SendEnv LANG LC_*\n    HashKnownHosts yes\n    GSSAPIAuthentication "+v+"\n", "h"); r.HostName != "h" {
			t.Errorf("GSSAPIAuthentication %s: host name %q", v, r.HostName)
		}
	}
}

// The "off" values of methods that mosey's SSH does not have change
// nothing; the "on" values are refused where they apply (ssh.md §3.5)
// [D: Dan, 2026-12-19]. The spellings are those that ssh -G -F takes as
// off, OpenSSH 10.6p2; the aliases act as their main keyword (§3.11).
var offDirectives = []struct {
	keywords []string
	off, on  []string
}{
	{[]string{"KbdInteractiveAuthentication", "ChallengeResponseAuthentication", "SkeyAuthentication", "TISAuthentication"},
		[]string{"no", "false", "No", "FALSE"}, []string{"yes", "true", "YES"}},
	{[]string{"PasswordAuthentication"}, []string{"no", "false", "NO", "False"}, []string{"yes", "true", "Yes"}},
	{[]string{"PKCS11Provider", "SmartcardDevice"}, []string{"none", "NONE", "None", `"none"`}, []string{"/usr/lib/p11.so", "nonesuch"}},
}

func TestTheOffValueOfAMethodMoseyDoesNotHaveChangesNothing(t *testing.T) {
	const rest = "Host h\n User bob\n Port 7\n IdentityFile /k\n"
	want := resolve(t, rest, "h")
	for _, d := range offDirectives {
		for _, k := range d.keywords {
			for _, v := range d.off {
				if r := resolve(t, k+" "+v+"\n"+rest, "h"); !reflect.DeepEqual(r, want) {
					t.Errorf("%s %s: %+v, want %+v", k, v, r, want)
				}
				if r := resolve(t, rest, "h", "-o", k+"="+v); !reflect.DeepEqual(r, want) {
					t.Errorf("-o %s=%s: %+v, want %+v", k, v, r, want)
				}
			}
		}
	}
}

func TestTheOnValueOfAMethodMoseyDoesNotHaveIsRefusedOnlyWhereItApplies(t *testing.T) {
	for _, d := range offDirectives {
		for _, k := range d.keywords {
			for _, v := range d.on {
				config := "Host other\n " + k + " " + v + "\nHost h\n " + k + " " + v + "\n"
				resolve(t, config, "x") // neither block applies; for h, only line 4 is refused
				msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
				if want := "/home/u/.ssh/config:4: mosey's own SSH does not support " + k; msg != want {
					t.Errorf("error %q, want %q", msg, want)
				}
			}
		}
	}
}
