package sshdtest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The plain shell runs what it reads with the environment it is given.
func TestThePlainShellKeepsTheEnvironmentItIsGiven(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	cmd := exec.Command(PlainShell(t))
	cmd.Stdin = strings.NewReader(`echo "sock=$SSH_AUTH_SOCK"` + "\n")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SSH_AUTH_SOCK=/test/agent.sock", "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "sock=/test/agent.sock\n") {
		t.Errorf("the shell said %q", out)
	}
}

// Every word is NAME=value with no space, as sshd's SetEnv takes it, and
// the far side gets the marker, this PATH and the plain shell.
func TestTheEnvironmentIsWholeSetEnvWords(t *testing.T) {
	env := Environment(t)
	got := map[string]string{}
	for _, kv := range env {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || strings.ContainsAny(kv, " \t\"") {
			t.Errorf("%q is not a SetEnv word", kv)
		}
		got[name] = value
	}
	if got["__NIXOS_SET_ENVIRONMENT_DONE"] != "1" || got["PATH"] != os.Getenv("PATH") || got["SHELL"] == "" {
		t.Errorf("the environment is %q", env)
	}
}
