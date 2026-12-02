package sshconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// testVar is the one variable that ssh and Resolve see in the agreement
// tests.
const (
	testVar      = "MOSEY_SSHCONFIG_TEST"
	testVarValue = "/var-dir"
)

func testLookupEnv(k string) (string, bool) {
	if k == testVar {
		return testVarValue, true
	}
	return "", false
}

// newerDefaults are default identity files that only newer OpenSSH
// releases list: id_mldsa44_ed25519 came in 10.x, and CI's Ubuntu runs
// 9.6. mosey lists them all; an older ssh just prints fewer.
var newerDefaults = []string{"id_mldsa44_ed25519"}

// With no IdentityFile, ssh -G prints its defaults with ~ unexpanded.
// They agree in order, less the newer defaults this ssh does not know.
func TestTheDefaultIdentityFilesAgreeWithSSHG(t *testing.T) {
	ssh, local := lookSSH(t)
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte("UserKnownHostsFile none\nGlobalKnownHostsFile none\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := OSEnv()
	env.Home, env.LocalUser, env.System = t.TempDir(), local, ""
	r, err := Resolve(Request{Destination: "h", Args: []string{"-F", config}}, env)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, s := range sshG(t, ssh, config, "h", nil)["identityfile"] {
		want = append(want, strings.Replace(s, "~", env.Home, 1))
	}
	got := slices.DeleteFunc(slices.Clone(r.IdentityFiles), func(f string) bool {
		return slices.Contains(newerDefaults, filepath.Base(f)) && !slices.Contains(want, f)
	})
	if !slices.Equal(got, want) {
		t.Errorf("identity files %q, ssh -G gives %q", r.IdentityFiles, want)
	}
}

// sshRefuses runs ssh -G and says whether ssh refuses the input.
func sshRefuses(t *testing.T, ssh, config, dest string, args []string) bool {
	t.Helper()
	argv := append(append([]string{"-F", config, "-G"}, args...), "--", dest)
	cmd := exec.CommandContext(t.Context(), ssh, argv...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	return cmd.Run() != nil
}

// For each printable ASCII character in the host, the user, -l and
// -o User, Resolve refuses exactly what ssh refuses: the characters a
// shell reads, which ssh would put into ProxyCommand (ssh.md §7).
func TestShellCharactersAreRefusedAsSSHRefusesThem(t *testing.T) {
	ssh, local := lookSSH(t)
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte("ProxyCommand nc %h %p %r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := OSEnv()
	env.Home, env.LocalUser, env.System = t.TempDir(), local, ""
	for c := byte('!'); c <= '~'; c++ {
		s := string(c)
		for _, in := range []struct {
			dest string
			args []string
		}{
			{"a" + s + "b", nil},
			{s + "b", nil},
			{"a" + s + "b@h", nil},
			{s + "b@h", nil},
			{"h", []string{"-l", "a" + s + "b"}},
			{"h", []string{"-l", s + "b"}},
			{"h", []string{"-o", "User=a" + s + "b"}},
		} {
			if in.args == nil && c == '@' {
				continue // a@b is user a at host b: no test of the character
			}
			if in.args != nil && in.args[0] == "-o" && strings.ContainsRune("%\"'\\#", rune(c)) {
				continue // a token, a quote or a comment: -o reads it as config
			}
			_, err := Resolve(Request{Destination: in.dest, Args: append([]string{"-F", config}, in.args...)}, env)
			if refused := sshRefuses(t, ssh, config, in.dest, in.args); refused != (err != nil) {
				t.Errorf("%q %q: ssh refuses it: %v; mosey: %v", in.dest, in.args, refused, err)
			}
		}
	}
}
