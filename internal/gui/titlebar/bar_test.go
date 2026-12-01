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
		s      State
		remote bool
		want   Kind
	}{
		{State{}, false, Local},
		{State{}, true, Remote},
		{State{FarRemote: "blade"}, false, Remote},
		{State{Container: box}, true, Container},
		{State{Root: true, Container: box}, true, Root},
		{State{Root: true}, false, Root},
		// Only the name makes a container, as in Console (screen.md §8.8).
		{State{Container: screen.Container{Runtime: "podman"}}, false, Local},
	}
	for _, c := range cases {
		h := Bar(c.s, c.remote)
		if h.Kind != c.want {
			t.Errorf("%+v, remote %v: kind %v, want %v", c.s, c.remote, h.Kind, c.want)
		}
		if h.Colour != c.want.Colour() {
			t.Errorf("%+v: colour %v, want the %v colour", c.s, h.Colour, c.want)
		}
	}
}

func TestAForgedMarkNeverHidesRoot(t *testing.T) {
	s := State{Root: true, Container: screen.Container{Name: "x"}, FarRemote: "y"}
	if k := Bar(s, true).Kind; k != Root {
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

func TestTheSecondLineIsTheDirectory(t *testing.T) {
	homes := map[string]string{"blade": "/home/dan"}
	h := Bar(State{Title: "vim", Cwd: "file://blade/home/dan/src", Homes: homes}, false)
	if h.Title != "vim" || h.Subtitle != "~/src" {
		t.Errorf("got %q / %q, want vim / ~/src", h.Title, h.Subtitle)
	}
}

func TestAContainerPutsItsNameBeforeTheDirectory(t *testing.T) {
	s := State{
		Cwd:       "file://toolbx/home/dan",
		Container: screen.Container{Name: "fedora", Runtime: "podman"},
		Homes:     map[string]string{"toolbx": "/home/dan"},
	}
	if got := Bar(s, false).Subtitle; got != "fedora · ~" {
		t.Errorf("subtitle %q, want %q", got, "fedora · ~")
	}
	s.Cwd = ""
	if got := Bar(s, false).Subtitle; got != "fedora" {
		t.Errorf("with no directory, subtitle %q, want fedora", got)
	}
}

func TestStateOfTakesTheGridsFacts(t *testing.T) {
	g := screen.NewGrid(1, 1)
	g.Title, g.Cwd, g.Root, g.FarRemote = "t", "file:///", true, "h"
	g.Container = screen.Container{Name: "c"}
	homes := map[string]string{"": "/root"}
	s := StateOf(g, homes)
	if s.Title != "t" || s.Cwd != "file:///" || !s.Root || s.FarRemote != "h" || s.Container.Name != "c" || s.Homes[""] != "/root" {
		t.Errorf("StateOf gave %+v", s)
	}
}

// TestAContainerNameThatDrawsNothingIsNotAContainer: the server lets
// through names that Text cleans to "" (a space, U+200B, U+00AD, a lone
// ZWJ). Blue with no name before the directory breaks the "name · path"
// form of §3.1, so such a name counts as no container.
func TestAContainerNameThatDrawsNothingIsNotAContainer(t *testing.T) {
	for _, name := range []string{" ", "​", "­", "‍", "‍‍"} {
		h := Bar(State{Container: screen.Container{Name: name}, Cwd: "file://h/x"}, false)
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

// A subtitle too wide for the bar keeps the container name and the end of
// the path, and "…" takes the place of the path's start (§3.1). The cut
// falls before a "/" when a whole last part fits.
func TestASubtitleTooWideLosesTheStartOfThePathNotTheName(t *testing.T) {
	s := State{
		Cwd:       "file://frisket/home/far/src/mosey/cmd",
		Container: screen.Container{Name: "frisket · trusted"},
		Home:      "/home/far",
	}
	h := Bar(s, false)
	if h.Subtitle != "frisket · trusted · ~/src/mosey/cmd" {
		t.Fatalf("subtitle %q", h.Subtitle)
	}
	cases := map[int]string{
		100: "frisket · trusted · ~/src/mosey/cmd",
		35:  "frisket · trusted · ~/src/mosey/cmd",
		34:  "frisket · trusted · …/mosey/cmd",
		31:  "frisket · trusted · …/mosey/cmd",
		30:  "frisket · trusted · …/cmd",
		25:  "frisket · trusted · …/cmd",
		24:  "frisket · trusted · …cmd",
		22:  "frisket · trusted · …d",
		21:  "frisket · trusted · …",
		20:  "frisket · trusted · ~/src/mosey/cmd",
	}
	for max, want := range cases {
		if got := h.Fit(max, runes); got != want {
			t.Errorf("Fit(%d) = %q, want %q", max, got, want)
		}
		if got := h.Fit(max, runes); runes(got) > max && got != h.Subtitle {
			t.Errorf("Fit(%d) = %q is %d wide", max, got, runes(got))
		}
	}
	// With no container, only the path is cut; a path that tail already
	// cut is not cut with a second "…".
	h = Bar(State{Cwd: "file://h/" + strings.Repeat("ab/", 100) + "end"}, false)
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
	h = Bar(State{Cwd: "file://h/漢字漢字/目录"}, false)
	if got := h.Fit(7, wide); got != "…/目录" || wide(got) > 7 {
		t.Errorf("wide runes: %q", got)
	}
}
