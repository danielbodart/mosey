package gioui

// This file is the spike's harness, not the renderer: a fake terminal and
// the scenes the shots draw. render.go alone is counted.

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/docs"
)

// Scene is one picture: a layout document, the panels, a size in dp.
type Scene struct {
	Name   string
	Layout string
	Panels []string
	W, H   int
}

// Scenes are the shots of FINDINGS §6.
var Scenes = []Scene{
	{"desktop", "desktop", []string{"tasks"}, 1000, 560},
	{"desktop-tabs", "desktop-tabs", nil, 1000, 560},
	{"phone", "phone", []string{"tasks"}, 400, 820},
}

var termText = map[string][]string{
	"s1": {"dan@dan-desktop:~/mosey$ mise run check", "ok   internal/ssp      4.112s", "ok   internal/screen   2.907s", "ok   internal/channel  1.204s", "dan@dan-desktop:~/mosey$ █"},
	"s2": {"dan@dan-mac:~$ uptime", " 10:14  up 3 days,  2 users", "dan@dan-mac:~$ █"},
	"s3": {"  PID USER   %CPU COMMAND", "  812 dan     4.0 mosey-server", "  901 dan     1.2 claude"},
}

// NewHost builds a Host for s, with a fake terminal.
func NewHost(s Scene) (*Host, error) {
	all := append([]string{s.Layout}, s.Panels...)
	st, err := docs.Surfaces(all...)
	if err != nil {
		return nil, err
	}
	lay := st.S["layout"]
	delete(st.S, "layout")
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	h := &Host{Th: th, Layout: lay, Panels: st}
	h.Terminal = func(gtx layout.Context, session string) layout.Dimensions {
		size := gtx.Constraints.Max
		paint.FillShape(gtx.Ops, color.NRGBA{0x10, 0x10, 0x12, 0xff}, clip.Rect{Max: size}.Op())
		lines := termText[session]
		l := material.Body2(th, strings.Join(lines, "\n"))
		l.Font = font.Font{Typeface: "Go Mono"}
		l.Color = color.NRGBA{0xc8, 0xc8, 0xc8, 0xff}
		gtx.Constraints.Min = image.Point{}
		layout.UniformInset(unit.Dp(8)).Layout(gtx, l.Layout)
		return layout.Dimensions{Size: size}
	}
	return h, nil
}

// Actions collects what presses send, for tests.
type Actions struct{ Got []a2ui.Message }

func (a *Actions) Add(m a2ui.Message) { a.Got = append(a.Got, m) }
