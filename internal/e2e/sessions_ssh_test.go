//go:build linux

package e2e

import (
	"context"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strings"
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
// HOME is a throwaway one with no agent, and -F gives it the sshd's
// config, so it reads no /etc/ssh (ssh.md §9): a runner's own system
// config can hold a directive that mosey's SSH refuses.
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
		done <- app.Sessions(ctx, environ, h, app.Options{Version: "0-e2e-sessions"}, []string{"-F", s.config}, s.host, p, os.Stderr, nil, nil, slog.New(slog.DiscardHandler))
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

// group is the group of the newest sessions list, or "" before one comes.
func (p *listPainter) shown() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.group
}

// A sessions list of a host with no mosey copies it there as `mosey
// host` does, and then shows the list (bootstrap.md §4.7, ui.md §7.1)
// [D: Dan, 2026-12-14]: the probe finds none on the far PATH, the
// question is put, a yes copies the client's mosey to ~/.local/bin, and
// the list comes from the copy. The far HOME is the throwaway sshd's,
// and the client's HOME a throwaway one with no agent.
func TestASessionsListCopiesMoseyToAHostWithoutIt(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	s := startSSHDWith(t, sshdOptions{path: tools(t)})
	noMoseyOnFarPath(t, s)
	mosey := buildMosey(t, "0-e2e-sessions-upload")
	t.Cleanup(func() { killExe(s.installed()) })

	home := t.TempDir()
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	environ := []string{"HOME=" + home, "USER=" + me.Username, "SSH_AUTH_SOCK=" + filepath.Join(home, "no-agent.sock"), "XDG_RUNTIME_DIR=" + runtimeDir(t)}
	h := userenv.Host{Name: "e2e-gui", Dir: home, UID: os.Getuid(), User: me.Username}

	var mu sync.Mutex
	var asked []string
	ask := func(question string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, question)
		return "y", nil
	}
	p := &listPainter{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app.Sessions(ctx, environ, h, app.Options{Version: "0-e2e-sessions-upload", Server: mosey},
			[]string{"-F", s.config}, s.host, p, os.Stderr, ask, nil, slog.New(slog.DiscardHandler))
	}()
	waitFor(t, "the sessions list from the copy", func() bool {
		select {
		case err := <-done:
			t.Fatalf("the sessions connection ended: %v", err)
		default:
		}
		return p.shown() == "sessions"
	})
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || !strings.Contains(asked[0], "has no mosey this one can use. Copy this one (linux/") {
		t.Errorf("asked %q", asked)
	}
	if !sameFile(t, s.installed(), mosey) {
		t.Error("~/.local/bin/mosey is not the client's own file")
	}
}
