package sshdtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// NoSystemEnvironment tells NixOS's /etc/profile, /etc/bashrc and
// /etc/zshenv that /etc/set-environment has been read already, so a far
// or local shell does not read it (doc.go). Elsewhere it means nothing.
const NoSystemEnvironment = "__NIXOS_SET_ENVIRONMENT_DONE=1"

// PlainShell writes a session shell into a directory of t's and returns
// its path: /bin/sh, which as a login shell would read /etc/profile, run
// as no login shell. So it reads no profile, and keeps the PATH and the
// SSH_AUTH_SOCK that it is given. With no arguments it is interactive;
// with -c and a command it runs the command, as a login shell does.
func PlainShell(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plainsh")
	script := "#!/bin/sh\n[ $# -eq 0 ] && exec /bin/sh -i\nexec /bin/sh \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Path is the test's own PATH, for the far side. sshd's SetEnv splits
// its words at spaces and reads quotes, so t is skipped if PATH has
// either.
func Path(t testing.TB) string {
	t.Helper()
	path := os.Getenv("PATH")
	if path == "" || strings.ContainsAny(path, " \t\"'\\") {
		t.Skipf("this PATH cannot go into sshd's SetEnv: %q", path)
	}
	return path
}

// Environment is the far side's environment as SetEnv words: no system
// environment, the test's PATH, and PlainShell as SHELL.
func Environment(t testing.TB) []string {
	t.Helper()
	return []string{NoSystemEnvironment, "PATH=" + Path(t), "SHELL=" + PlainShell(t)}
}
