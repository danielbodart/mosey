package links

import (
	"slices"
	"strings"
	"testing"
)

func TestCommandOpensAnHTTPURLWithThePlatformsOpener(t *testing.T) {
	for goos, want := range map[string][]string{
		"linux":  {"xdg-open", "https://example.com/a?b"},
		"darwin": {"open", "https://example.com/a?b"},
	} {
		got, ok := Command(goos, "https://example.com/a?b")
		if !ok || !slices.Equal(got, want) {
			t.Errorf("Command(%q) = %q, %v; want %q", goos, got, ok, want)
		}
	}
}

func TestCommandRefusesWhatOpenableRefuses(t *testing.T) {
	for _, uri := range []string{
		"file:///etc/passwd", "mailto:a@b.example", "javascript:alert(1)",
		"https://a@b.example/", "-https://example.com/", "https://example.com/ x",
	} {
		if got, ok := Command("linux", uri); ok {
			t.Errorf("Command(%q) = %q; want no command", uri, got)
		}
	}
}

// Windows puts the URL into the browser's command line, often in
// quotes, so a quote would start an argument of its own.
func TestTheShellIsGivenNoURLWithAQuote(t *testing.T) {
	if !ShellOpenable("https://example.com/a?b=c#d") {
		t.Error("a plain URL was refused")
	}
	for _, uri := range []string{
		`https://example.com/a" -new-instance "x`, `https://example.com/"`,
		"file:///C:/Windows/System32/calc.exe", "https://a@b.example/",
	} {
		if ShellOpenable(uri) {
			t.Errorf("ShellOpenable(%q) = true", uri)
		}
	}
}

func TestCommandKnowsNoOpenerOnOtherPlatforms(t *testing.T) {
	if got, ok := Command("windows", "https://example.com/"); ok {
		t.Errorf("Command(windows) = %q; want no command", got)
	}
}

func TestStatusShowsAShortURLWhole(t *testing.T) {
	if got := Status("https://a.example/", 40); got != "https://a.example/" {
		t.Errorf("Status = %q", got)
	}
}

func TestStatusCutsALongURLAndSaysSo(t *testing.T) {
	uri := "https://a.example/" + strings.Repeat("x", 100)
	got := Status(uri, 20)
	if len(got) != 20 || !strings.HasSuffix(got, "...") || !strings.HasPrefix(uri, strings.TrimSuffix(got, "...")) {
		t.Errorf("Status = %q", got)
	}
	for cols := -1; cols <= 3; cols++ {
		if got := Status(uri, cols); len(got) != max(cols, 0) {
			t.Errorf("Status(%d) = %q", cols, got)
		}
	}
}
