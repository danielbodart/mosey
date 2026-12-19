package sshconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// IgnoreUnknown and mosey's own keywords (ssh.md §3.11, step 26 (2)).
// The rules of IgnoreUnknown are OpenSSH 10.6p2's, checked black-box
// with ssh -G.

func TestMoseyForwardUIIsRefuseWhenNotSet(t *testing.T) {
	if r := resolve(t, "Port 2\n", "h"); r.ForwardUI != ForwardUIRefuse {
		t.Errorf("not set gives %q", r.ForwardUI)
	}
}

func TestMoseyForwardUITakesAllowAndRefuseInAnyCase(t *testing.T) {
	for in, want := range map[string]string{
		"allow": ForwardUIAllow, "refuse": ForwardUIRefuse,
		"Allow": ForwardUIAllow, "REFUSE": ForwardUIRefuse,
	} {
		if r := resolve(t, "MoseyForwardUI "+in+"\n", "h"); r.ForwardUI != want {
			t.Errorf("MoseyForwardUI %s gives %q, want %q", in, r.ForwardUI, want)
		}
	}
	for _, bad := range []string{"MoseyForwardUI yes\n", "MoseyForwardUI ask\n", "MoseyForwardUI\n", "MoseyForwardUI allow refuse\n"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": bad}, "h")
	}
}

func TestTheFirstMoseyForwardUIOfABlockThatAppliesWins(t *testing.T) {
	config := "Host other\n MoseyForwardUI allow\nHost h\n MoseyForwardUI refuse\nHost *\n MoseyForwardUI allow\n"
	if r := resolve(t, config, "h"); r.ForwardUI != ForwardUIRefuse {
		t.Errorf("gives %q, want refuse", r.ForwardUI)
	}
	if r := resolve(t, config, "other"); r.ForwardUI != ForwardUIAllow {
		t.Errorf("other gives %q, want allow", r.ForwardUI)
	}
}

// -o takes MoseyForwardUI with OpenSSH's -o rules, as -o ForwardX11=yes
// works [D: Dan, 2026-12-19]: the command line comes first, and its
// value wins. A bad value is refused.
func TestMoseyForwardUIIsTakenFromTheCommandLine(t *testing.T) {
	if r := resolve(t, "", "h", "-o", "MoseyForwardUI=allow"); r.ForwardUI != ForwardUIAllow {
		t.Errorf("-o allow gives %q", r.ForwardUI)
	}
	if r := resolve(t, "Host h\n MoseyForwardUI allow\n", "h", "-o", "MoseyForwardUI refuse"); r.ForwardUI != ForwardUIRefuse {
		t.Errorf("-o refuse over the config's allow gives %q", r.ForwardUI)
	}
	for _, bad := range []string{"MoseyForwardUI=ask", "MoseyForwardUI=yes", "MoseyForwardUI="} {
		resolveErr(t, map[string]string{}, "h", "-o", bad)
	}
}

// The documented line for OpenSSH is IgnoreUnknown Mosey* at the top of
// ~/.ssh/config (ssh.md §3.11). mosey reads its own keywords all the
// same: it does not ignore them.
func TestIgnoreUnknownMoseyStarStillReadsMoseysOwnKeywords(t *testing.T) {
	if r := resolve(t, "IgnoreUnknown Mosey*\nHost h\n MoseyForwardUI allow\n", "h"); r.ForwardUI != ForwardUIAllow {
		t.Errorf("gives %q, want allow", r.ForwardUI)
	}
}

func TestIgnoreUnknownCoversAnUnknownKeywordOnTheLinesAfterIt(t *testing.T) {
	for _, config := range []string{
		"IgnoreUnknown Mosey*\nMoseyLater x\n",
		"IgnoreUnknown mosey*\nMoseyLater x\n", // the patterns match in any case
		"IgnoreUnknown MOSEYLATER\nMoseyLater x\n",
		"IgnoreUnknown Foo,Mosey?ater\nMoseyLater x\n", // a pattern list
		"IgnoreUnknown *\nBogus x\n",
		"Host h\n IgnoreUnknown Bogus\n Bogus x\n",
	} {
		if _, err := Resolve(Request{Destination: "h"}, memEnv(map[string]string{"/home/u/.ssh/config": config})); err != nil {
			t.Errorf("%q: %v", config, err)
		}
	}
}

func TestIgnoreUnknownLeavesEveryOtherKeywordRefused(t *testing.T) {
	for _, config := range []string{
		"MoseyLater x\nIgnoreUnknown Mosey*\n",                    // before it
		"IgnoreUnknown Foo\nIgnoreUnknown Mosey*\nMoseyLater x\n", // the first one counts
		"Host other\n IgnoreUnknown Mosey*\nHost *\n MoseyLater x\n",
		"Match host other\n IgnoreUnknown Mosey*\nHost *\n MoseyLater x\n",
		"IgnoreUnknown !Mosey*,*\nMoseyLater x\n",
		"IgnoreUnknown *,!Mosey*\nMoseyLater x\n",
		// ssh knows KnownHostsCommand, so it is not unknown, and
		// IgnoreUnknown cannot hide it (ssh.md §3.5).
		"IgnoreUnknown *\nKnownHostsCommand /bin/true\n",
		"IgnoreUnknown *\nCertificateFile ~/c\n",
	} {
		err := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
		if !strings.Contains(err, "does not support") {
			t.Errorf("%q: %v", config, err)
		}
	}
	for _, bad := range []string{"IgnoreUnknown\n", "IgnoreUnknown a b\n", "IgnoreUnknown \"\"\n"} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": bad}, "h")
	}
}

