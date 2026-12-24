package app

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// windowsForbidden are the packages that the Windows mosey must not
// link: the server and its roles, the emulator, the GUI, and x/sys/unix.
// The Windows mosey is a client only [D: Dan, 2026-12-24: stage 1], and
// these do not build for Windows or have no use there. internal/gui/keys
// is not the GUI: it is pure Go that the client's key decoding shares
// (termkeys), so it is allowed.
var windowsForbidden = []string{
	"github.com/danielbodart/mosey/internal/server",
	"github.com/danielbodart/mosey/internal/ipc",
	"github.com/danielbodart/mosey/internal/pty",
	"github.com/danielbodart/mosey/internal/sandbox",
	"github.com/danielbodart/mosey/internal/install",
	"github.com/danielbodart/mosey/internal/spawn",
	"github.com/danielbodart/mosey/internal/emu",
	"github.com/danielbodart/mosey/internal/gui",
	"tuios.dev",
	"golang.org/x/sys/unix",
}

// windowsAllowed are the packages under a forbidden prefix that the
// Windows mosey may link.
var windowsAllowed = []string{"github.com/danielbodart/mosey/internal/gui/keys"}

// deps is `go list -deps ./cmd/mosey` for goos and goarch. go list does
// not compile, so the list is right even while a package does not
// build for that OS.
func deps(t *testing.T, goos, goarch string) []string {
	t.Helper()
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command to list dependencies with")
	}
	cmd := exec.Command(gobin, "list", "-deps", "../../cmd/mosey")
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list for %s/%s: %v\n%s", goos, goarch, err, out)
	}
	return strings.Fields(string(out))
}

// forbiddenDeps is each of list under a windowsForbidden prefix and not
// in windowsAllowed.
func forbiddenDeps(list []string) []string {
	var bad []string
	for _, dep := range list {
		if slices.Contains(windowsAllowed, dep) {
			continue
		}
		for _, f := range windowsForbidden {
			if dep == f || strings.HasPrefix(dep, f+"/") {
				bad = append(bad, dep)
				break
			}
		}
	}
	return bad
}

func TestTheWindowsMoseyLinksNoServerRole(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		if bad := forbiddenDeps(deps(t, "windows", arch)); len(bad) > 0 {
			t.Errorf("windows/%s: cmd/mosey depends on %q", arch, bad)
		}
	}
}

// The control: on Linux the same mosey runs the server, so the check
// above would see it if the split broke.
func TestTheLinuxMoseyLinksTheServer(t *testing.T) {
	list := deps(t, "linux", "amd64")
	if !slices.Contains(list, "github.com/danielbodart/mosey/internal/server") || !slices.Contains(forbiddenDeps(list), "golang.org/x/sys/unix") {
		t.Errorf("linux/amd64: cmd/mosey does not link the server: %q", forbiddenDeps(list))
	}
}
