package agent

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func knownHostsFile(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func line(key ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) }

// The bind's host key must be the one known_hosts lists for the host ssh
// checked (agent.md §2.3), in every form known_hosts writes it.
func TestABindIsPinnedToTheHostsKnownHostsEntry(t *testing.T) {
	key := hostKey(t).PublicKey()
	other := hostKey(t).PublicKey()
	missing := filepath.Join(t.TempDir(), "absent")
	for _, c := range []struct {
		name  string
		file  string
		host  string
		port  int
		known bool
	}{
		{"a plain entry", knownHostsFile(t, "example.org "+line(key)), "example.org", 22, true},
		{"a non-standard port", knownHostsFile(t, "[example.org]:2222 "+line(key)), "example.org", 2222, true},
		{"port 22 is not [host]:2222", knownHostsFile(t, "[example.org]:2222 "+line(key)), "example.org", 22, false},
		{"a hashed entry", knownHostsFile(t, knownhosts.HashHostname("example.org")+" "+line(key)), "example.org", 22, true},
		{"an alias", knownHostsFile(t, "my-alias "+line(key)), "my-alias", 22, true},
		{"another key for the host", knownHostsFile(t, "example.org "+line(other)), "example.org", 22, false},
		{"another host", knownHostsFile(t, "example.com "+line(key)), "example.org", 22, false},
		{"revoked", knownHostsFile(t, "example.org "+line(key), "@revoked * "+line(key)), "example.org", 22, false},
		{"known only through a CA", knownHostsFile(t, "@cert-authority *.org "+line(other)), "example.org", 22, false},
		{"the CA's own key shown as a host key", knownHostsFile(t, "@cert-authority *.org "+line(key)), "example.org", 22, false},
		// x/crypto puts a CA line among the plain keys: the CA's own key
		// must still not pass as the host's key, as it does not in ssh.
		{"the CA's own key", knownHostsFile(t, "@cert-authority example.org "+line(key)), "example.org", 22, false},
		{"the CA's own key, indented", knownHostsFile(t, " \t@cert-authority example.org "+line(key)), "example.org", 22, false},
		{"a CA line and a plain line", knownHostsFile(t, "@cert-authority example.org "+line(other), "example.org "+line(key)), "example.org", 22, true},
	} {
		err := Pin(key, c.host, c.port, []string{missing, c.file})
		if (err == nil) != c.known {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if err := Pin(key, "example.org", 22, []string{missing}); err == nil {
		t.Error("pinned with no known_hosts file at all")
	}
}

// known_hosts is attacker input that x/crypto reads whole, so a file over
// the bound is refused before it is read (ssh.md §5.1).
func TestAKnownHostsFileOverTheBoundIsRefusedUnread(t *testing.T) {
	p := filepath.Join(t.TempDir(), "known_hosts")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxKnownHosts + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, _, err := KnownHosts([]string{p}); err == nil || !strings.Contains(err.Error(), "over 16 MiB") {
		t.Fatalf("KnownHosts = %v, want over 16 MiB", err)
	}
	if err := Pin(hostKey(t).PublicKey(), "h", 22, []string{p}); err == nil {
		t.Fatal("Pin took a host from an oversized file")
	}
}

// namedAddr is a net.Addr that names a ProxyCommand, not a host:port.
type namedAddr string

func (a namedAddr) Network() string { return "proxy" }
func (a namedAddr) String() string  { return string(a) }

// ssh.md §7 relies on this x/crypto fact: the known_hosts callback parses
// the remote address even when it is given a host name. So a ProxyCommand
// connection gives 0.0.0.0:PORT, and the name decides the match.
func TestTheKnownHostsCallbackNeedsARemoteAddressThatParses(t *testing.T) {
	key := hostKey(t).PublicKey()
	check, err := knownhosts.New(knownHostsFile(t, "dan-desktop "+line(key)))
	if err != nil {
		t.Fatal(err)
	}
	if err := check("dan-desktop:22", namedAddr("wake dan-desktop 22"), key); err == nil {
		t.Error("a remote address that names a command was accepted")
	}
	if err := check("dan-desktop:22", &net.TCPAddr{IP: net.IPv4zero, Port: 22}, key); err != nil {
		t.Errorf("0.0.0.0:22 with the host's name: %v", err)
	}
	if err := check("other:22", &net.TCPAddr{IP: net.IPv4zero, Port: 22}, key); err == nil {
		t.Error("0.0.0.0:22 matched with another host's name")
	}
}

func ExamplePin() {
	fmt.Println(Pin(nil, "h", 22, nil) != nil)
	// Output: true
}
