package frame

import (
	"net/url"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// chainOf is the terminal frame's chain, the claims named as they draw.
func chainOf(p Path, t Terminal) string { return TerminalFacts(p, t).Chain() }

// The bug of 2026-12-28: a local window ran `mosey server` nested. The
// local shell's OSC 7 named dan-desktop, and the nested client marked the
// session server. The bar must say server, and must not show
// dan-desktop's directory [D: Dan, 2026-12-28].
func TestANestedRemoteMarkRanksAboveAStaleLocalDirectory(t *testing.T) {
	p := Path{Here: "dan-desktop", Server: "dan-desktop"}
	f := TerminalFacts(p, Terminal{Cwd: "file://dan-desktop/home/dan", FarRemote: "server", Homes: map[string]string{"dan-desktop": "/home/dan"}})
	if f.Last() != "server" {
		t.Errorf("the keys go to %q, want server", f.Last())
	}
	if got := f.Chain(); got != "dan-desktop › server" {
		t.Errorf("chain %q", got)
	}
	if f.Dir != "" {
		t.Errorf("the bar shows dan-desktop's directory %q", f.Dir)
	}
	if f.Kind != titlebar.Remote {
		t.Errorf("kind %v, want remote", f.Kind)
	}
	if h := f.Hops[len(f.Hops)-1]; !h.Claim {
		t.Errorf("the nested host %+v is not a claim", h)
	}
	if strings.Contains(f.Spoken(), "~") {
		t.Errorf("spoken %q names a directory", f.Spoken())
	}
}

// When the nested client's shell writes its own directory, under the
// mark's host or under none, it shows.
func TestANestedDirectoryShowsWhenItNamesTheMarksHost(t *testing.T) {
	p := Path{Here: "dan-desktop", Server: "dan-desktop"}
	for _, c := range []struct{ far, cwd string }{
		{"server", "file://server/srv"},
		{"server", "file://SERVER/srv"},
		{"dan@server", "file://server/srv"},
		{"ssh://server:2222", "file://server/srv"},
		{"server", "file:///srv"},
		{"server", "file://localhost/srv"},
	} {
		f := TerminalFacts(p, Terminal{FarRemote: c.far, Cwd: c.cwd})
		if f.Dir != "/srv" {
			t.Errorf("%q under %q: dir %q", c.cwd, c.far, f.Dir)
		}
	}
	// Another host under the mark is dropped, hop and directory.
	f := TerminalFacts(p, Terminal{FarRemote: "server", Cwd: "file://other/srv"})
	if f.Dir != "" || f.Chain() != "dan-desktop › server" {
		t.Errorf("another host: %q, dir %q", f.Chain(), f.Dir)
	}
}

// The order is the surfaces' (ui.md §13): the hops the client measured,
// the server's facts, then the claims.
func TestTheTerminalChainIsMeasuredHopsThenClaims(t *testing.T) {
	cases := []struct {
		name string
		p    Path
		t    Terminal
		want string
	}{
		{"a local session", Path{Here: "blade"}, Terminal{}, "blade"},
		{"before the first screen", Path{Here: "blade", Remote: "far"}, Terminal{}, "far"},
		{"the server's measured host", Path{Here: "blade", Remote: "far", Server: "frisket"}, Terminal{}, "frisket"},
		{"no host in OSC 7", Path{Server: "frisket"}, Terminal{Cwd: "file:///x"}, "frisket"},
		{"localhost in OSC 7", Path{Server: "frisket"}, Terminal{Cwd: "file://localhost/x"}, "frisket"},
		{"the server's own name", Path{Server: "frisket"}, Terminal{Cwd: "file://FRISKET/x"}, "frisket"},
		{"a plain ssh", Path{Server: "frisket"}, Terminal{Cwd: "file://other/x"}, "frisket › other"},
		{"a chase container", Path{Server: "frisket"}, Terminal{Cwd: "file://chase-trusted/x", Container: "trusted"}, "frisket › chase-trusted › trusted"},
		{"localhost in a container", Path{Server: "frisket"}, Terminal{Cwd: "file://LOCALHOST/x", Container: "trusted"}, "frisket › trusted"},
		{"a nested client", Path{Server: "frisket"}, Terminal{FarRemote: "nest"}, "frisket › nest"},
		{"a nested client and its shell", Path{Server: "frisket"}, Terminal{FarRemote: "nest", Cwd: "file://nest/x"}, "frisket › nest"},
		{"names that draw nothing", Path{Server: "frisket"}, Terminal{Cwd: "file://%E2%80%8B/x"}, "frisket"},
		{"a control", Path{Server: "frisket"}, Terminal{Cwd: "file://a%1Bb/x"}, "frisket › ab"},
		{"the server's rule is Text's", Path{Server: "a b%1B"}, Terminal{}, "a b%1B"},
		{"jump: before B's screen", Path{Jump: "a", Remote: "b", Here: "blade"}, Terminal{}, "a › b"},
		{"jump: B's host", Path{Jump: "a", Remote: "b", Server: "frisket"}, Terminal{}, "a › frisket"},
		{"jump: B's container", Path{Jump: "a", Remote: "b", Server: "frisket"}, Terminal{Cwd: "file://chase-trusted/x"}, "a › frisket › chase-trusted"},
		{"jump: a faked hop", Path{Jump: "a", Server: "frisket"}, Terminal{Cwd: "file://a%20%E2%80%BA%20b/x"}, "a › frisket › ab"},
		{"jump: a control in A", Path{Jump: "a\x1b", Server: "frisket"}, Terminal{}, "a › frisket"},
		{"a faked hop in a container name", Path{Server: "frisket"}, Terminal{Container: "trusted › prod"}, "frisket › trustedprod"},
		{"a faked separator", Path{Server: "frisket"}, Terminal{FarRemote: "nest · ~/safe"}, "frisket › nestsafe"},
		{"an IDN", Path{Server: "srv"}, Terminal{Cwd: "file://b%C3%BCcher.example/x"}, "srv › bücher.example"},
		{"a container with _", Path{Server: "srv"}, Terminal{Container: "my_box-2.dev"}, "srv › my_box-2.dev"},
		{"IPv6", Path{Server: "srv"}, Terminal{Cwd: "file://%5B::1%5D/x"}, "srv › ::1"},
		{"a lone combining mark", Path{Server: "srv"}, Terminal{FarRemote: "\u0308x"}, "srv › x"},
		{"an OSC 7 host of only symbols", Path{Server: "srv"}, Terminal{Cwd: "file://%E2%80%BA%20%E2%9C%93/x", Container: "box"}, "srv › box"},
		{"a container name of only symbols", Path{Server: "srv"}, Terminal{Container: "› ✓", FarRemote: "nest"}, "srv › nest"},
	}
	for _, c := range cases {
		if got := chainOf(c.p, c.t); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// No source of a claim can show a tick, which will mark verified hops.
func TestAClaimCannotShowATick(t *testing.T) {
	for _, tick := range []string{"✓", "✔", "☐", "☑", "☒", "🗸", "🗹", "√", "✅", "⃣", "️"} {
		for _, term := range []Terminal{
			{Cwd: "file://" + url.PathEscape("box"+tick) + "/x"},
			{Container: "box" + tick},
			{FarRemote: "box" + tick},
		} {
			if got := chainOf(Path{Server: "srv"}, term); got != "srv › box" {
				t.Errorf("%+v: %q", term, got)
			}
		}
	}
}

// The colour follows screen.md §8.8: root, measured or claimed, then a
// container mark, then remote, then local. A claim can only add red
// (Dan, 2026-12-28); a forged mark never hides measured red.
func TestTheTerminalColourFollowsRootThenContainerThenRemoteThenLocal(t *testing.T) {
	here := Path{Here: "blade"}
	far := Path{Here: "blade", Remote: "blade2"}
	cases := []struct {
		name string
		p    Path
		t    Terminal
		want titlebar.Kind
	}{
		{"local", here, Terminal{}, titlebar.Local},
		{"remote", far, Terminal{}, titlebar.Remote},
		{"a nested client", here, Terminal{FarRemote: "blade2"}, titlebar.Remote},
		{"a jump host", Path{Jump: "a", Server: "b"}, Terminal{}, titlebar.Remote},
		{"a container", far, Terminal{Container: "dev"}, titlebar.Container},
		{"measured root", far, Terminal{Root: true, Container: "dev"}, titlebar.Root},
		{"a root claim", here, Terminal{FarRoot: true, FarRemote: "server"}, titlebar.Root},
		{"forged marks", far, Terminal{Root: true, Container: "x", FarRemote: "y"}, titlebar.Root},
		{"a name that draws nothing", here, Terminal{Container: "\u200b", Cwd: "file:///x"}, titlebar.Local},
	}
	for _, c := range cases {
		f := TerminalFacts(c.p, c.t)
		if f.Kind != c.want || f.Colour(theme.Builtin()) != c.want.Colour(theme.Builtin()) {
			t.Errorf("%s: kind %v, want %v", c.name, f.Kind, c.want)
		}
	}
}

// The roles: a measured root is on the server's hop, which is not a
// claim; a root claim is on the last claim, or, with none, is RootClaim.
// The spoken text says each, so no colour is needed to tell them apart.
func TestRootShowsWhereItWasMeasuredOrClaimed(t *testing.T) {
	f := TerminalFacts(Path{Here: "blade", Remote: "srv", Server: "srv"}, Terminal{Root: true})
	if h := f.Hops[0]; h.Role != hop.Root || h.Claim {
		t.Errorf("measured root: %+v", h)
	}
	if got := f.Spoken(); got != "root: srv (root)" {
		t.Errorf("spoken %q", got)
	}
	f = TerminalFacts(Path{Here: "blade", Server: "blade"}, Terminal{FarRemote: "server", FarRoot: true})
	if h := f.Hops[1]; h.Role != hop.Root || !h.Claim || f.Hops[0].Role != hop.Host {
		t.Errorf("a root claim: %+v", f.Hops)
	}
	if got := f.Spoken(); got != "root: blade › server (root) (claim)" {
		t.Errorf("spoken %q", got)
	}
	f = TerminalFacts(Path{Here: "blade", Server: "blade"}, Terminal{FarRoot: true})
	if !f.RootClaim || f.Hops[0].Role != hop.Host {
		t.Errorf("a root claim with no claim hop: %+v", f)
	}
	if got := f.Spoken(); got != "root: blade (root) (claim)" {
		t.Errorf("spoken %q", got)
	}
}

// The directory: the home from the server, else the homes the client
// knows, as the bar always showed it.
func TestTheTerminalDirectoryUsesTheHome(t *testing.T) {
	f := TerminalFacts(Path{Here: "blade"}, Terminal{Cwd: "file://blade/home/dan/src", Homes: map[string]string{"blade": "/home/dan"}})
	if f.Dir != "~/src" || f.Chain() != "blade" {
		t.Errorf("%q, dir %q", f.Chain(), f.Dir)
	}
	f = TerminalFacts(Path{Jump: "a", Server: "b"}, Terminal{Cwd: "file://b/home/dan/src", Home: "/home/dan"})
	if f.Dir != "~/src" || f.Chain() != "a › b" {
		t.Errorf("jump: %q, dir %q", f.Chain(), f.Dir)
	}
}

// Each launch path gives the frame from the same facts (jump.md §14.1,
// ui.md §13). Path A, the start screen, and path B, `mosey server` in a
// local shell that hands up, both push server with no jump host, so
// both say server. The path that still nests says server as a claim
// after this machine: never this machine alone.
func TestEachLaunchPathNamesTheHostTheKeysGoTo(t *testing.T) {
	cases := []struct {
		name  string
		p     Path
		t     Terminal
		last  string
		claim bool
	}{
		{"path A: the start screen", Path{Here: "dan-desktop", Remote: "server", Server: "server"}, Terminal{Cwd: "file://server/home/dan"}, "server", false},
		{"path B: a hand-up from a local shell", Path{Here: "dan-desktop", Remote: "server", Server: "server"}, Terminal{}, "server", false},
		{"a hand-up through a jump host", Path{Here: "dan-desktop", Remote: "b", Jump: "server", Server: "b"}, Terminal{}, "b", false},
		{"nested: an option hand-up does not carry", Path{Here: "dan-desktop", Server: "dan-desktop"}, Terminal{FarRemote: "server", Cwd: "file://dan-desktop/home/dan"}, "server", true},
		{"a local shell", Path{Here: "dan-desktop", Server: "dan-desktop"}, Terminal{Cwd: "file://dan-desktop/home/dan"}, "dan-desktop", false},
	}
	for _, c := range cases {
		f := TerminalFacts(c.p, c.t)
		if f.Last() != c.last || f.Hops[len(f.Hops)-1].Claim != c.claim {
			t.Errorf("%s: last %q (claim %v), want %q (claim %v)", c.name, f.Last(), f.Hops[len(f.Hops)-1].Claim, c.last, c.claim)
		}
		if n := strings.Count(f.Chain(), c.last); n != 1 {
			t.Errorf("%s: %q names %s %d times", c.name, f.Chain(), c.last, n)
		}
	}
}
