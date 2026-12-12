package app

import (
	"testing"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// plainFrontend draws the terminal's screens only.
type plainFrontend struct{}

func (plainFrontend) Open() (terminal.Terminal, client.Painter, error) { return nil, nil, nil }

// surfaceFrontend draws surfaces too.
type surfaceFrontend struct {
	plainFrontend
	paint client.SurfacePainter
}

func (f surfaceFrontend) SurfacePainter() client.SurfacePainter { return f.paint }

type surfaces struct{}

func (surfaces) Surfaces(*a2ui.Surfaces)          {}
func (surfaces) Actions() <-chan a2ui.ActionEvent { return nil }

// Only a frontend that draws surfaces gives the client a SurfacePainter,
// so plain mosey, whose frontend is nil, never offers ui (ui.md §9).
func TestOnlyAFrontendThatDrawsSurfacesGivesASurfacePainter(t *testing.T) {
	if p := surfacesOf(nil); p != nil {
		t.Errorf("the terminal mosey was started in gives %v, want none", p)
	}
	if p := surfacesOf(plainFrontend{}); p != nil {
		t.Errorf("a frontend with no surfaces gives %v, want none", p)
	}
	want := surfaces{}
	if p := surfacesOf(surfaceFrontend{paint: want}); p != want {
		t.Errorf("a frontend with surfaces gives %v, want its painter", p)
	}
}
