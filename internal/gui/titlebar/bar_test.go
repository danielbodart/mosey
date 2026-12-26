package titlebar

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

func TestTheColourFollowsRootThenContainerThenRemoteThenLocal(t *testing.T) {
	box := screen.Container{Name: "dev"}
	cases := []struct {
		s    State
		want Kind
	}{
		{State{}, Local},
		{State{Remote: "blade"}, Remote},
		{State{FarRemote: "blade"}, Remote},
		{State{Container: box, Remote: "blade"}, Container},
		{State{Root: true, Container: box, Remote: "blade"}, Root},
		{State{Root: true}, Root},
		// Only the name makes a container, as in Console (screen.md §8.8).
		{State{Container: screen.Container{Runtime: "podman"}}, Local},
	}
	for _, c := range cases {
		h := Bar(c.s, theme.Builtin())
		if h.Kind != c.want {
			t.Errorf("%+v: kind %v, want %v", c.s, h.Kind, c.want)
		}
		if h.Colour != c.want.Colour(theme.Builtin()) {
			t.Errorf("%+v: colour %v, want the %v colour", c.s, h.Colour, c.want)
		}
	}
}

func TestAForgedMarkNeverHidesRoot(t *testing.T) {
	s := State{Root: true, Container: screen.Container{Name: "x"}, FarRemote: "y", Remote: "z"}
	if k := Bar(s, theme.Builtin()).Kind; k != Root {
		t.Errorf("root with forged marks shows %v", k)
	}
}

func TestLocalIsAdwaitasDarkHeaderBarGrey(t *testing.T) {
	if got := Local.Colour(theme.Builtin()); hex(got) != "#2e2e32" {
		t.Errorf("local is %v, want #2e2e32", got)
	}
}

