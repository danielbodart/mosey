package client_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// clientPath is every package the client runs (screen.md §9 item 1), the
// client's own included. mosey is one binary, so it does contain tuios, but
// only the server's emu role may reach it.
var clientPath = []string{
	"client", "render", "screen", "terminal", "userinput", "predict",
	"ssp", "transport", "handshake", "bootstrap", "nocore", "channel", "agent",
	"startup", "hostname", "addrwatch",
	// The jump host's carrier and flows (G21): B's traffic is opaque
	// bytes and datagrams to it (jump.md §4.5).
	"jump",
	// Hand-up's messages on the handup stream (jump.md §13): checked
	// binary, no escape sequences.
	"handup",
	// The session socket's lines (ui.md §5): JSON, no escape sequences.
	"uisock",
	// The keys from the local terminal: the user's own input, not remote
	// output (G17, screen.md §8.5).
	"termkeys", "gui/keys",
	// The Windows console's input records, which terminal's record pump
	// decodes: the user's own keys and the window size, not remote
	// output.
	"winconsole",
	// The user's own ssh config, which the client takes typed from
	// Resolve (ssh.md §2.4): a local file, not remote output.
	"sshconfig",
	// The hosts file that the client adds each host to (ui.md §7.1): a
	// local file of host names, not remote output.
	"hostlist",
	// The UI channel's two SSP objects (G20, ui.md §3.1): checked
	// binary, no escape sequences. ui/tlv is their binary form's
	// primitives (ui.md §4.2), which ui/a2ui imports for its values.
	"ui/a2ui", "ui/tlv",
	// The hop chain of each surface (ui.md §8): checked binary records.
	"ui/hop",
	// The SVG path data of an Icon's svgPath (ui.md §7), which ui/a2ui
	// checks: numbers and command letters, no escape sequences.
	"ui/svgpath",
	// The ISO 8601 dates of a DateTimeInput (ui.md §7), which ui/a2ui
	// checks: digits and a few separators, no escape sequences.
	"ui/datetime",
	// A2UI's regex dialect (ui.md §7), in which ui/a2ui checks a regex
	// pattern: a pattern, never a terminal's escape sequence.
	"ui/a2regex",
}

// The client never parses a remote escape sequence (D9), so nothing on its
// path may depend on a VT parser, directly or not (screen.md §9 item 1,
// §10). Checked two ways, for every operating system the client ships for:
// no dependency on a known parser, and no dependency from outside the
// standard library, mosey's own client-path packages and the x/ modules,
// so a new escape parser cannot slip in under a name nobody listed.
func TestTheClientPathImportsNoEscapeParser(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command to list dependencies with")
	}
	const mosey = "github.com/danielbodart/mosey/internal/"
	var pkgs []string
	for _, p := range clientPath {
		pkgs = append(pkgs, mosey+p)
	}
	forbidden := []string{
		"tuios.dev/",
		mosey + "emu",
		mosey + "server",
		"github.com/charmbracelet/",
		"go.mitchellh.com/libghostty",
	}
	allowed := append([]string{
		mosey + "wire", mosey + "replay", mosey + "userenv",
		"golang.org/x/crypto/", "golang.org/x/sys/", "golang.org/x/term", "golang.org/x/net/",
		"golang.org/x/text/width", "golang.org/x/text/transform",
		"vendor/golang.org/x/",
	}, pkgs...)
	for _, goos := range []string{"linux", "darwin", "android"} {
		cmd := exec.Command(gobin, append([]string{"list", "-deps"}, pkgs...)...)
		cmd.Env = append(os.Environ(), "GOOS="+goos)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list for %s: %v\n%s", goos, err, out)
		}
	deps:
		for _, dep := range strings.Fields(string(out)) {
			for _, f := range forbidden {
				if strings.HasPrefix(dep, f) {
					t.Errorf("%s: the client path depends on %s", goos, dep)
					continue deps
				}
			}
			if first, _, _ := strings.Cut(dep, "/"); !strings.Contains(first, ".") && first != "vendor" {
				continue // the standard library
			}
			for _, a := range allowed {
				if dep == a || strings.HasPrefix(dep, a) && strings.HasSuffix(a, "/") {
					continue deps
				}
			}
			t.Errorf("%s: the client path depends on %s, which is not on the allowed list", goos, dep)
		}
	}
}
