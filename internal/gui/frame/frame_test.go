package frame

import (
	"testing"

	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

var (
	localPath  = Path{Here: "blade", Server: "blade"}
	remotePath = Path{Here: "blade", Remote: "srv", Server: "srv.example"}
	jumpPath   = Path{Here: "blade", Remote: "b", Jump: "a", Server: "b.internal"}
)

func measured(r hop.Role, name string) hop.Hop { return hop.Hop{Role: r, Name: name} }
func claimed(r hop.Role, name string) hop.Hop  { return hop.Hop{Role: r, Name: name, Claim: true} }

func TestTheServerShowsOnceAsTheClientMeasuredIt(t *testing.T) {
	for name, c := range map[string]struct {
		p    Path
		hops hop.Chain
		want string
	}{
		"a local session":                 {localPath, hop.Chain{measured(hop.Host, "blade")}, "blade"},
		"a remote session":                {remotePath, hop.Chain{measured(hop.Host, "srv-own-name")}, "srv.example"},
		"through a jump host":             {jumpPath, hop.Chain{measured(hop.Host, "b")}, "a › b.internal"},
		"no terminal, so no grid":         {Path{Here: "blade", Remote: "srv"}, hop.Chain{measured(hop.Host, "x")}, "srv"},
		"an origin's hop follows":         {remotePath, hop.Chain{measured(hop.Host, "x"), measured(hop.Container, "chase-trusted")}, "srv.example › chase-trusted"},
		"a session on this machine first": {Path{Here: "blade"}, hop.Chain{measured(hop.Host, "blade")}, "blade"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FactsOf(c.p, Surface{Hops: c.hops}).Chain(); got != c.want {
				t.Fatalf("chain %q, want %q", got, c.want)
			}
		})
	}
}

func TestARootHopAlwaysMakesTheFrameRed(t *testing.T) {
	for name, c := range map[string]struct {
		p    Path
		hops hop.Chain
	}{
		"a root first hop":            {localPath, hop.Chain{measured(hop.Root, "blade")}},
		"a root first hop, remote":    {remotePath, hop.Chain{measured(hop.Root, "srv")}},
		"a root first hop, container": {remotePath, hop.Chain{measured(hop.Root, "srv"), measured(hop.Container, "c")}},
		"a root hop after a host hop": {remotePath, hop.Chain{measured(hop.Host, "srv"), measured(hop.Root, "c")}},
		"a root hop through a jump":   {jumpPath, hop.Chain{measured(hop.Root, "b")}},
	} {
		t.Run(name, func(t *testing.T) {
			f := FactsOf(c.p, Surface{Hops: c.hops})
			if f.Kind != titlebar.Root || f.Colour(theme.Builtin()) != titlebar.Root.Colour(theme.Builtin()) {
				t.Fatalf("kind %v, colour %v, want root", f.Kind, f.Colour(theme.Builtin()))
			}
		})
	}
	// The first hop's role goes on the client's last hop: the server.
	f := FactsOf(jumpPath, Surface{Hops: hop.Chain{measured(hop.Root, "b")}})
	if got := f.Hops[len(f.Hops)-1]; got.Role != hop.Root || got.Name != "b.internal" {
		t.Fatalf("the server's hop is %+v, want root b.internal", got)
	}
	if f.Hops[0].Role != hop.Host {
		t.Fatalf("the jump host is %v, want host", f.Hops[0].Role)
	}
}

func TestAClaimNeverChangesTheColour(t *testing.T) {
	for _, p := range []Path{localPath, remotePath, jumpPath} {
		base := hop.Chain{measured(hop.Host, "srv")}
		want := FactsOf(p, Surface{Hops: base}).Kind
		for _, r := range []hop.Role{hop.Host, hop.Root, hop.Container} {
			f := FactsOf(p, Surface{Hops: append(base, claimed(r, "relay"))})
			if f.Kind != want {
				t.Fatalf("%+v: a %v claim gives %v, want %v", p, r, f.Kind, want)
			}
			if f.Claims() != 1 || !f.Hops[len(f.Hops)-1].Claim {
				t.Fatalf("the claim is not drawn as a claim: %+v", f.Hops)
			}
		}
	}
	// A measured hop after a claim is refused by hop.Read; if one comes
	// here anyway it counts as a claim, so it gives no colour either.
	f := FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade"), claimed(hop.Host, "r"), measured(hop.Root, "x")}})
	if f.Kind != titlebar.Local || f.Claims() != 2 {
		t.Fatalf("kind %v with %d claims, want local with 2", f.Kind, f.Claims())
	}
}

