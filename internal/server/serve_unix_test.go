//go:build linux || darwin

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const serveVersion = "servetest"

// buildMosey builds the one binary, with the soak tag when asked, into a
// temporary directory.
func buildMosey(t *testing.T, tags string) string {
	t.Helper()
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain on PATH to build mosey with")
	}
	bin := filepath.Join(t.TempDir(), "mosey")
	args := []string{"build", "-ldflags", "-X main.version=" + serveVersion, "-o", bin}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := exec.Command(gobin, append(args, "../../cmd/mosey")...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building mosey: %v\n%s", err, out)
	}
	return bin
}
