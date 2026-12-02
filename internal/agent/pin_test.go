package agent

import (
	"fmt"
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

func ExamplePin() {
	fmt.Println(Pin(nil, "h", 22, nil) != nil)
	// Output: true
}
