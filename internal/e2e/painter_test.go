//go:build linux

package e2e

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// A GUI client draws with its own Painter (spike S8). The session then
// gives the painter every screen, and writes no byte to the terminal,
// which still brings the keys and the size.
func TestAGivenPainterDrawsTheSessionAndTheTerminalGetsNoBytes(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	synctest.Test(t, func(t *testing.T) {
		n := newSimNet(t, netsim.LAN())
		ctx, cancel := context.WithCancel(context.Background())
		sh := newShell()
		user := newUser()
		p := &gridPainter{}
		served := n.serve(t, ctx, sh)
		done := n.connectWith(ctx, user, func(c *client.Session) { c.Painter = p })
		defer func() {
			cancel()
			close(user.keys)
			sh.Close()
			<-served
			<-done
		}()

		waitFor(t, "prompt", func() bool { return strings.Contains(p.text(), "$") })
		user.keys <- []byte("echo painted\r")
		waitFor(t, "answer", func() bool { return strings.Contains(p.text(), "PAINTED") })
		p.mu.Lock()
		entered := p.entered
		p.mu.Unlock()
		if entered != 1 {
			t.Errorf("Enter was called %d times before the first screens; want 1", entered)
		}
		if b := user.bytes(); len(b) != 0 {
			t.Errorf("the terminal got %d bytes; with a Painter it gets none: %q", len(b), b)
		}
	})
}

// gridPainter is a Painter that keeps the newest screen.
type gridPainter struct {
	mu      sync.Mutex
	g       *screen.Grid
	entered int
}

func (p *gridPainter) Render(g *screen.Grid) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.g = g.Clone()
	return nil
}

func (p *gridPainter) Invalidate()     {}
func (p *gridPainter) Resize(int, int) {}
func (p *gridPainter) Leave() error    { return nil }
func (p *gridPainter) Enter() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.entered++
	return nil
}

// drewHost says whether a screen with a HOST is drawn: the client's
// first screen (screen.md §5.8).
func (p *gridPainter) drewHost() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.g != nil && p.g.Host != ""
}

// text is the newest screen's text, one line per row.
func (p *gridPainter) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.g == nil {
		return ""
	}
	var b strings.Builder
	cols, rows := p.g.Size()
	for y := range rows {
		for x := range cols {
			b.WriteString(p.g.Cell(x, y).Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
