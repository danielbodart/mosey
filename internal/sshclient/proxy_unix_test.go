//go:build unix && !android

package sshclient

import (
	"os"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// proxyTransport runs the test binary as the ProxyCommand, a relay to
// addr (ssh.md §9: no nc needed).
func proxyTransport(t *testing.T, f *fixture, addr string) Transport {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(self, " '\"\\$`") {
		t.Skipf("the test binary's path %q needs quoting", self)
	}
	f.config["proxycommand"] = []string{self}
	return Transport{Environ: userenv.New(append(os.Environ(), relayEnv+"="+addr))}
}

// A ProxyCommand's stdin and stdout are the connection, and its stderr
// reaches the Cmd's stderr, as the wake-on-LAN message must (ssh.md §7).
func TestAProxyCommandCarriesTheConnectionAndItsStderr(t *testing.T) {
	f := newFixture(t)
	addr := f.server.listen(t)
	tr := proxyTransport(t, f, addr)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "x"}, "in\n")
	if r.status != 0 || r.stdout != "ran x\nin\n" || !strings.Contains(r.stderr, "relay: waking "+addr+" askpass=\n") {
		t.Fatalf("got %+v", r)
	}
}

// In R3's reconnect the ProxyCommand runs with SSH_ASKPASS_REQUIRE=never,
// so nothing it starts asks the user (ssh.md §7, bootstrap.md §9.2.2).
func TestABatchProxyCommandMayNotAsk(t *testing.T) {
	f := newFixture(t)
	addr := f.server.listen(t)
	tr := proxyTransport(t, f, addr)
	r := run(t, tr, f.config, bootstrap.ExecRequest{Remote: "x", Batch: true}, "")
	if r.status != 0 || !strings.Contains(r.stderr, "askpass=never\n") {
		t.Fatalf("got %+v", r)
	}
}

// A ProxyCommand that fails ends the run with 255, and its own words
// reach stderr.
func TestAFailingProxyCommandIs255(t *testing.T) {
	f := newFixture(t)
	f.config["proxycommand"] = []string{"/bin/sh -c 'echo proxy says no >&2; exit 1'"}
	r := run(t, Transport{}, f.config, bootstrap.ExecRequest{Remote: "x"}, "")
	if r.status != StatusFailed || !strings.Contains(r.stderr, "proxy says no") {
		t.Fatalf("got %+v", r)
	}
}
