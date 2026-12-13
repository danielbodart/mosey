package server

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/ipc"
)

// The spawner's check of proto's Credential (server.md §3.4, §12): the
// spawner is unsandboxed, so the line a compromised proto hands it reaches
// stdout only if it carries exactly the spawner's own address, port and
// version and is the canonical encoding of what it says.
func TestTheSpawnerTakesOnlyACredentialLineWithItsOwnFields(t *testing.T) {
	needs(t, "bootstrap", func() { bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{}) })
	addr := netip.MustParseAddr("192.0.2.7")
	good := bootstrap.CredentialLine{
		Addr:         addr,
		Port:         60001,
		CredentialID: [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		SessionID:    [16]byte{9},
		Name:         "work",
		PSK:          [32]byte{10},
		Public:       bytes.Repeat([]byte{0x5a}, ipc.PublicKeySize),
	}
	line := bootstrap.MarshalCredentialLine(good)
	if err := checkCredential(line, addr, 60001, "work"); err != nil {
		t.Fatalf("the spawner refused its own session's line: %v", err)
	}
	for _, c := range []struct {
		name string
		line []byte
	}{
		{"another port", bootstrap.MarshalCredentialLine(with(good, func(l *bootstrap.CredentialLine) { l.Port = 60002 }))},
		{"another address", bootstrap.MarshalCredentialLine(with(good, func(l *bootstrap.CredentialLine) { l.Addr = netip.MustParseAddr("192.0.2.8") }))},
		{"no address", bootstrap.MarshalCredentialLine(with(good, func(l *bootstrap.CredentialLine) { l.Addr = netip.Addr{} }))},
		{"another name", bootstrap.MarshalCredentialLine(with(good, func(l *bootstrap.CredentialLine) { l.Name = "play" }))},
		{"a control byte", append(bytes.TrimSuffix(line, []byte("\n")), '\x1b', '\n')},
		{"two lines", append(append([]byte(nil), line...), line...)},
		{"no newline", bytes.TrimSuffix(line, []byte("\n"))},
		{"empty", nil},
	} {
		if err := checkCredential(c.line, addr, 60001, "work"); err == nil {
			t.Errorf("%s: accepted %q", c.name, c.line)
		}
	}
}

func with(l bootstrap.CredentialLine, f func(*bootstrap.CredentialLine)) bootstrap.CredentialLine {
	f(&l)
	return l
}

// The address ipc lets the spawner send proto (Start, Resume, Reached) and
// the one bootstrap.md §6.3 lets a credential line carry follow one rule:
// every address one accepts the other accepts, so neither the spawner nor
// proto can choose a line the other side refuses (server.md §2.2, §3.3).
func TestIPCAndTheCredentialLineAcceptTheSameAddresses(t *testing.T) {
	key := bytes.Repeat([]byte{1}, ipc.PublicKeySize)
	for _, s := range []string{
		"192.0.2.7", "10.0.0.2", "127.0.0.1", "169.254.1.1", "192.168.1.255",
		"2001:db8::1", "::1", "fe80::1", "fd00::1",
		"0.0.0.0", "::", "224.0.0.1", "239.255.255.255", "ff02::1", "ff0e::1",
		"255.255.255.255", "::ffff:192.0.2.7", "::ffff:255.255.255.255",
	} {
		a := netip.MustParseAddr(s)
		line := bootstrap.MarshalCredentialLine(bootstrap.CredentialLine{Addr: a, Port: 60001, Name: "s", Public: key})
		_, lineErr := bootstrap.ParseCredentialLine(line)
		_, reachedErr := ipc.Marshal(ipc.Reached{Addr: a})
		_, resumeErr := ipc.Marshal(ipc.Resume{ClientPublic: key, Addr: a})
		_, startErr := ipc.Marshal(ipc.Start{Cols: 1, Rows: 1, Port: 1, Addr: a, ClientPublic: key, Name: "s"})
		ok := lineErr == nil
		if (reachedErr == nil) != ok || (resumeErr == nil) != ok || (startErr == nil) != ok {
			t.Errorf("%s: the credential line says %v, Reached %v, Resume %v, Start %v", s, lineErr, reachedErr, resumeErr, startErr)
		}
	}
}