func TestEachMarkColourHasConsolesLightnessAndChroma(t *testing.T) {
	for k, accent := range map[Kind]OKLCH{
		Root:      FromSRGB(theme.Builtin().Trust.Root),
		Container: FromSRGB(theme.Builtin().Trust.Container),
		Remote:    FromSRGB(theme.Builtin().Trust.Remote),
	} {
		got := FromSRGB(k.Colour(theme.Builtin()))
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

func TestTheSecondLineIsTheHostAndTheDirectory(t *testing.T) {
	homes := map[string]string{"blade": "/home/dan"}
	h := Bar(State{Title: "vim", Cwd: "file://blade/home/dan/src", Homes: homes, Here: "blade"}, theme.Builtin())
	if h.Title != "vim" || h.Subtitle != "blade · ~/src" {
		t.Errorf("got %q / %q, want vim / blade · ~/src", h.Title, h.Subtitle)
	}
}

func TestWithNoDirectoryTheSecondLineIsTheHostAlone(t *testing.T) {
	if got := Bar(State{Here: "blade"}, theme.Builtin()).Subtitle; got != "blade" {
		t.Errorf("subtitle %q, want blade", got)
	}
}

// TestTheHostIsTheServerThenWhereTheShellIs checks Host: the server's
// measured host first, or before the first screen the client's remote
// host or this machine's name. When the shell is on another host, that
// host follows: from the OSC 7 URI, the container name, or the nested
// client's host.
func TestTheHostIsTheServerThenWhereTheShellIs(t *testing.T) {
	box := screen.Container{Name: "trusted"}
	cases := []struct {
		s    State
		want string
	}{
		{State{Here: "blade"}, "blade"},
		{State{Remote: "far", Here: "blade"}, "far"},
		{State{Server: "frisket", Remote: "far", Here: "blade"}, "frisket"},
		{State{Server: "frisket", Cwd: "file:///x"}, "frisket"},
		{State{Server: "frisket", Cwd: "file://localhost/x"}, "frisket"},
		{State{Server: "frisket", Cwd: "file://FRISKET/x"}, "frisket"},
		// A plain ssh to a host whose shell writes OSC 7.
		{State{Server: "frisket", Cwd: "file://other/x"}, "frisket › other"},
		// A chase container writes its own host name.
		{State{Server: "frisket", Cwd: "file://chase-trusted/x", Container: box}, "frisket › chase-trusted"},
		// "localhost" in a container is the container.
		{State{Server: "frisket", Cwd: "file://LOCALHOST/x", Container: box}, "frisket › trusted"},
		{State{Server: "frisket", FarRemote: "nest"}, "frisket › nest"},
		// Before the first screen.
		{State{Cwd: "file://desk/x", Remote: "far", Here: "blade"}, "far › desk"},
		{State{Cwd: "file://desk/x"}, "desk"},
		// Names that draw nothing, and a control, are cleaned.
		{State{Server: "frisket", Cwd: "file://%E2%80%8B/x"}, "frisket"},
		{State{Server: "frisket", Cwd: "file://a%1Bb/x"}, "frisket › ab"},
		{State{Server: "a%1Bb"}, "a%1Bb"},
		{State{}, ""},
	}
	for _, c := range cases {
		if got := Host(c.s); got != c.want {
			t.Errorf("%+v: host %q, want %q", c.s, got, c.want)
		}
	}
}

// Through a jump host the bar shows the measured chain "A › B" (jump.md
// §7.6, §14.3): the jump host leads, then the server, then the shell's
// host from output, which cannot take the place of either.
func TestTheJumpHostLeadsTheMeasuredChain(t *testing.T) {
	cases := []struct {
		s    State
		want string
	}{
		// Before B's first screen: A and B as the user typed them.
		{State{Jump: "a", Remote: "b", Here: "blade"}, "a › b"},
		// B's server measures its own host.
		{State{Jump: "a", Server: "frisket", Remote: "b"}, "a › frisket"},
		{State{Jump: "a", Server: "frisket", Remote: "b", Cwd: "file://chase-trusted/x"}, "a › frisket › chase-trusted"},
		// Output cannot fake the jump host: its name is cleaned.
		{State{Jump: "a", Server: "frisket", Remote: "b", Cwd: "file://a%20%E2%80%BA%20b/x"}, "a › frisket › ab"},
		// A control in the client's own text is cleaned as the server's is.
		{State{Jump: "a\x1b", Server: "frisket"}, "a › frisket"},
		// No jump host: as before.
		{State{Server: "frisket", Remote: "b"}, "frisket"},
	}
	for _, c := range cases {
		if got := Host(c.s); got != c.want {
			t.Errorf("%+v: host %q, want %q", c.s, got, c.want)
		}
	}
}

// A session through a jump host is remote, whatever B's own marks say
// below root and container.
func TestASessionThroughAJumpHostIsRemote(t *testing.T) {
	if k := Bar(State{Jump: "a", Server: "b"}, theme.Builtin()).Kind; k != Remote {
		t.Errorf("kind %v, want remote", k)
	}
	if h := Bar(State{Jump: "a", Server: "b", Cwd: "file://b/home/dan/src", Homes: map[string]string{"b": "/home/dan"}}, theme.Builtin()); h.Subtitle != "a › b · ~/src" {
		t.Errorf("subtitle %q, want %q", h.Subtitle, "a › b · ~/src")
	}
}

func TestAContainerShowsItsHost(t *testing.T) {
	s := State{
		Cwd:       "file://toolbx/home/dan",
		Container: screen.Container{Name: "fedora", Runtime: "podman"},
		Homes:     map[string]string{"toolbx": "/home/dan"},
	}
	if got := Bar(s, theme.Builtin()).Subtitle; got != "toolbx · ~" {
		t.Errorf("subtitle %q, want %q", got, "toolbx · ~")
	}
	s.Cwd = ""
	if got := Bar(s, theme.Builtin()).Subtitle; got != "fedora" {
		t.Errorf("with no directory, subtitle %q, want fedora", got)
	}
}

func TestStateOfTakesTheGridsFacts(t *testing.T) {
	g := screen.NewGrid(1, 1)
	g.Title, g.Cwd, g.Root, g.FarRemote, g.Host = "t", "file:///", true, "h", "srv"
	g.Container = screen.Container{Name: "c"}
	homes := map[string]string{"": "/root"}
	s := StateOf(g, homes, "far", "here")
	if s.Title != "t" || s.Cwd != "file:///" || !s.Root || s.FarRemote != "h" || s.Container.Name != "c" || s.Homes[""] != "/root" || s.Remote != "far" || s.Here != "here" || s.Server != "srv" {
		t.Errorf("StateOf gave %+v", s)
	}
}

// TestAContainerNameThatDrawsNothingIsNotAContainer: the server lets
// through names that Text cleans to "" (a space, U+200B, U+00AD, a lone
// ZWJ). Blue must show where the shell is, so such a name counts as no
// container.
func TestAContainerNameThatDrawsNothingIsNotAContainer(t *testing.T) {
	for _, name := range []string{" ", "​", "­", "‍", "‍‍"} {
		h := Bar(State{Container: screen.Container{Name: name}, Cwd: "file:///x"}, theme.Builtin())
		if h.Kind != Local || h.Subtitle != "/x" {
			t.Errorf("name %q gives kind %v and subtitle %q, want local and %q", name, h.Kind, h.Subtitle, "/x")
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
// the path, and "…" takes the place of the path's start (§3.1). The cut
// falls before a "/" when a whole last part fits.
func TestASubtitleTooWideLosesTheStartOfThePathNotTheName(t *testing.T) {
	s := State{
		// localhost names no host, so the container name is the shell's
		// host.
		Server:    "frisket",
		Cwd:       "file://localhost/home/far/src/mosey/cmd",
		Container: screen.Container{Name: "trusted"},
		Home:      "/home/far",
	}
	h := Bar(s, theme.Builtin())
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
	h = Bar(State{Cwd: "file:///" + strings.Repeat("ab/", 100) + "end"}, theme.Builtin())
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
	h = Bar(State{Cwd: "file:///漢字漢字/目录"}, theme.Builtin())
	if got := h.Fit(7, wide); got != "…/目录" || wide(got) > 7 {
		t.Errorf("wide runes: %q", got)
	}
}

// The top line is "App · Title", as herdr shows an agent (§3.1). A part
// that is not there goes with its separator, and a title that is the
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
		if got := Bar(State{App: c.app, Title: c.title}, theme.Builtin()).Title; got != c.want {
			t.Errorf("app %q title %q: %q, want %q", c.app, c.title, got, c.want)
		}
	}
}

// The app is statusmark.App's result. Anything else, as an app with a
// separator in it, does not show.
func TestAnAppOutsideItsGrammarDoesNotShow(t *testing.T) {
	for _, app := range []string{"a · b", "claude\x1b", strings.Repeat("x", 17), "x…"} {
		if got := Bar(State{App: app, Title: "t"}, theme.Builtin()).Title; got != "t" {
			t.Errorf("app %q: %q", app, got)
		}
	}
}

// A top line too wide for the bar loses the end of the title, never
// the app (§3.1).
func TestATopLineTooWideLosesTheEndOfTheTitleNotTheApp(t *testing.T) {
	h := Bar(State{App: "claude", Title: "Fix the bar now"}, theme.Builtin())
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
	for _, s := range []State{{Title: "Fix the bar now"}, {App: "claude"}} {
		h := Bar(s, theme.Builtin())
		if got := h.FitTitle(3, runes); got != h.Title {
			t.Errorf("%+v: %q", s, got)
		}
	}
}
