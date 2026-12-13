package client

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/hostlist"
	"github.com/danielbodart/mosey/internal/userenv"
)

func TestAConnectedHostGoesIntoTheHostsFileWithNoUserOrPort(t *testing.T) {
	state := t.TempDir()
	for _, d := range []string{"dan@box", "ssh://web:2222", "box"} {
		recordHost(Options{SSH: bootstrap.SSH{Destination: d}, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
	}
	got, err := hostlist.Load(state)
	if err != nil || !slices.Equal(got, []string{"box", "web"}) {
		t.Fatalf("the hosts file holds %q, %v; want [box web]", got, err)
	}
}

func TestAHostThroughAJumpHostIsNotAddedToTheHostsFile(t *testing.T) {
	state := t.TempDir()
	ssh := bootstrap.SSH{Destination: "box", Options: bootstrap.SSHOptions{Args: []string{"-J", "gw"}, Jump: true}}
	recordHost(Options{SSH: ssh, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
	if got, err := hostlist.Load(state); err != nil || got != nil {
		t.Fatalf("the hosts file holds %q, %v; want nothing", got, err)
	}
}

func TestMoseyLocalhostIsNotAddedToTheHostsFile(t *testing.T) {
	state := t.TempDir()
	recordHost(Options{SSH: bootstrap.SSH{Destination: "localhost"}, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
	if got, err := hostlist.Load(state); err != nil || got != nil {
		t.Fatalf("the hosts file holds %q, %v; want nothing", got, err)
	}
}
