package client

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

var quiet = slog.New(slog.DiscardHandler)

func offersUI(p SurfacePainter) bool {
	return slices.Contains((&Session{Surfaces: p}).offer(false).Channels, handshake.ChannelUI)
}

// MoseyForwardUI says whether the hello offers ui (ui.md §3.4): only
// allow does, and refuse, the default, does not.
func TestOnlyAllowOffersTheUIChannel(t *testing.T) {
	p := &fakeSurfaces{}
	for v, want := range map[string]bool{
		sshconfig.ForwardUIAllow: true, sshconfig.ForwardUIRefuse: false, "": false,
	} {
		if got := offersUI(surfacesFor(p, sshconfig.Resolved{ForwardUI: v}, "blade", quiet)); got != want {
			t.Errorf("MoseyForwardUI %q offers ui: %v, want %v", v, got, want)
		}
	}
	if surfacesFor(nil, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAllow}, "blade", quiet) != nil {
		t.Error("the terminal client offers ui")
	}
}

// With allow, the painter is the frontend's own: every state shows.
func TestAllowPaintsEveryState(t *testing.T) {
	p := &fakeSurfaces{}
	if surfacesFor(p, sshconfig.Resolved{ForwardUI: sshconfig.ForwardUIAllow}, "blade", quiet) != SurfacePainter(p) {
		t.Error("allow does not paint with the frontend's painter")
	}
}
