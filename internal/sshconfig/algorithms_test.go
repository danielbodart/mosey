package sshconfig

import (
	"slices"
	"strings"
	"testing"
)

// mine stands for mosey's own list of one directive (ssh.md §4.2).
var mine = []string{"aes256-gcm@openssh.com", "chacha20-poly1305@openssh.com"}

// Each form of a KexAlgorithms, Ciphers or MACs value gives the list that
// OpenSSH would, over mosey's own list, and never a name outside it
// (ssh.md §3.9).
func TestAnAlgorithmValueNarrowsOrReordersMoseysOwnList(t *testing.T) {
	for _, c := range []struct {
		value string
		want  []string
	}{
		{"", mine},
		{"chacha20-poly1305@openssh.com", []string{"chacha20-poly1305@openssh.com"}},
		{"chacha20-poly1305@openssh.com,aes256-gcm@openssh.com", []string{"chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"}},
		{"aes128-ctr,aes256-gcm@openssh.com,aes128-gcm@openssh.com", []string{"aes256-gcm@openssh.com"}},
		{"aes128-ctr", nil},
		{"+aes128-gcm@openssh.com", mine},
		{"+chacha20-poly1305@openssh.com", mine},
		{"-aes256-gcm@openssh.com", []string{"chacha20-poly1305@openssh.com"}},
		{"-aes*", []string{"chacha20-poly1305@openssh.com"}},
		{"-*", nil},
		{"-aes128-ctr", mine},
		{"^chacha20-poly1305@openssh.com", []string{"chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"}},
		{"^aes128-ctr", mine},
		{"chacha20-poly1305@openssh.com,,aes256-gcm@openssh.com,chacha20-poly1305@openssh.com", []string{"chacha20-poly1305@openssh.com", "aes256-gcm@openssh.com"}},
		{"-", mine},
		{"-,aes???-gcm@openssh.com", []string{"chacha20-poly1305@openssh.com"}},
	} {
		if got := Algorithms(c.value, mine); !slices.Equal(got, c.want) {
			t.Errorf("%q gave %q, want %q", c.value, got, c.want)
		}
	}
}

// The directives are read as ssh reads them: one value, first match wins.
// A list with no name, or a pattern outside a - list, is a mistake [ssh:
// checked black-box, OpenSSH 10.6p2] (ssh.md §3.9).
func TestKexAlgorithmsCiphersAndMACsAreReadAsWritten(t *testing.T) {
	r := resolve(t, "Host h\n KexAlgorithms mlkem768x25519-sha256,curve25519-sha256\n Ciphers ^chacha20-poly1305@openssh.com\nMACs -hmac-sha2-256-etm@openssh.com\nKexAlgorithms -x\n", "h")
	if r.KexAlgorithms != "mlkem768x25519-sha256,curve25519-sha256" || r.Ciphers != "^chacha20-poly1305@openssh.com" || r.MACs != "-hmac-sha2-256-etm@openssh.com" {
		t.Errorf("got %q %q %q", r.KexAlgorithms, r.Ciphers, r.MACs)
	}
	if r := resolve(t, "Port 2\n", "h"); r.KexAlgorithms != "" || r.Ciphers != "" || r.MACs != "" {
		t.Errorf("with none set: %q %q %q", r.KexAlgorithms, r.Ciphers, r.MACs)
	}
	if r := resolve(t, "Ciphers aes256-gcm@openssh.com\n", "h", "-o", "Ciphers=chacha20-poly1305@openssh.com"); r.Ciphers != "chacha20-poly1305@openssh.com" {
		t.Errorf("-o Ciphers gave %q", r.Ciphers)
	}
	for _, config := range []string{"KexAlgorithms -\n", "Ciphers a,,b\n", "MACs ,a,\n", "KexAlgorithms -foo*,,\n"} {
		resolve(t, config, "h")
	}
	for _, config := range []string{"KexAlgorithms\n", "KexAlgorithms a b\n", "Ciphers ,\n", "Ciphers +\n", "MACs ^,\n", "Ciphers aes*\n", "Ciphers ^aes*\n", "KexAlgorithms +mlkem?\n"} {
		msg := resolveErr(t, map[string]string{"/home/u/.ssh/config": config}, "h")
		if !strings.Contains(msg, strings.Fields(config)[0]) {
			t.Errorf("%q: error %q does not name the directive", config, msg)
		}
	}
}

// For any value, the list holds only names of mosey's own list, each
// once; an unset value is the whole list (ssh.md §3.9).
func FuzzAlgorithms(f *testing.F) {
	for _, v := range []string{"", "+a", "-aes*", "^chacha20-poly1305@openssh.com", "-*,*", "a,,aes256-gcm@openssh.com"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if len(value) > 4096 || checkAlgorithms(value) != nil {
			return
		}
		got := Algorithms(value, mine)
		for i, a := range got {
			if !slices.Contains(mine, a) || slices.Contains(got[:i], a) {
				t.Fatalf("%q gave %q", value, got)
			}
		}
		if value[0] == '+' && !slices.Equal(got, mine) {
			t.Fatalf("%q gave %q, not the whole list", value, got)
		}
	})
}
