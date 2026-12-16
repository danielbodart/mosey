package client

import (
	"log/slog"
	"runtime"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// askingSurfaces is a painter that asks the user (UIAsker): each
// question goes on asked, and the test answers it on answer.
type askingSurfaces struct {
	fakeSurfaces
	asked  chan [2]string
	answer chan bool
	shown  chan struct{}
}

func newAskingSurfaces() *askingSurfaces {
	return &askingSurfaces{asked: make(chan [2]string, 4), answer: make(chan bool), shown: make(chan struct{}, 8)}
}

func (p *askingSurfaces) Surfaces(s *a2ui.Surfaces) {
	p.fakeSurfaces.Surfaces(s)
	p.shown <- struct{}{}
}

func (p *askingSurfaces) AskUI(host, origin string) bool {
	p.asked <- [2]string{host, origin}
	return <-p.answer
}

// stateWith is a UI state with one surface from hops.
func stateWith(t *testing.T, hops hop.Chain) *a2ui.Surfaces {
	t.Helper()
	s := listOf(t, "s1")
	for x := range s.All() {
		x.Hops = hops
	}
	return s
}

var quiet = slog.New(slog.DiscardHandler)

func offersUI(p SurfacePainter) bool {
	return slices.Contains((&Session{Surfaces: p}).offer(false).Channels, handshake.ChannelUI)
}

// MoseyForwardUI says whether the hello offers ui (ui.md §3.4): only
// allow and ask do, and refuse, the default, does not.
func TestOnlyAllowAndAskOfferTheUIChannel(t *testing.T) {
	p := newAskingSurfaces()
	for v, want := range map[string]bool{
		sshconfig.ForwardUIAllow: true, sshconfig.ForwardUIAsk: true,
		sshconfig.ForwardUIRefuse: false, "": false,
	} {
		if got := offersUI(surfacesFor(p, sshconfig.Resolved{ForwardUI: v}, "blade", quiet)); got != want {
			t.Errorf("MoseyForwardUI %q offers ui: %v, want %v", v, got, want)
		}
	}
	// A painter that cannot ask offers no ui for ask: nobody can allow.
	if offersUI(surfacesFor(&fakeSurfaces{}, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAsk}, "blade", quiet)) {
		t.Error("a painter with no question offers ui for ask")
	}
	if surfacesFor(nil, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAllow}, "blade", quiet) != nil {
		t.Error("the terminal client offers ui")
	}
}

func TestWithAskNoSurfaceShowsBeforeTheAnswer(t *testing.T) {
	p := newAskingSurfaces()
	g := surfacesFor(p, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAsk}, "blade", quiet)
	g.Surfaces(a2ui.NewSurfaces()) // no surface yet: no question
	first := stateWith(t, hop.Chain{{Role: hop.Host, Name: "blade.lan"}})
	g.Surfaces(first)
	if q := <-p.asked; q != [2]string{"blade", ""} {
		t.Fatalf("asked %q", q)
	}
	second := stateWith(t, hop.Chain{{Role: hop.Host, Name: "blade.lan"}})
	g.Surfaces(second) // while the question shows: still nothing, and no second question
	if n := len(p.got()); n != 0 {
		t.Fatalf("%d states shown before the answer", n)
	}
	p.answer <- true
	// After Allow, the newest state shows, and every later one.
	<-p.shown
	if got := p.got(); got[0] != second {
		t.Fatal("Allow showed an old state")
	}
	g.Surfaces(first)
	if got := p.got(); len(got) != 2 || got[1] != first {
		t.Fatalf("after Allow %d states", len(got))
	}
	select {
	case q := <-p.asked:
		t.Fatalf("asked again: %q", q)
	default:
	}
}

func TestRefuseDropsTheConnectionsSurfaces(t *testing.T) {
	p := newAskingSurfaces()
	g := surfacesFor(p, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAsk}, "blade", quiet).(*uiGrant)
	g.Surfaces(stateWith(t, hop.Chain{{Role: hop.Host, Name: "blade.lan"}}))
	<-p.asked
	p.answer <- false
	waitState(t, g, grantRefused)
	g.Surfaces(stateWith(t, hop.Chain{{Role: hop.Host, Name: "blade.lan"}}))
	if n := len(p.got()); n != 0 {
		t.Fatalf("%d states shown after Refuse", n)
	}
	select {
	case q := <-p.asked:
		t.Fatalf("asked again after Refuse: %q", q)
	default:
	}
}

// With ask, the question names the origin when the first surface comes
// from one (step 26 (6)): "work on blade wants to show a window".
func TestTheQuestionNamesTheOriginOfTheFirstSurface(t *testing.T) {
	p := newAskingSurfaces()
	g := surfacesFor(p, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAsk}, "blade", quiet)
	g.Surfaces(stateWith(t, hop.Chain{{Role: hop.Host, Name: "blade.lan"}, {Role: hop.Container, Name: "work"}}))
	if q := <-p.asked; q != [2]string{"blade", "work"} {
		t.Fatalf("asked %q", q)
	}
	p.answer <- false
	// A claim is not measured, so it names no origin.
	if o := originOf(hop.Chain{{Role: hop.Host, Name: "h"}, {Role: hop.Container, Name: "c", Claim: true}}); o != "" {
		t.Errorf("a claimed container is the origin %q", o)
	}
}

// waitState waits until the grant's goroutine has taken the answer: it
// does so under the lock right after AskUI returns, so the wait yields
// and never sleeps.
func waitState(t *testing.T, g *uiGrant, want int) {
	t.Helper()
	for {
		g.mu.Lock()
		s := g.state
		g.mu.Unlock()
		if s == want {
			return
		}
		runtime.Gosched()
	}
}
