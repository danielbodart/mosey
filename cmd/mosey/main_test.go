package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scripts/build.sh sets the release's version with -X main.version, and
// internal/app prints it for -version: the two must stay joined, or every
// release claims to be "dev".
func TestTheVersionSetAtBuildTimeIsTheOneMoseyPrints(t *testing.T) {
	if testing.Short() {
		t.Skip("builds mosey")
	}
	bin := filepath.Join(t.TempDir(), "mosey")
	if runtime.GOOS == "windows" {
		// go build -o writes the name as given, and Windows runs a
		// file only by its extension.
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "-ldflags", "-X main.version=1.2.3-test", ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building mosey: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "-version").Output()
	if err != nil {
		t.Fatalf("mosey -version: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "1.2.3-test" {
		t.Errorf("mosey -version printed %q; want 1.2.3-test", got)
	}
}
