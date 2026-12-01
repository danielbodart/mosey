package titlebar

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestATitleLosesControlsAndBidiOverrides(t *testing.T) {
	cases := map[string]string{
		"plain":                             "plain",
		"a\x1b]0;evil\x07b":                 "a]0;evilb",
		"\u202egnp.exe":                     "gnp.exe",
		"a\u2066b\u2069c\u200fd":            "abcd",
		"line\u2028break":                   "linebreak",
		"c1\u009bx":                         "c1x",
		"bad\xffutf8":                       "badutf8",
		"  padded\u00a0 ":                   "padded",
		"no\u00a0break":                     "no break",
		"zero\u200bwidth":                   "zerowidth",
		"family \U0001F468\u200d\U0001F469": "family \U0001F468\u200d\U0001F469",
		"café 漢字":                           "café 漢字",
	}
	for in, want := range cases {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestALongTitleIsCutOnARuneBoundaryWithAnEllipsis(t *testing.T) {
	got := Text(strings.Repeat("漢", 200))
	if len(got) > MaxLine || !utf8.ValidString(got) || !strings.HasSuffix(got, ellipsis) {
		t.Errorf("cut title is %d bytes, valid %v: %q", len(got), utf8.ValidString(got), got)
	}
	if exact := strings.Repeat("a", MaxLine); Text(exact) != exact {
		t.Errorf("a title of exactly MaxLine bytes was cut")
	}
}

func TestALongPathKeepsItsEnd(t *testing.T) {
	uri := "file://h/" + strings.Repeat("ü/", 200) + "here"
	got := Directory(uri, "", nil)
	if len(got) > MaxLine || !strings.HasPrefix(got, ellipsis) || !strings.HasSuffix(got, "/here") || !utf8.ValidString(got) {
		t.Errorf("long path became %q", got)
	}
}

func TestHomeIsShortenedOnlyForAHostWhoseHomeIsKnown(t *testing.T) {
	homes := map[string]string{"": "/home/dan", "localhost": "/home/dan", "laptop": "/home/dan/"}
	cases := map[string]string{
		"file:///home/dan":            "~",
		"file:///home/dan/":           "~",
		"file://localhost/home/dan/x": "~/x",
		"file://LAPTOP/home/dan/x":    "~/x",
		"file://laptop/home/danny":    "/home/danny",
		"file://blade/home/dan/x":     "/home/dan/x",
		"file://laptop/tmp":           "/tmp",
	}
	for uri, want := range cases {
		if got := Directory(uri, "", homes); got != want {
			t.Errorf("Directory(%q) = %q, want %q", uri, got, want)
		}
	}
}

// The measured home applies whatever host OSC 7 names: a container and a
// remote host have names of their own, and their programs give both the
// path and the home. It wins over the local homes, which are only the
// fallback for a server that does not measure it.
func TestTheMeasuredHomeIsShortenedWhateverTheHost(t *testing.T) {
	local := Homes(false, "/home/dan", "laptop")
	cases := map[string]string{
		"file://frisket/home/far/src":   "~/src",
		"file://blade.lan/home/far":     "~",
		"file://localhost/home/far/x":   "~/x",
		"file://laptop/home/dan/x":      "/home/dan/x",
		"file://frisket/home/farther/x": "/home/farther/x",
	}
	for uri, want := range cases {
		if got := Directory(uri, "/home/far", local); got != want {
			t.Errorf("Directory(%q) = %q, want %q", uri, got, want)
		}
	}
	if got := Directory("file://blade/home/far/x", "/home/far", nil); got != "~/x" {
		t.Errorf("a remote session: %q, want ~/x", got)
	}
	if got := Directory("file://laptop/home/dan/x", "", local); got != "~/x" {
		t.Errorf("an old server in a local session: %q, want ~/x", got)
	}
}

// TestAJoinerStaysOnlyBetweenTwoVisibleCharacters: U+200D draws nothing
// alone, so a title made only of joiners would show an empty top line.
func TestAJoinerStaysOnlyBetweenTwoVisibleCharacters(t *testing.T) {
	cases := map[string]string{
		"‍‍‍":                     "",
		"‍x":                      "x",
		"x‍":                      "x",
		"a ‍ b":                   "a  b",
		"a‍‍b":                    "a‍b",
		"a‍\x1bb":                 "a‍b",
		"\U0001F468‍\U0001F469‍!": "\U0001F468‍\U0001F469‍!",
	}
	for in, want := range cases {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestARootHomeIsNeverShortened(t *testing.T) {
	if got := Directory("file://h/etc", "/", map[string]string{"h": "/"}); got != "/etc" {
		t.Errorf("got %q, want /etc", got)
	}
}

func TestTheDirectoryIsPercentDecodedAndCleaned(t *testing.T) {
	cases := map[string]string{
		"file://h/my%20dir":        "/my dir",
		"file://h/a%1B%5D0%3Bx%07": "/a]0;x",
		"file://h/%E2%80%AEfdp":    "/fdp",
		"FILE://h/x":               "/x",
	}
	for uri, want := range cases {
		if got := Directory(uri, "", nil); got != want {
			t.Errorf("Directory(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestAnUnreadableURIGivesNoDirectory(t *testing.T) {
	for _, uri := range []string{"", "file:", "file://host", "http://h/x", "file://h/%zz", "file://%zz/x"} {
		if got := Directory(uri, "", nil); got != "" {
			t.Errorf("Directory(%q) = %q, want none", uri, got)
		}
	}
}

func TestALocalSessionShortensItsOwnHomeUnderEveryLocalName(t *testing.T) {
	homes := Homes(false, "/home/dan", "Laptop")
	for _, uri := range []string{"file:///home/dan/x", "file://localhost/home/dan/x", "file://laptop/home/dan/x"} {
		if got := Directory(uri, "", homes); got != "~/x" {
			t.Errorf("Directory(%q) = %q, want ~/x", uri, got)
		}
	}
}

func TestARemoteSessionNeverShortensWithTheLocalHome(t *testing.T) {
	if homes := Homes(true, "/home/dan", "laptop"); homes != nil {
		t.Errorf("a remote session has homes %v", homes)
	}
	if got := Directory("file://localhost/home/dan/x", "", Homes(true, "/home/dan", "laptop")); got != "/home/dan/x" {
		t.Errorf("a remote path became %q", got)
	}
	if homes := Homes(false, "", "laptop"); homes != nil {
		t.Errorf("no home gave homes %v", homes)
	}
}
