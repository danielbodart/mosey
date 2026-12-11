package links

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// row makes a row of cells from s, one narrow cell per byte, with a space
// as a blank.
func row(s string) []screen.Cell {
	cells := make([]screen.Cell, len(s))
	for i := 0; i < len(s); i++ {
		cells[i] = screen.Cell{Width: 1}
		if s[i] != ' ' {
			cells[i].Text = s[i : i+1]
		}
	}
	return cells
}

func urls(ls []Link) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.URL)
	}
	return out
}

func TestDetectFindsPlainHTTPAndHTTPSURLs(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"see https://example.com/a?b=c#d now", []string{"https://example.com/a?b=c#d"}},
		{"http://a.example http://b.example", []string{"http://a.example", "http://b.example"}},
		{"HTTPS://Example.COM/", []string{"HTTPS://Example.COM/"}},
		{"http://[::1]:8080/x", []string{"http://[::1]:8080/x"}},
		{"no link here", nil},
	}
	for _, c := range cases {
		if got := urls(Detect(row(c.text))); !equal(got, c.want) {
			t.Errorf("Detect(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

func TestTrailingPunctuationIsNotPartOfTheURL(t *testing.T) {
	cases := []struct{ text, want string }{
		{"Go to https://example.com.", "https://example.com"},
		{"https://example.com/a, https://x", "https://example.com/a"},
		{"'https://example.com/q?'", "https://example.com/q"},
		{"really https://example.com!?", "https://example.com"},
		{"https://example.com/a;:", "https://example.com/a"},
	}
	for _, c := range cases {
		got := Detect(row(c.text))
		if len(got) == 0 || got[0].URL != c.want {
			t.Errorf("Detect(%q) = %q, want first %q", c.text, urls(got), c.want)
		}
	}
}

func TestAnUnbalancedClosingBracketIsNotPartOfTheURL(t *testing.T) {
	cases := []struct{ text, want string }{
		{"(see https://example.com/x).", "https://example.com/x"},
		{"https://en.wikipedia.org/wiki/Go_(game)", "https://en.wikipedia.org/wiki/Go_(game)"},
		{"[https://example.com/a]", "https://example.com/a"},
		{"https://example.com/[a]]", "https://example.com/[a]"},
		{"{https://example.com/}", "https://example.com/"},
	}
	for _, c := range cases {
		got := Detect(row(c.text))
		if len(got) != 1 || got[0].URL != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.text, urls(got), c.want)
		}
	}
}

func TestDelimitersEndAURL(t *testing.T) {
	for _, text := range []string{
		`"https://example.com/a"`,
		"<https://example.com/a>",
		"`https://example.com/a`",
		"https://example.com/a b",
	} {
		got := Detect(row(text))
		if len(got) != 1 || got[0].URL != "https://example.com/a" {
			t.Errorf("Detect(%q) = %q, want https://example.com/a", text, urls(got))
		}
	}
}

func TestAURLInsideAWordIsNotALink(t *testing.T) {
	for _, text := range []string{"xhttps://example.com", "9http://example.com"} {
		if got := Detect(row(text)); len(got) != 0 {
			t.Errorf("Detect(%q) = %q, want none", text, urls(got))
		}
	}
}

func TestASchemeWithNoHostIsNotALink(t *testing.T) {
	for _, text := range []string{"https://", "http:// x", "https://.", "http:///path", "https://user@host.example/"} {
		if got := Detect(row(text)); len(got) != 0 {
			t.Errorf("Detect(%q) = %q, want none", text, urls(got))
		}
	}
}

func TestOtherSchemesAreNotDetected(t *testing.T) {
	for _, text := range []string{"ftp://example.com", "file:///etc/passwd", "javascript:alert(1)", "mailto:a@b.example"} {
		if got := Detect(row(text)); len(got) != 0 {
			t.Errorf("Detect(%q) = %q, want none", text, urls(got))
		}
	}
}

func TestDetectGivesTheColumnsTheURLCovers(t *testing.T) {
	got := Detect(row("ab https://e.example/ cd"))
	if len(got) != 1 || got[0].Start != 3 || got[0].End != 21 || got[0].OSC8 {
		t.Fatalf("Detect = %+v, want columns 3 to 21, not OSC 8", got)
	}
}

func TestAWideCharacterEndsAURL(t *testing.T) {
	cells := row("https://example.com/a  ")
	cells[21] = screen.Cell{Text: "語", Width: 2}
	cells[22] = screen.Cell{Width: 0}
	got := Detect(cells)
	if len(got) != 1 || got[0].URL != "https://example.com/a" || got[0].End != 21 {
		t.Fatalf("Detect = %+v, want https://example.com/a ending at 21", got)
	}
}

func TestNonASCIITextEndsAURL(t *testing.T) {
	cells := row("https://example.com/ab")
	cells[21] = screen.Cell{Text: "é", Width: 1}
	got := Detect(cells)
	if len(got) != 1 || got[0].URL != "https://example.com/a" {
		t.Fatalf("Detect = %q, want https://example.com/a", urls(got))
	}
}

func TestAnOSC8LinkWinsOverTheText(t *testing.T) {
	cells := row("xx https://text.example/ yy")
	for x := 3; x < 7; x++ {
		cells[x].Style.Link = "https://osc8.example/"
	}
	l, ok := At(cells, 5)
	want := Link{URL: "https://osc8.example/", Start: 3, End: 7, OSC8: true}
	if !ok || l != want {
		t.Fatalf("At(5) = %+v, %v, want %+v", l, ok, want)
	}
	// The OSC 8 link covers the scheme, so the rest of the text is no URL.
	if l, ok := At(cells, 10); ok {
		t.Fatalf("At(10) = %+v, want no link", l)
	}
}

// A detected URL ends at a cell with an OSC 8 link, so that every column
// in the range that At gives has that same link. Else the window
// underlines one URL, and a click inside it opens another.
func TestADetectedURLNeverCoversAnOSC8Cell(t *testing.T) {
	cells := row("https://a.example/xyz")
	for x := 18; x < 21; x++ {
		cells[x].Style.Link = "mailto:a@b.example"
	}
	l, ok := At(cells, 10)
	want := Link{URL: "https://a.example/", Start: 0, End: 18}
	if !ok || l != want {
		t.Fatalf("At(10) = %+v, %v, want %+v", l, ok, want)
	}
	if l, ok := At(cells, 18); ok {
		t.Fatalf("At(18) = %+v, want no link (G15)", l)
	}

	cells = row("https://a.example/xyz")
	for x := 0; x < 5; x++ {
		cells[x].Style.Link = "https://osc8.example/"
	}
	if got := Detect(cells); len(got) != 0 {
		t.Fatalf("Detect = %+v, want none: the OSC 8 link covers the scheme", got)
	}
	if l, ok := At(cells, 10); ok {
		t.Fatalf("At(10) = %+v, want no link", l)
	}
}

func TestAnOSC8LinkOfAnotherSchemeDoesNothing(t *testing.T) {
	cells := row("mail me")
	for x := range cells {
		cells[x].Style.Link = "mailto:a@b.example"
	}
	if l, ok := At(cells, 2); ok {
		t.Fatalf("At = %+v, want no link (G15)", l)
	}
}

func TestAtOutsideTheRowHasNoLink(t *testing.T) {
	cells := row("https://example.com")
	for _, x := range []int{-1, len(cells), 1 << 30} {
		if _, ok := At(cells, x); ok {
			t.Errorf("At(%d) has a link", x)
		}
	}
	if _, ok := At(cells, 0); !ok {
		t.Error("At(0) has no link")
	}
}

// A URL can fill a row as wide as the screen allows. Every column of it
// gives the same link, so the underline and a click agree. This is the
// shape of the input that hung FuzzDetect (nightly run 48601799948).
func TestEveryColumnOfAFullWidthURLGivesTheSameLink(t *testing.T) {
	text := "http://" + strings.Repeat("K", screen.MaxCols-11) + "00:0"
	cells := row(text)
	want := Link{URL: text, Start: 0, End: screen.MaxCols}
	for x := range cells {
		if l, ok := At(cells, x); !ok || l != want {
			t.Fatalf("At(%d) = %+v, %v, want %+v", x, l, ok, want)
		}
	}
}

func TestOpenableAllowsOnlyHTTPAndHTTPSWithAHost(t *testing.T) {
	good := []string{
		"http://example.com",
		"https://example.com/a/b?c=d#e",
		"HTTPS://EXAMPLE.COM",
		"https://[2001:db8::1]:443/",
		"https://example.com:8443/%20x",
	}
	bad := []string{
		"",
		"javascript:alert(1)",
		"JavaScript://example.com/%0aalert(1)",
		"file:///etc/passwd",
		"file://host/share",
		"mailto:a@b.example",
		"ftp://example.com",
		"vscode://file/x",
		"data:text/html,<script>",
		"https:example.com",
		"https:/example.com",
		"https://",
		"http:///path",
		"https://:443/",
		"https://bank.example@evil.example/",
		"https://bank.example:pw@evil.example/",
		"https://evil.example\\@bank.example/",
		"https://example.com/a b",
		"https://example.com/\x00",
		"https://example.com/\x1b]8;;\x07",
		"https://example.com/\t",
		"https://exаmple.com/",
		"https://example.com/‮",
		"https://example.com:port/",
		"//example.com",
		"example.com",
	}
	for _, u := range good {
		if !Openable(u) {
			t.Errorf("Openable(%q) = false, want true", u)
		}
	}
	for _, u := range bad {
		if Openable(u) {
			t.Errorf("Openable(%q) = true, want false", u)
		}
	}
}

func TestOpenableRefusesAURLLongerThanMaxLink(t *testing.T) {
	base := "https://example.com/"
	long := base
	for len(long) < screen.MaxLink+1 {
		long += "a"
	}
	if Openable(long) {
		t.Error("Openable accepts a URL over screen.MaxLink")
	}
	if !Openable(long[:screen.MaxLink]) {
		t.Error("Openable refuses a URL of exactly screen.MaxLink")
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
