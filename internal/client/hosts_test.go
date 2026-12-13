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

func TestAHostWhoseCommandLineChangesWhereItLeadsIsNotAddedToTheHostsFile(t *testing.T) {
	for _, o := range []bootstrap.SSHOptions{
		{Args: []string{"-J", "gw"}, Jump: true},
		{Args: []string{"-o", "ProxyJump=gw"}, Jump: true},
		{Args: []string{"-o", "ProxyCommand=ssh gw -W %h:%p"}},
		{Args: []string{"-o", "HostName=10.0.0.5"}},
		{Args: []string{"-p", "22", "-F", "work.cfg"}},
	} {
		state := t.TempDir()
		recordHost(Options{SSH: bootstrap.SSH{Destination: "box", Options: o}, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
		if got, err := hostlist.Load(state); err != nil || got != nil {
			t.Errorf("with %q the hosts file holds %q, %v; want nothing", o.Args, got, err)
		}
	}
}

func TestAHostWithOnlyAUserPortOrKeyOptionIsAddedToTheHostsFile(t *testing.T) {
	state := t.TempDir()
	o := bootstrap.SSHOptions{Args: []string{"-l", "dan", "-p", "2222", "-i", "key"}}
	recordHost(Options{SSH: bootstrap.SSH{Destination: "box", Options: o}, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
	if got, err := hostlist.Load(state); err != nil || !slices.Equal(got, []string{"box"}) {
		t.Fatalf("the hosts file holds %q, %v; want [box]", got, err)
	}
}

func TestMoseyLocalhostIsNotAddedToTheHostsFile(t *testing.T) {
	state := t.TempDir()
	recordHost(Options{SSH: bootstrap.SSH{Destination: "localhost"}, Dirs: userenv.Dirs{State: state}, Log: slog.New(slog.DiscardHandler)})
	if got, err := hostlist.Load(state); err != nil || got != nil {
		t.Fatalf("the hosts file holds %q, %v; want nothing", got, err)
	}
}
