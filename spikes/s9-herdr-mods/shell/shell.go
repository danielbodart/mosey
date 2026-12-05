// Package shell is S9's stand-in for herdr's window: a fixed layout with
// the agents mod in the sidebar and the tabs mod over a terminal area,
// shaped as herdr's main layout places its sidebar and tab bar. herdr
// builds this from layouts/main.json; the spike does not interpret
// layouts, it only hosts two mods.
package shell

import (
	"fmt"
	"time"

	"gioui.org/op"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/host"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/ui"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/world"
)

// Shell is the window's content.
type Shell struct {
	H      *host.Host
	W      *world.World
	P      *ui.Painter
	Tabs   *host.Instance
	Agents *host.Instance
	// Body draws the terminal area, if set; else it is left blank.
	Body func() *ui.Node

	Root *ui.Node
	// HoverID is the id of the element under the pointer: nodes are new
	// on every render, ids are not.
	HoverID string
	Hover   *ui.Node
	Errs    []error
	Stats   Stats
}

// Stats are the costs of the last frame.
type Stats struct {
	Render, Layout time.Duration
	Nodes          int
}

// New loads both mods.
func New(w *world.World, defaults string, scale float32) (*Shell, error) {
	h := host.New(w, defaults)
	tabs, err := h.Open("tabs", nil)
	if err != nil {
		return nil, fmt.Errorf("opening the tabs mod: %w", err)
	}
	agents, err := h.Open("agents", nil)
	if err != nil {
		return nil, fmt.Errorf("opening the agents mod: %w", err)
	}
	return &Shell{H: h, W: w, P: ui.NewPainter(defaults, scale), Tabs: tabs, Agents: agents}, nil
}

func theme(w *world.World, k string) *ui.Style {
	t := w.Snapshot("theme").(map[string]string)
	s := ui.DefaultStyle()
	c, _ := host.ParseColor(t[k])
	s.Bg = &c
	return &s
}

// Base is the text style the window gives the mods.
func (s *Shell) Base() ui.TextStyle {
	t := s.W.Snapshot("theme").(map[string]string)
	c, _ := host.ParseColor(t["foreground"])
	return ui.TextStyle{Color: c, Size: 14, Weight: 400}
}

// Frame renders both mods and lays the window out at w x h dp. A mod
// that asks to be drawn again from on_size_change (tabs does, to keep the
// active tab in view) gets a second pass, as GPUI would on the next frame.
func (s *Shell) Frame(w, h float32) {
	for pass := 0; pass < 3; pass++ {
		t0 := time.Now()
		s.Errs = nil
		tabs, err := s.H.Render(s.Tabs)
		if err != nil {
			s.Errs = append(s.Errs, err)
			tabs = &ui.Node{Kind: ui.Text, Text: err.Error(), S: ui.DefaultStyle()}
		}
		agents, err := s.H.Render(s.Agents)
		if err != nil {
			s.Errs = append(s.Errs, err)
			agents = &ui.Node{Kind: ui.Text, Text: err.Error(), S: ui.DefaultStyle()}
		}
		t1 := time.Now()
		body := &ui.Node{S: *theme(s.W, "background")}
		body.S.Grow, body.S.Basis = 1, ui.PctLen(0)
		body.S.Radius = [4]float32{11, 11, 11, 11}
		body.S.Margin = [4]float32{0, 8, 8, 0}
		if s.Body != nil {
			body.Kids = []*ui.Node{s.Body()}
		}
		tabBlock := &ui.Node{S: ui.DefaultStyle(), Kids: []*ui.Node{tabs}}
		tabBlock.S.H = ui.PxLen(46)
		tabBlock.S.Shrink = 0
		work := &ui.Node{S: ui.DefaultStyle(), Kids: []*ui.Node{tabBlock, body}}
		work.S.Flex, work.S.Column, work.S.Grow, work.S.Basis = true, true, 1, ui.PctLen(0)
		side := &ui.Node{S: ui.DefaultStyle(), Kids: []*ui.Node{agents}}
		side.S.W, side.S.Shrink = ui.PxLen(268), 0
		root := &ui.Node{S: *theme(s.W, "chrome"), Kids: []*ui.Node{side, work}}
		root.S.Flex = true
		s.Hover = nil
		if s.HoverID != "" {
			s.Hover = root.Find(s.HoverID)
		}
		ui.Layout(root, w, h, s.Base(), s.P, s.Hover)
		s.Root = root
		s.Stats = Stats{Render: t1.Sub(t0), Layout: time.Since(t1)}
		root.Walk(func(*ui.Node) { s.Stats.Nodes++ })
		s.H.AfterLayout()
		if !s.H.Dirty() {
			return
		}
	}
}

// Paint draws the last frame.
func (s *Shell) Paint(ops *op.Ops) {
	s.P.Now = time.Now()
	s.P.Hover = s.Hover
	s.P.Paint(ops, s.Root, s.Base())
}