func TestTheColourFollowsTheTitleBarsOrder(t *testing.T) {
	for name, c := range map[string]struct {
		p    Path
		hops hop.Chain
		want titlebar.Kind
	}{
		"local":                {localPath, hop.Chain{measured(hop.Host, "blade")}, titlebar.Local},
		"remote":               {remotePath, hop.Chain{measured(hop.Host, "srv")}, titlebar.Remote},
		"jump":                 {jumpPath, hop.Chain{measured(hop.Host, "b")}, titlebar.Remote},
		"local container":      {localPath, hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "c")}, titlebar.Container},
		"remote container":     {remotePath, hop.Chain{measured(hop.Host, "srv"), measured(hop.Container, "c")}, titlebar.Container},
		"root over container":  {remotePath, hop.Chain{measured(hop.Root, "srv"), measured(hop.Container, "c")}, titlebar.Root},
		"container over claim": {localPath, hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "c"), claimed(hop.Root, "r")}, titlebar.Container},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FactsOf(c.p, Surface{Hops: c.hops}).Kind; got != c.want {
				t.Fatalf("kind %v, want %v", got, c.want)
			}
		})
	}
}

func TestAnUnreadableHopChainShowsTheHopsBeforeTheUnknownOneTheMarkAndTheRootColour(t *testing.T) {
	// a2ui gives the hops before the unknown one, and UnknownHop.
	f := FactsOf(remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv"), measured(hop.Container, "c")}, UnknownHop: true})
	if got, want := f.Chain(), "srv.example › c › unknown hop"; got != want {
		t.Fatalf("chain %q, want %q", got, want)
	}
	if f.Kind != titlebar.Root || !f.Unknown {
		t.Fatalf("kind %v unknown %v, want root and unknown", f.Kind, f.Unknown)
	}
	// The unknown hop was the first: only the client's path shows.
	f = FactsOf(localPath, Surface{UnknownHop: true})
	if got, want := f.Chain(), "blade › unknown hop"; got != want || f.Kind != titlebar.Root {
		t.Fatalf("chain %q kind %v, want %q and root", got, f.Kind, want)
	}
	// A role this build does not know, given here directly, stops the
	// chain in the same way.
	f = FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "c"), {Role: 9, Name: "vm"}, measured(hop.Container, "d")}})
	if got, want := f.Chain(), "blade › c › unknown hop"; got != want || f.Kind != titlebar.Root {
		t.Fatalf("chain %q kind %v, want %q and root", got, f.Kind, want)
	}
}

func TestNoHopNameMakesASeparatorATickOrMoreHops(t *testing.T) {
	f := FactsOf(remotePath, Surface{
		Hops:  hop.Chain{measured(hop.Host, "srv"), measured(hop.Container, "trusted › prod ✓"), claimed(hop.Host, "a · b")},
		Label: "my › label ✓",
	})
	if got, want := f.Line(), "srv.example › trustedprod › ab · mylabel"; got != want {
		t.Fatalf("line %q, want %q", got, want)
	}
	if len(f.Hops) != 3 {
		t.Fatalf("%d hops, want 3", len(f.Hops))
	}
}

func TestAHopNameThatCleansToNothingStillShowsAsAHop(t *testing.T) {
	f := FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "✓​")}})
	if got, want := f.Chain(), "blade › "+Unnamed; got != want {
		t.Fatalf("chain %q, want %q", got, want)
	}
	if f.Kind != titlebar.Container {
		t.Fatalf("kind %v, want container", f.Kind)
	}
	if titlebar.HopName(Unnamed) != "" {
		t.Fatal("a name from the wire can clean to Unnamed")
	}
}

