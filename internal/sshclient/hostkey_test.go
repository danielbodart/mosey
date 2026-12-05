package sshclient

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/danielbodart/mosey/internal/agent"
)

// HostKeyAlgorithms lists the algorithms of the keys known_hosts accepts
// for the host, in the order of ssh.md §5.2's table: the post-quantum
// composite first. An RSA key, a revoked key, a key for another host and
// a CA key give none.
func TestHostKeyAlgorithmsComeFromTheKeysKnownHostsAcceptsForTheHost(t *testing.T) {
	ed, _ := newKey(t)
	revoked, _ := newKey(t)
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rs, _ := ssh.NewSignerFromKey(rk)
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	es, _ := ssh.NewSignerFromKey(ek)
	ca, _ := newKey(t)
	pq, _ := newCompositeKey(t)
	line := func(k ssh.Signer) string { return authorizedLine(k.PublicKey()) }
	dir := t.TempDir()
	file := writeFile(t, dir, "known_hosts",
		"[h]:2222 "+line(rs)+
			knownhosts.HashHostname("[h]:2222")+" "+line(ed)+
			"[h]:2222 "+line(revoked)+
			"[h]:2222 "+line(pq)+
			"@revoked * "+line(revoked)+
			"other "+line(es)+
			"@cert-authority * "+line(ca))
	check, _, err := agent.KnownHosts([]string{file})
	if err != nil {
		t.Fatal(err)
	}
	got := HostKeyAlgorithms(check, "h:2222")
	want := []string{ssh.KeyAlgoMLDSA44Ed25519, ssh.KeyAlgoED25519}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := HostKeyAlgorithms(check, "other:22"); !slices.Equal(got, []string{ssh.KeyAlgoECDSA256}) {
		t.Fatalf("other: %v", got)
	}
	if got := HostKeyAlgorithms(check, "nowhere:22"); got != nil {
		t.Fatalf("an unknown host: %v", got)
	}
}

// fileKeys is every public key written anywhere in a known_hosts file:
// each field that decodes as one. It is a superset of the keys that
// knownhosts reads, found with no knownhosts code.
func fileKeys(data []byte) []ssh.PublicKey {
	var keys []ssh.PublicKey
	// Only a space, a tab and a new line split fields: base64 decoding
	// skips a \r inside a key, and knownhosts reads such a key.
	for _, f := range bytes.FieldsFunc(data, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }) {
		blob, err := base64.StdEncoding.DecodeString(string(f))
		if err != nil {
			continue
		}
		if k, err := ssh.ParsePublicKey(blob); err == nil {
			keys = append(keys, k)
		}
	}
	return keys
}

// known_hosts is attacker input (plan §5). For any file and host, every
// algorithm comes from a key that the file holds and that known_hosts
// accepts for the host, every such key's algorithms are there, in the
// table's order with no duplicates, and an empty result is an unknown
// host (ssh.md §5.2, §9).
func FuzzHostKeyAlgorithms(f *testing.F) {
	ed, _ := newKey(f)
	ek, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	es, _ := ssh.NewSignerFromKey(ek)
	pq, _ := newCompositeKey(f)
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		f.Fatal(err)
	}
	rs, _ := ssh.NewSignerFromKey(rk)
	edLine := authorizedLine(ed.PublicKey())
	esLine := authorizedLine(es.PublicKey())
	pqLine := authorizedLine(pq.PublicKey())
	rsLine := authorizedLine(rs.PublicKey())
	f.Add([]byte("h "+edLine), "h", uint16(22))
	f.Add([]byte("[h]:2222 "+edLine+"h,*.lan "+esLine), "x.lan", uint16(2222))
	f.Add([]byte("@revoked * "+edLine+"h "+edLine+"h "+esLine), "h", uint16(22))
	f.Add([]byte(knownhosts.HashHostname("h")+" "+esLine+"@cert-authority h "+edLine), "h", uint16(22))
	f.Add([]byte("!h,* "+edLine+"#h "+esLine+"\nbad line\n"), "g", uint16(22))
	f.Add([]byte("h "+rsLine+"h "+pqLine+"@revoked * "+pqLine), "h", uint16(22))
	f.Add([]byte("h "+edLine+"h "+pqLine), "h", uint16(22))
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte, host string, port uint16) {
		if len(data) > 1<<16 || len(host) > 256 {
			return
		}
		file := filepath.Join(dir, "known_hosts")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		check, _, err := agent.KnownHosts([]string{file})
		if err != nil || check == nil {
			return
		}
		addr := net.JoinHostPort(host, strconv.Itoa(int(port)))
		got := HostKeyAlgorithms(check, addr)
		if HostKeyAlgorithms(check, addr) == nil && got != nil {
			t.Fatal("two calls disagree")
		}
		accepted := map[string]bool{}
		for _, k := range fileKeys(data) {
			if check(addr, anyRemote, k) == nil {
				accepted[k.Type()] = true
			}
		}
		var want []string
		for _, row := range keyAlgorithms {
			if accepted[row.keyType] {
				want = append(want, row.algos...)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v (accepted types %v)", got, want, accepted)
		}
		h := &hostKeys{check: check, addr: addr, host: host, algos: got}
		for _, k := range fileKeys(data) {
			// The connection's callback agrees with the algorithms: a
			// key whose type gives an algorithm and that the check
			// accepts is accepted, and nothing else is.
			err := h.callback("", nil, k)
			if (err == nil) != (check(addr, anyRemote, k) == nil) {
				t.Fatalf("the callback and the check disagree on a %s key: %v", k.Type(), err)
			}
		}
	})
}