// IgnoreUnknown from -o applies to every file, as the command line comes
// before them (ssh.md §3.2).
func TestIgnoreUnknownFromTheCommandLineCoversTheFiles(t *testing.T) {
	r := resolve(t, "MoseyLater x\nPort 2\n", "h", "-o", "IgnoreUnknown=Mosey*")
	if r.Port != 2 {
		t.Errorf("port %d", r.Port)
	}
}

// Every keyword that mosey supports or ignores is one that OpenSSH
// knows, but for mosey's own: so IgnoreUnknown never covers one of them.
func TestTheClassesAreInOpenSSHsListButMoseysOwn(t *testing.T) {
	for k := range supported {
		if !openSSH[k] && !strings.HasPrefix(k, "mosey") {
			t.Errorf("supported %s is not in OpenSSH's list", k)
		}
	}
	for k := range ignored {
		if !openSSH[k] {
			t.Errorf("ignored %s is not in OpenSSH's list", k)
		}
	}
}

// ssh and mosey take and refuse the same files with IgnoreUnknown, for
// keywords that neither of them knows, where ssh is OpenSSH 10.6 or
// newer. mosey takes an unknown keyword in a block that does not apply,
// which ssh refuses (ssh.md §3.7), so each case puts it where it
// applies.
func TestIgnoreUnknownAgreesWithSSHG(t *testing.T) {
	ssh, _ := lookSSH(t)
	dir := t.TempDir()
	for _, config := range []string{
		"IgnoreUnknown Mosey*\nMoseyLater x\n",
		"IgnoreUnknown mosey*\nMoseyLater x\n",
		"IgnoreUnknown Foo,Mosey?ater\nMoseyLater x\n",
		"MoseyLater x\nIgnoreUnknown Mosey*\n",
		"IgnoreUnknown Foo\nIgnoreUnknown Mosey*\nMoseyLater x\n",
		"Host other\n IgnoreUnknown Mosey*\nHost *\n MoseyLater x\n",
		"IgnoreUnknown !Mosey*,*\nMoseyLater x\n",
		"IgnoreUnknown Mosey* Foo\nPort 2\n",
		"IgnoreUnknown\nPort 2\n",
	} {
		f := filepath.Join(dir, "config")
		if err := os.WriteFile(f, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		sshOK := exec.Command(ssh, "-G", "-F", f, "h").Run() == nil
		_, err := Resolve(Request{Destination: "h", Args: []string{"-F", f}}, OSEnv(Env{Home: dir, LocalUser: "u"}))
		if sshOK != (err == nil) {
			t.Errorf("%q: ssh takes it: %v; mosey: %v", config, sshOK, err)
		}
	}
}

// An old name that ssh still reads is its main keyword, so IgnoreUnknown
// * does not hide it and §3.5 refuses it where it applies, as for the
// main keyword (ssh.md §3.11). Before, IgnoreUnknown * hid DSAAuthentication
// no, which turns public key off in ssh.
func TestIgnoreUnknownStarDoesNotHideAnAliasOfAKnownKeyword(t *testing.T) {
	for _, l := range []string{
		"DSAAuthentication no", "ChallengeResponseAuthentication yes",
		"SkeyAuthentication yes", "TISAuthentication yes",
		"SmartcardDevice /p", "HostbasedKeyTypes ssh-ed25519",
	} {
		resolveErr(t, map[string]string{"/home/u/.ssh/config": "IgnoreUnknown *\n" + l + "\n"}, "h")
	}
}

// Each alias names a keyword that OpenSSH knows, so it lands in a class
// of §3.5 or is refused, and never counts as unknown.
func TestEveryAliasNamesAKeywordThatOpenSSHKnows(t *testing.T) {
	for a, k := range aliases {
		if !openSSH[k] {
			t.Errorf("%s names %s, which is not in OpenSSH's list", a, k)
		}
	}
}

// An alias sets what its main keyword sets, with the same value rules.
func TestAnAliasActsAsItsMainKeyword(t *testing.T) {
	if r := resolve(t, "IgnoreUnknown *\nDSAAuthentication yes\nIdentityFile2 /k\n", "h"); len(r.IdentityFiles) != 1 || r.IdentityFiles[0] != "/k" {
		t.Errorf("IdentityFile2 /k gives %q", r.IdentityFiles)
	}
	// KeepAlive is TCPKeepAlive, which the bootstrap ignores (§3.5).
	resolve(t, "IgnoreUnknown *\nKeepAlive no\n", "h")
}

// ssh and mosey take and refuse the same files that hold an alias under
// IgnoreUnknown *, where ssh is OpenSSH 10.6 or newer.
func TestAnAliasUnderIgnoreUnknownAgreesWithSSHG(t *testing.T) {
	ssh, _ := lookSSH(t)
	dir := t.TempDir()
	for _, config := range []string{
		"IgnoreUnknown *\nDSAAuthentication bogus\n",
		"IgnoreUnknown *\nChallengeResponseAuthentication bogus\n",
		"IgnoreUnknown *\nDSAAuthentication yes\n",
	} {
		f := filepath.Join(dir, "config")
		if err := os.WriteFile(f, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		sshOK := exec.Command(ssh, "-G", "-F", f, "h").Run() == nil
		_, err := Resolve(Request{Destination: "h", Args: []string{"-F", f}}, OSEnv(Env{Home: dir, LocalUser: "u"}))
		if sshOK != (err == nil) {
			t.Errorf("%q: ssh takes it: %v; mosey: %v", config, sshOK, err)
		}
	}
}
