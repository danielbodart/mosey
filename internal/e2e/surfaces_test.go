//go:build linux

package e2e

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// A client with a SurfacePainter offers ui, and the server answers with
// it (ui.md §3.4, §9). Once the first screen is drawn, the painter is
// given the UI state: here the empty one, since no owner made a surface
// (§3.8).
func TestASurfacePainterIsGivenTheUIStateAfterTheFirstScreen(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		n := newSimNet(t, netsim.LAN())
		attached := &attachLog{}
		n.log = slog.New(attached)
		ctx, cancel := context.WithCancel(context.Background())
		sh := newShell()
		user := newUser()
		p := &gridPainter{}
		var surfaces *simSurfaces
		served := n.serve(t, ctx, sh)
		done := n.connectWith(ctx, user, func(c *client.Session) {
			c.Painter = p
			offerUI(c)
			surfaces = c.Surfaces.(*simSurfaces)
			surfaces.drawn = p.drewHost
		})
		defer func() {
			cancel()
			close(user.keys)
			sh.Close()
			<-served
			<-done
		}()

		waitFor(t, "prompt", func() bool { return strings.Contains(p.text(), "$") })
		waitFor(t, "the UI state", func() bool {
			surfaces.mu.Lock()
			defer surfaces.mu.Unlock()
			return surfaces.n > 0
		})
		if !attached.carriesUI() {
			t.Error("the connection does not carry ui")
		}
		surfaces.mu.Lock()
		defer surfaces.mu.Unlock()
		if !surfaces.afterScreen {
			t.Error("the painter was given the UI state before the first screen was drawn")
		}
		if got := surfaces.shown.Len(); got != 0 {
			t.Errorf("the painter shows %d surfaces, want the empty state", got)
		}
	})
}
