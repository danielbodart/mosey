package titlebar

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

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
		h := Bar(c.s)
		if h.Kind != c.want {
			t.Errorf("%+v: kind %v, want %v", c.s, h.Kind, c.want)
		}
		if h.Colour != c.want.Colour() {
			t.Errorf("%+v: colour %v, want the %v colour", c.s, h.Colour, c.want)
		}
	}
}

func TestAForgedMarkNeverHidesRoot(t *testing.T) {
	s := State{Root: true, Container: screen.Container{Name: "x"}, FarRemote: "y", Remote: "z"}
	if k := Bar(s).Kind; k != Root {
		t.Errorf("root with forged marks shows %v", k)
	}
}

func TestLocalIsAdwaitasDarkHeaderBarGrey(t *testing.T) {
	if got := Local.Colour(); got != rgb(0x2e2e32) {
		t.Errorf("local is %v, want #2e2e32", got)
	}
}

func TestEachMarkColourHasConsolesLightnessAndChroma(t *testing.T) {
	for k, accent := range map[Kind]OKLCH{
		Root:      FromSRGB(AccentRed),
		Container: FromSRGB(AccentBlue),
		Remote:    FromSRGB(AccentPurple),
	} {
		got := FromSRGB(k.Colour())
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
		if got := hex(k.Colour()); got != want {
			t.Errorf("%v is %s, want %s", k, got, want)
		}
	}
}

func TestTheSecondLineIsTheHostAndTheDirectory(t *testing.T) {
	homes := map[string]string{"blade": "/home/dan"}
	h := Bar(State{Title: "vim", Cwd: "file://blade/home/dan/src", Homes: homes, Here: "blade"})
	if h.Title != "vim" || h.Subtitle != "blade · ~/src" {
		t.Errorf("got %q / %q, want vim / blade · ~/src", h.Title, h.Subtitle)
	}
}

func TestWithNoDirectoryTheSecondLineIsTheHostAlone(t *testing.T) {
	if got := Bar(State{Here: "blade"}).Subtitle; got != "blade" {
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

func TestAContainerShowsItsHost(t *testing.T) {
	s := State{
		Cwd:       "file://toolbx/home/dan",
		Container: screen.Container{Name: "fedora", Runtime: "podman"},
		Homes:     map[string]string{"toolbx": "/home/dan"},
	}
	if got := Bar(s).Subtitle; got != "toolbx · ~" {
		t.Errorf("subtitle %q, want %q", got, "toolbx · ~")
	}
	s.Cwd = ""
	if got := Bar(s).Subtitle; got != "fedora" {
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
		h := Bar(State{Container: screen.Container{Name: name}, Cwd: "file:///x"})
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
	h := Bar(s)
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
	h = Bar(State{Cwd: "file:///" + strings.Repeat("ab/", 100) + "end"})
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
	h = Bar(State{Cwd: "file:///漢字漢字/目录"})
	if got := h.Fit(7, wide); got != "…/目录" || wide(got) > 7 {
		t.Errorf("wide runes: %q", got)
	}
}
