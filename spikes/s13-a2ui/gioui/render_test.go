package gioui

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
)

// frame lays a scene out once, with the router's events.
func frame(h *Host, r *input.Router, s Scene) {
	ops := new(op.Ops)
	gtx := layout.Context{Ops: ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(s.W, s.H)), Source: r.Source()}
	h.Frame(gtx)
	r.Frame(ops)
}

func press(r *input.Router, x, y float32) {
	p := f32.Pt(x, y)
	r.Queue(pointer.Event{Kind: pointer.Move, Position: p, Source: pointer.Mouse},
		pointer.Event{Kind: pointer.Press, Position: p, Buttons: pointer.ButtonPrimary, Source: pointer.Mouse},
		pointer.Event{Kind: pointer.Release, Position: p, Source: pointer.Mouse})
}

func TestEverySceneDraws(t *testing.T) {
	for _, s := range Scenes {
		h, err := NewHost(s)
		if err != nil {
			t.Fatal(err)
		}
		frame(h, new(input.Router), s)
	}
}

// The panel sits at the right of the desktop scene, 320 dp wide; its
// Approve button is near the panel's bottom. Pressing anywhere along that
// column finds it.
func TestPressingApproveSendsTheActionWithItsContext(t *testing.T) {
	s := Scenes[0]
	h, err := NewHost(s)
	if err != nil {
		t.Fatal(err)
	}
	var acts Actions
	h.Action = acts.Add
	r := new(input.Router)
	frame(h, r, s)
	for y := float32(150); y < 400 && len(acts.Got) == 0; y += 4 {
		press(r, float32(s.W-300), y)
		frame(h, r, s)
	}
	if len(acts.Got) != 1 {
		t.Fatalf("got %d actions", len(acts.Got))
	}
	want := a2ui.Message{Kind: a2ui.MAction, Surface: "agent_tasks", Name: "approve", Source: "approve",
		Context: []a2ui.Field{a2ui.F("plan", a2ui.StrV("p7"))}}
	if !a2ui.MsgEqual(acts.Got[0], want) {
		t.Fatalf("got %+v", acts.Got[0])
	}
}

// A press on the second tab writes its key to /active in the layout's own
// data model, and the terminal slot follows it.
func TestPressingATabSelectsItsSession(t *testing.T) {
	s := Scenes[1]
	h, err := NewHost(s)
	if err != nil {
		t.Fatal(err)
	}
	r := new(input.Router)
	frame(h, r, s)
	for x := float32(100); x < 600; x += 10 {
		press(r, x, 10)
		frame(h, r, s)
		if v, _ := h.Layout.Data.Get("active"); v.S == "s2" {
			return
		}
	}
	t.Fatal("no press selected s2")
}
