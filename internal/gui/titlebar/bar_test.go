package titlebar

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/gui/theme"
)

func TestLocalIsAdwaitasDarkHeaderBarGrey(t *testing.T) {
	if got := Local.Colour(theme.Builtin()); hex(got) != "#2e2e32" {
		t.Errorf("local is %v, want #2e2e32", got)
	}
}

func TestEachMarkColourHasConsolesLightnessAndChroma(t *testing.T) {
	for k, accent := range map[Kind]oklch.OKLCH{
		Root:      oklch.FromSRGB(theme.Builtin().Trust.Root),
		Container: oklch.FromSRGB(theme.Builtin().Trust.Container),
		Remote:    oklch.FromSRGB(theme.Builtin().Trust.Remote),
	} {
		got := oklch.FromSRGB(k.Colour(theme.Builtin()))
		// An 8-bit colour is within about 0.005 of the exact one.
		if math.Abs(got.L-0.32) > 0.005 {
			t.Errorf("%v lightness %.4f, want 0.32", k, got.L)
		}
		if math.Abs(got.C-0.32*accent.C) > 0.005 {
			t.Errorf("%v chroma %.4f, want %.4f", k, got.C, 0.32*accent.C)
		}
		if math.Abs(got.H-accent.H) > 3 {
			t.Errorf("%v hue %.1f, want the accent's %.1f", k, got.H, accent.H)
		}
	}
}

// TestTheMarkColoursDoNotChange pins the three colours that the rule gives,
// so that a change to the conversion shows here.
func TestTheMarkColoursDoNotChange(t *testing.T) {
	for k, want := range map[Kind]string{Root: "#512323", Container: "#20344d", Remote: "#3e2946"} {
		if got := hex(k.Colour(theme.Builtin())); got != want {
			t.Errorf("%v is %s, want %s", k, got, want)
		}
	}
}

// The second line is the host and the directory, joined by the
// separator, or the one that is there. The frame gives both
// (frame.TerminalFacts); Bar does not choose a host.
func TestTheSecondLineIsTheHostAndTheDirectory(t *testing.T) {
	for _, c := range []struct{ host, dir, want string }{
		{"blade", "~/src", "blade · ~/src"},
		{"blade", "", "blade"},
		{"", "/x", "/x"},
		{"a › b", "~", "a › b · ~"},
	} {
		h := Bar("vim", "", Local, c.host, c.dir, theme.Builtin())
		if h.Title != "vim" || h.Subtitle != c.want {
			t.Errorf("%q, %q: got %q / %q, want vim / %q", c.host, c.dir, h.Title, h.Subtitle, c.want)
		}
	}
}

// The colour is the kind's (Kind.Colour).
func TestTheColourIsTheKinds(t *testing.T) {
	for _, k := range []Kind{Local, Remote, Container, Root} {
		if h := Bar("", "", k, "", "", theme.Builtin()); h.Kind != k || h.Colour != k.Colour(theme.Builtin()) {
			t.Errorf("%v: kind %v colour %v", k, h.Kind, h.Colour)
		}
	}
}

func hex(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	const digits = "0123456789abcdef"
	var s strings.Builder
	s.WriteByte('#')
	for _, v := range []uint32{r >> 8, g >> 8, b >> 8} {
		s.WriteByte(digits[v>>4])
		s.WriteByte(digits[v&15])
	}
	return s.String()
}

// runes is a width function of a monospaced font: one cell a rune.
func runes(s string) int { return utf8.RuneCountInString(s) }

