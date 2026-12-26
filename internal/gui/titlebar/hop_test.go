package titlebar

import (
	"net/url"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// TestAContainerNameCannotFakeAHop: the container name comes from output
// (OSC 666), so " › " in it must not show as a second hop.
func TestAContainerNameCannotFakeAHop(t *testing.T) {
	s := State{Server: "frisket", Container: screen.Container{Name: "trusted › prod"}, Cwd: "file:///x"}
	if got := Bar(s, theme.Builtin()).Subtitle; got != "frisket › trustedprod · /x" {
		t.Errorf("subtitle %q, want %q", got, "frisket › trustedprod · /x")
	}
}

// TestAnOSC7HostCannotFakeAHop: a percent-encoded "›" (%E2%80%BA) in the
// OSC 7 host is dropped after it is decoded.
func TestAnOSC7HostCannotFakeAHop(t *testing.T) {
	s := State{Server: "frisket", Cwd: "file://a%20%E2%80%BA%20b/x"}
	if got := Host(s); got != "frisket › ab" {
		t.Errorf("host %q, want %q", got, "frisket › ab")
	}
}

// TestAShellHostCannotFakeTheSeparator: " · " in a name must not show
// where the directory seems to start.
func TestAShellHostCannotFakeTheSeparator(t *testing.T) {
	s := State{Server: "frisket", FarRemote: "nest · ~/safe", Cwd: "file:///x"}
	if got := Bar(s, theme.Builtin()).Subtitle; got != "frisket › nestsafe · /x" {
		t.Errorf("subtitle %q, want %q", got, "frisket › nestsafe · /x")
	}
}

// TestAShellHostCannotShowATick: ticks will mark verified hops, so no
// source of the shell's host can show one.
func TestAShellHostCannotShowATick(t *testing.T) {
	for _, tick := range []string{"✓", "✔", "☐", "☑", "☒", "🗸", "🗹", "√", "✅", "⃣", "️"} {
		for _, s := range []State{
			{Server: "srv", Cwd: "file://" + url.PathEscape("box"+tick) + "/x"},
			{Server: "srv", Container: screen.Container{Name: "box" + tick}},
			{Server: "srv", FarRemote: "box" + tick},
		} {
			if got := Host(s); got != "srv › box" {
				t.Errorf("%+v: host %q, want %q", s, got, "srv › box")
			}
		}
	}
}

// TestTheShellHostKeepsNamesInAnyScript checks what the allow-list
// keeps: an IDN host name, a container name with "_", and an IPv6
// address.
func TestTheShellHostKeepsNamesInAnyScript(t *testing.T) {
	cases := []struct {
		s    State
		want string
	}{
		{State{Server: "srv", Cwd: "file://b%C3%BCcher.example/x"}, "srv › bücher.example"},
		{State{Server: "srv", Container: screen.Container{Name: "bücher"}}, "srv › bücher"},
		// "u" and a combining diaeresis stay as they are.
		{State{Server: "srv", FarRemote: "bücher"}, "srv › bücher"},
		{State{Server: "srv", Container: screen.Container{Name: "my_box-2.dev"}}, "srv › my_box-2.dev"},
		{State{Server: "srv", Cwd: "file://%5B::1%5D/x"}, "srv › ::1"},
		{State{Server: "srv", FarRemote: "漢字"}, "srv › 漢字"},
		// A mark with no letter before it would sit on the space.
		{State{Server: "srv", FarRemote: "̈x"}, "srv › x"},
	}
	for _, c := range cases {
		if got := Host(c.s); got != c.want {
			t.Errorf("%+v: host %q, want %q", c.s, got, c.want)
		}
	}
}

// TestAShellHostOfOnlySymbolsFallsThrough: a source that HopName cleans
// to "" says nothing, so the next source shows. A container name of only
// symbols is no container.
func TestAShellHostOfOnlySymbolsFallsThrough(t *testing.T) {
	s := State{Server: "srv", Cwd: "file://%E2%80%BA%20%E2%9C%93/x", Container: screen.Container{Name: "box"}}
	if got := Host(s); got != "srv › box" {
		t.Errorf("an OSC 7 host of only symbols: host %q, want %q", got, "srv › box")
	}
	s = State{Server: "srv", Container: screen.Container{Name: "› ✓"}, FarRemote: "nest"}
	if got := Host(s); got != "srv › nest" {
		t.Errorf("a container name of only symbols: host %q, want %q", got, "srv › nest")
	}
	if k := Bar(s, theme.Builtin()).Kind; k != Remote {
		t.Errorf("a container name of only symbols gives kind %v, want remote", k)
	}
}

// TestTheServerHostKeepsItsOwnRule: HopName is only for names from
// output. The server's host is cleaned with Text, as before.
func TestTheServerHostKeepsItsOwnRule(t *testing.T) {
	if got := Host(State{Server: "a b%1B"}); got != "a b%1B" {
		t.Errorf("host %q, want %q", got, "a b%1B")
	}
}

func TestALongHopNameIsCutToMaxLine(t *testing.T) {
	if got := HopName(strings.Repeat("a", 2*MaxLine)); len(got) > MaxLine || !strings.HasSuffix(got, ellipsis) {
		t.Errorf("a long name is not cut: %d bytes", len(got))
	}
}
