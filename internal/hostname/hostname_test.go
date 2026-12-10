package hostname

import (
	"strings"
	"testing"
)

func TestValidIsRFC1123HostNames(t *testing.T) {
	for h, want := range map[string]bool{
		"desktop":                       true,
		"dan-desktop.lan":               true,
		"BLADE":                         true,
		"9front":                        true,
		strings.Repeat("a", 63):         true,
		strings.Repeat("a", 64):         false,
		"":                              false,
		"-x":                            false,
		"x-":                            false,
		"a..b":                          false,
		"a.":                            false,
		"under_score":                   false,
		"sp ace":                        false,
		"esc\x1b":                       false,
		"ü":                             false,
		strings.Repeat("a.", 126) + "a": true,
		strings.Repeat("a.", 127) + "a": false,
	} {
		if got := Valid(h); got != want {
			t.Errorf("Valid(%q) = %v, want %v", h, got, want)
		}
	}
}

func TestAClaimIsTheNameOrItsFirstLabelOrNothing(t *testing.T) {
	long := strings.Repeat("a", 40) + "." + strings.Repeat("b", 40)
	for name, want := range map[string]string{
		"desktop":                      "desktop",
		"dan-desktop.example.org":      "dan-desktop.example.org",
		long:                           strings.Repeat("a", 40),
		strings.Repeat("a", 64) + ".x": "",
		"bad_name.lan":                 "",
		"":                             "",
		"-x":                           "",
	} {
		got := Claim(name)
		if got != want {
			t.Errorf("Claim(%q) = %q, want %q", name, got, want)
		}
		if got != "" && !ValidClaim(got) {
			t.Errorf("Claim(%q) = %q, which is not a valid claim", name, got)
		}
	}
}

func TestALabelNeverShowsTheNameWithoutTheAddress(t *testing.T) {
	if got := Label("blade", "192.168.1.20"); got != "blade (192.168.1.20)" {
		t.Errorf("got %q", got)
	}
	if got := Label("", "127.0.0.1:60001"); got != "127.0.0.1:60001" {
		t.Errorf("got %q", got)
	}
}

// A destination is a DNS name, '_' and a trailing '.' included, or an IP
// literal with no brackets and no zone (jump.md §4.2).
func TestADestinationIsANameOrALiteralWithNoZone(t *testing.T) {
	for h, want := range map[string]bool{
		"b": true, "my_host.example.": true, "192.0.2.1": true, "2001:db8::1": true,
		"": false, ".": false, "-b": false, "b-": false, "[::1]": false, "fe80::1%eth0": false,
		"a b": false, "a..b": false, "::ffff:192.0.2.1": true,
	} {
		if got := ValidDestination(h); got != want {
			t.Errorf("ValidDestination(%q) = %v, want %v", h, got, want)
		}
	}
}