// A subtitle too wide for the bar keeps the host and the end of
// the path, and "…" takes the place of the path's start (terminal.md §1).
// The cut falls before a "/" when a whole last part fits.
func TestASubtitleTooWideLosesTheStartOfThePathNotTheName(t *testing.T) {
	h := Bar("", "", Container, "frisket › trusted", Directory("file://localhost/home/far/src/mosey/cmd", "/home/far", nil), theme.Builtin())
	if h.Subtitle != "frisket › trusted · ~/src/mosey/cmd" {
		t.Fatalf("subtitle %q", h.Subtitle)
	}
	cases := map[int]string{
		100: "frisket › trusted · ~/src/mosey/cmd",
		35:  "frisket › trusted · ~/src/mosey/cmd",
		34:  "frisket › trusted · …/mosey/cmd",
		31:  "frisket › trusted · …/mosey/cmd",
		30:  "frisket › trusted · …/cmd",
		25:  "frisket › trusted · …/cmd",
		24:  "frisket › trusted · …cmd",
		22:  "frisket › trusted · …d",
		21:  "frisket › trusted · …",
		20:  "frisket › trusted · ~/src/mosey/cmd",
	}
	for max, want := range cases {
		if got := h.Fit(max, runes); got != want {
			t.Errorf("Fit(%d) = %q, want %q", max, got, want)
		}
		if got := h.Fit(max, runes); runes(got) > max && got != h.Subtitle {
			t.Errorf("Fit(%d) = %q is %d wide", max, got, runes(got))
		}
	}
	// With no host, only the path is cut; a path that tail already cut
	// is not cut with a second "…".
	h = Bar("", "", Local, "", Directory("file:///"+strings.Repeat("ab/", 100)+"end", "", nil), theme.Builtin())
	if got := h.Fit(10, runes); got != "…/ab/end" {
		t.Errorf("a long path: %q", got)
	}
	// A wide rune counts two cells, and the cut keeps the line within
	// them.
	wide := func(s string) int {
		n := 0
		for _, r := range s {
			n++
			if r >= 0x1100 {
				n++
			}
		}
		return n
	}
	h = Bar("", "", Local, "", Directory("file:///漢字漢字/目录", "", nil), theme.Builtin())
	if got := h.Fit(7, wide); got != "…/目录" || wide(got) > 7 {
		t.Errorf("wide runes: %q", got)
	}
}

// The top line is "App · Title", as herdr shows an agent (terminal.md §1).
// A part that is not there goes with its separator, and a title that is the
// app, but for case, shows once.
func TestTheTopLineJoinsTheAppAndTheTitle(t *testing.T) {
	for _, c := range []struct{ app, title, want string }{
		{"", "", ""},
		{"", "vim", "vim"},
		{"claude", "", "claude"},
		{"claude", "Fix the bar", "claude · Fix the bar"},
		{"claude", "Claude", "Claude"},
		{"claude", " \x1b ", "claude"},
		{"claude", "a‮b", "claude · ab"},
	} {
		if got := Bar(c.title, c.app, Local, "", "", theme.Builtin()).Title; got != c.want {
			t.Errorf("app %q title %q: %q, want %q", c.app, c.title, got, c.want)
		}
	}
}

// The app is statusmark.App's result. Anything else, as an app with a
// separator in it, does not show.
func TestAnAppOutsideItsGrammarDoesNotShow(t *testing.T) {
	for _, app := range []string{"a · b", "claude\x1b", strings.Repeat("x", 17), "x…"} {
		if got := Bar("t", app, Local, "", "", theme.Builtin()).Title; got != "t" {
			t.Errorf("app %q: %q", app, got)
		}
	}
}

// A top line too wide for the bar loses the end of the title, never
// the app (terminal.md §1).
func TestATopLineTooWideLosesTheEndOfTheTitleNotTheApp(t *testing.T) {
	h := Bar("Fix the bar now", "claude", Local, "", "", theme.Builtin())
	cases := map[int]string{
		100: "claude · Fix the bar now",
		24:  "claude · Fix the bar now",
		23:  "claude · Fix the bar n…",
		17:  "claude · Fix the…",
		16:  "claude · Fix th…",
		// A cut before a space keeps no space before the "…".
		14: "claude · Fix…",
		13: "claude · Fix…",
		12: "claude · Fi…",
		11: "claude · F…",
		10: "claude · …",
		9:  "claude",
		3:  "claude",
	}
	for max, want := range cases {
		if got := h.FitTitle(max, runes); got != want {
			t.Errorf("FitTitle(%d) = %q, want %q", max, got, want)
		}
	}
	// A line of one part is whole: the drawing cuts its end.
	for _, s := range [][2]string{{"Fix the bar now", ""}, {"", "claude"}} {
		h := Bar(s[0], s[1], Local, "", "", theme.Builtin())
		if got := h.FitTitle(3, runes); got != h.Title {
			t.Errorf("%q: %q", s, got)
		}
	}
}
