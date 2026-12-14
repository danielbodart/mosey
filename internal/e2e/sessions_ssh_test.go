//go:build linux

package e2e

import (
	"context"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"sync"
	"testing"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// listPainter is a client.SurfacePainter that keeps the names in the
// newest sessions list it was given.
type listPainter struct {
	mu    sync.Mutex
	group string
	names []string
}

func (p *listPainter) Surfaces(s *a2ui.Surfaces) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for x := range s.All() {
		p.group = x.Group
		p.names = nil
		path, _ := a2ui.ParsePointer("/sessions")
		rows, _ := a2ui.Lookup(x.Data, path)
		for _, r := range rows.A {
			name, _ := a2ui.Lookup(r, a2ui.Pointer{"name"})
			p.names = append(p.names, name.S)
		}
		return
	}
}

func (p *listPainter) Actions() <-chan a2ui.ActionEvent { return nil }

func (p *listPainter) shows(group, name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.group != group {
		return false
	}
	for _, n := range p.names {
		if n == name {
			return true
		}
	}
	return false
}

// A click on a host of the hosts list opens its sessions list (ui.md
// §3.7, §7.1): through a real sshd, the client bootstraps the host's
// mosey with !attach=sessions, and the list of group sessions comes on
// the UI channel with a row for a session that runs there. The far
// HOME, PATH and runtime directory are the throwaway sshd's; the client's
// HOME is a throwaway one, whose ssh_config is the sshd's, and it has no
// agent.
func TestASessionsListComesThroughSSHWithTheHostsSessions(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	bin := t.TempDir()
	s := startSSHDWith(t, sshdOptions{path: bin + ":" + tools(t)})
	noMoseyOnFarPath(t, s)
	mosey := buildMosey(t, "0-e2e-sessions")
	onPath := filepath.Join(farPathDir(t, s, bin), "mosey")
	t.Cleanup(func() { killExe(onPath) })
	data, err := os.ReadFile(mosey)
	if err != nil {
		t.Fatal(err)
	}
	replaceWith(t, onPath, data)

	// A session runs on the host, so the list has a row.
	c := startArgs(t, "the client", mosey, []string{"-s", "listed", "--", "-F", s.config, s.host}, "XDG_RUNTIME_DIR="+runtimeDir(t))
	c.typeLine("echo up-$((40+2))")
	c.shows("up-42")

	home := t.TempDir()
	cfg, err := os.ReadFile(s.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	environ := []string{"HOME=" + home, "USER=" + me.Username, "SSH_AUTH_SOCK=" + filepath.Join(home, "no-agent.sock"), "XDG_RUNTIME_DIR=" + runtimeDir(t)}
	h := userenv.Host{Name: "e2e-gui", Dir: home, UID: os.Getuid(), User: me.Username}

	p := &listPainter{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app.Sessions(ctx, environ, h, app.Options{Version: "0-e2e-sessions"}, s.host, p, os.Stderr, slog.New(slog.DiscardHandler))
	}()
	waitFor(t, "the sessions list with the running session", func() bool {
		select {
		case err := <-done:
			t.Fatalf("the sessions connection ended: %v", err)
		default:
		}
		return p.shows("sessions", "listed")
	})
	cancel()
	<-done
	c.typeLine("exit")
	if st := c.exits(); st != 0 {
		t.Errorf("the session's client exited %d", st)
	}
}
