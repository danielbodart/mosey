package client

import (
	"log/slog"
	"sync"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// UIAsker is a SurfacePainter that asks the user whether a host may show
// windows, for MoseyForwardUI ask (ui.md §3.4, ssh.md §3.11): moseygui,
// with a local question of its own when galley is not there [D: Dan,
// 2026-12-16, step 26 (3), (4)]. host is the destination as the user
// typed it, and origin the name of the container that the first surface
// comes from, or "" for the host itself (ui.md §14). The answer is for
// this connection only: true is Allow. There is no "always":
// MoseyForwardUI allow in ssh_config is the lasting grant.
type UIAsker interface {
	SurfacePainter
	AskUI(host, origin string) bool
}

// surfacesFor is the painter that the session offers ui with, from the
// host's MoseyForwardUI (ui.md §3.4) [D: Dan, 2026-12-16, step 26 (3)]:
// paint itself for allow, paint behind a grant that asks first for ask,
// and nil, so no ui in the hello, for refuse, the default. A painter
// that cannot ask gives nil for ask too: nobody can say Allow.
func surfacesFor(paint SurfacePainter, cfg sshconfig.Resolved, host string, log *slog.Logger) SurfacePainter {
	if paint == nil {
		return nil
	}
	switch cfg.ForwardUI {
	case sshconfig.ForwardUIAllow:
		return paint
	case sshconfig.ForwardUIAsk:
		if a, ok := paint.(UIAsker); ok {
			return &uiGrant{paint: a, host: host, log: log}
		}
		log.Info("no ui offered: MoseyForwardUI is ask, and the frontend cannot ask")
		return nil
	}
	log.Info("no ui offered: MoseyForwardUI is refuse", "host", host)
	return nil
}

// The states of a grant.
const (
	grantUndecided = iota
	grantAsking
	grantAllowed
	grantRefused
)

// uiGrant is MoseyForwardUI ask for one connection (ui.md §3.4): the
// painter draws no surface of the connection until the user answers the
// question, which comes when the host first tries to show one [D: Dan,
// 2026-12-16, step 26 (3)]. After Allow, the newest UI state shows, and
// every later one. After Refuse, none does: the connection's surfaces
// are dropped. The answer holds for the session's whole life, R3's new
// links too, because they are one connection to the user [D: Claude,
// 2026-12-16]. A host's grant covers its origins (step 26 (6)), so the
// question comes once, with the origin of the first surface.
type uiGrant struct {
	paint UIAsker
	host  string
	log   *slog.Logger

	mu     sync.Mutex
	state  int
	latest *a2ui.Surfaces
}

// Surfaces takes the newest UI state (SurfacePainter). It never waits
// for the user: the question runs in a goroutine of its own, so the
// client's UI pump goes on.
func (g *uiGrant) Surfaces(s *a2ui.Surfaces) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.latest = s
	switch g.state {
	case grantAllowed:
		g.paint.Surfaces(s)
	case grantUndecided:
		first := firstSurface(s)
		if first == nil {
			return
		}
		g.state = grantAsking
		origin := originOf(first.Hops)
		g.log.Info("asking whether the host may show windows", "host", g.host, "origin", origin)
		go g.ask(origin)
	}
}

// ask puts the question and acts on its answer.
func (g *uiGrant) ask(origin string) {
	allowed := g.paint.AskUI(g.host, origin)
	g.mu.Lock()
	defer g.mu.Unlock()
	if !allowed {
		g.state = grantRefused
		g.log.Info("the host may not show windows on this connection", "host", g.host)
		return
	}
	g.state = grantAllowed
	g.log.Info("the host may show windows on this connection", "host", g.host)
	g.paint.Surfaces(g.latest)
}

// Actions is the painter's presses: before Allow it draws nothing of
// this connection, so none come from it.
func (g *uiGrant) Actions() <-chan a2ui.ActionEvent { return g.paint.Actions() }

// firstSurface is the surface of s with the lowest seq, the first that
// the host created, or nil when s has none.
func firstSurface(s *a2ui.Surfaces) *a2ui.Surface {
	if s == nil {
		return nil
	}
	for x := range s.All() {
		return x
	}
	return nil
}

// originOf is the name of the origin in the hop chain c: its first
// measured container hop (ui.md §14.3), or "" for a surface of the host
// itself. A claim is not measured, so it names no origin.
func originOf(c hop.Chain) string {
	for _, h := range c {
		if h.Claim {
			break
		}
		if h.Role == hop.Container {
			return h.Name
		}
	}
	return ""
}