func TestTheLabelShowsAfterTheChain(t *testing.T) {
	f := FactsOf(remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv")}, Label: "herdr"})
	if got, want := f.Line(), "srv.example · herdr"; got != want {
		t.Fatalf("line %q, want %q", got, want)
	}
	if f.Chain() != "srv.example" {
		t.Fatalf("the label is in the chain: %q", f.Chain())
	}
	// A label that cleans to nothing shows nothing, not a separator.
	if got := FactsOf(remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv")}, Label: "✓"}).Line(); got != "srv.example" {
		t.Fatalf("line %q, want the chain alone", got)
	}
}

func TestFocusIsAFactOfTheFrame(t *testing.T) {
	s := Surface{Hops: hop.Chain{measured(hop.Host, "blade")}}
	if FactsOf(localPath, s).Focus {
		t.Fatal("a surface without the focus has it in its frame")
	}
	s.Focus = true
	if !FactsOf(localPath, s).Focus {
		t.Fatal("a surface with the focus lacks it in its frame")
	}
}

func TestFrameOffHoldsOnlyForASurfaceFromTheSessionsOwnListenerInALocalSession(t *testing.T) {
	for name, c := range map[string]struct {
		p    Path
		hops hop.Chain
		off  bool
	}{
		"the own listener, local":       {localPath, hop.Chain{measured(hop.Host, "blade")}, true},
		"the own listener, root, local": {localPath, hop.Chain{measured(hop.Root, "blade")}, true},
		"a remote session":              {remotePath, hop.Chain{measured(hop.Host, "srv")}, false},
		"through a jump host":           {jumpPath, hop.Chain{measured(hop.Host, "b")}, false},
		"localhost through a jump host": {Path{Here: "blade", Remote: "localhost", Jump: "a"}, hop.Chain{measured(hop.Host, "a")}, false},
		"an origin's listener":          {localPath, hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "c")}, false},
		"with a claim":                  {localPath, hop.Chain{measured(hop.Host, "blade"), claimed(hop.Host, "r")}, false},
		"a container first hop":         {localPath, hop.Chain{measured(hop.Container, "c")}, false},
		"a claimed first hop":           {localPath, hop.Chain{claimed(hop.Host, "blade")}, false},
		"no hops":                       {localPath, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := FactsOf(c.p, Surface{Hops: c.hops, FrameOff: true})
			if f.Off != c.off || f.OffIgnored == c.off {
				t.Fatalf("off %v ignored %v, want off %v", f.Off, f.OffIgnored, c.off)
			}
		})
	}
	unknown := FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}, UnknownHop: true, FrameOff: true})
	if unknown.Off || !unknown.OffIgnored {
		t.Fatal("an unreadable chain switched its frame off")
	}
	// A surface that does not ask has its frame on, and nothing to log.
	if f := FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}}); f.Off || f.OffIgnored {
		t.Fatalf("off %v ignored %v, want neither", f.Off, f.OffIgnored)
	}
}

func TestTheSpokenTextNamesEveryTrustFactInWords(t *testing.T) {
	for name, c := range map[string]struct {
		p    Path
		s    Surface
		want string
	}{
		"a claim":                 {remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv"), claimed(hop.Host, "prod")}}, "remote: srv.example › prod (claim)"},
		"a measured root hop":     {localPath, Surface{Hops: hop.Chain{measured(hop.Root, "blade")}}, "root: blade (root)"},
		"a container and a label": {localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade"), measured(hop.Container, "c")}, Label: "herdr"}, "container: blade › c (container) · herdr"},
		"a claimed root":          {localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade"), claimed(hop.Root, "r")}}, "local: blade › r (root) (claim)"},
		"an unknown hop":          {localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}, UnknownHop: true}, "root: blade › unknown hop"},
		"an unreadable surface":   {localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}, Unreadable: true}, "local: blade. This surface needs a newer moseygui"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FactsOf(c.p, c.s).Spoken(); got != c.want {
				t.Fatalf("spoken %q, want %q", got, c.want)
			}
		})
	}
	// A claim and a measured hop have the same Line: only the colour,
	// the dimming and Spoken tell them apart.
	a := FactsOf(remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv"), claimed(hop.Host, "prod")}})
	b := FactsOf(remotePath, Surface{Hops: hop.Chain{measured(hop.Host, "srv"), measured(hop.Host, "prod")}})
	if a.Line() != b.Line() || a.Spoken() == b.Spoken() {
		t.Fatalf("line %q and %q, spoken %q and %q", a.Line(), b.Line(), a.Spoken(), b.Spoken())
	}
}

func TestAnUnreadableSurfaceIsAFactOfTheFrame(t *testing.T) {
	if !FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}, Unreadable: true}).Unreadable {
		t.Fatal("an unreadable surface's frame does not say so")
	}
	if FactsOf(localPath, Surface{Hops: hop.Chain{measured(hop.Host, "blade")}}).Unreadable {
		t.Fatal("a readable surface's frame says it is unreadable")
	}
}
