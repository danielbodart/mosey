package titlebar

import (
	"math"
	"strings"
	"testing"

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
