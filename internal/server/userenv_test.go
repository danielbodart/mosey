package server

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

func TestParseEnvTakesEachPartOnce(t *testing.T) {
	e := ParseEnv(userenv.New([]string{
		"HOME=/home/u", "XDG_RUNTIME_DIR=/run/user/1", "USER=u", "SHELL=/bin/zsh",
		"PATH=/a:/b", "SSH_CONNECTION=10.0.0.1 50000 10.0.0.2 22",
	}), 1000)
	if e.UID != 1000 {
		t.Errorf("uid %d", e.UID)
	}
	if e.Dirs.Home != "/home/u" || e.Dirs.Runtime != "/run/user/1" || e.Login != (userenv.Login{User: "u", Shell: "/bin/zsh"}) {
		t.Errorf("%+v", e)
	}
	if !slices.Equal(e.Path, userenv.SearchPath{"/a", "/b"}) {
		t.Errorf("path %q", e.Path)
	}
	if want := netip.MustParseAddr("10.0.0.2"); e.Reached != (Reached{Advertise: want, Bind: want}) {
		t.Errorf("reached %+v", e.Reached)
	}
	if e.Environ.Get("USER") != "u" {
		t.Error("the environment is not passed on whole")
	}
}

// FuzzParseReached agrees with a reference reading of SSH_CONNECTION
// (server.md §2.2): the third of exactly four fields, if it is an address
// a client could have reached, is advertised, unmapped and with no zone;
// it is bound too unless it is loopback or link-local; anything else is
// neither advertised nor bound.
func FuzzParseReached(f *testing.F) {
	for _, s := range []string{
		"10.0.0.1 50000 10.0.0.2 22", "::ffff:10.0.0.1 50000 ::ffff:10.0.0.2 22",
		"127.0.0.1 50000 127.0.0.1 22", "fe80::1%eth0 50000 fe80::2%eth0 22",
		"", "10.0.0.1 50000 0.0.0.0 22", "a b 255.255.255.255 d", "a b ff02::1 d",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := ParseReached(s)
		var want Reached
		if fields := strings.Fields(s); len(fields) == 4 {
			if a, err := netip.ParseAddr(fields[2]); err == nil {
				a = a.Unmap().WithZone("")
				switch {
				case a.IsUnspecified() || a.IsMulticast() || a == netip.MustParseAddr("255.255.255.255"):
				case a.IsLoopback() || a.IsLinkLocalUnicast():
					want.Advertise = a
				default:
					want.Advertise, want.Bind = a, a
				}
			}
		}
		if got != want {
			t.Fatalf("%q: %+v, want %+v", s, got, want)
		}
	})
}
