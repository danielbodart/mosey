package agent

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// FuzzPin: whatever known_hosts holds, Pin never panics, and it pins a
// key only when a line that is not @cert-authority holds that key. So a
// CA's own key is never taken as the host's key (ssh.md §5.1).
func FuzzPin(f *testing.F) {
	signer, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, 32)))
	if err != nil {
		f.Fatal(err)
	}
	key := signer.PublicKey()
	blob := base64.StdEncoding.EncodeToString(key.Marshal())
	l := key.Type() + " " + blob
	f.Add("example.org " + l + "\n")
	f.Add("@cert-authority example.org " + l + "\n")
	f.Add("\t@cert-authority\texample.org " + l + "\nexample.org " + l + "\n@revoked * " + l + "\n")
	f.Add("[example.org]:22," + knownhosts.HashHostname("example.org") + " " + l + "\r\n")
	f.Fuzz(func(t *testing.T, file string) {
		p := filepath.Join(t.TempDir(), "known_hosts")
		if err := os.WriteFile(p, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		if Pin(key, "example.org", 22, []string{p}) != nil {
			return
		}
		// base64 decoding skips \r, so a key can hold one [Go
		// encoding/base64]; the check drops them too.
		for _, line := range strings.Split(strings.ReplaceAll(file, "\r", ""), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] != "@cert-authority" && strings.Contains(line, blob) {
				return
			}
		}
		t.Fatalf("pinned with no plain line for the key in %q", file)
	})
}
