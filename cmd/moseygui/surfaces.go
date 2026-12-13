package main

import (
	"fmt"
	"image/color"
	"log"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/frame"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The window draws the local layout and the surfaces of the session's UI
// state in it (docs/spec/ui.md §7, §11, §13). This file is the window's
// side: the client.SurfacePainter, the layout, where each surface goes
// and the key log of it. render.go draws.
//
// In separate mode each surface of a group with no place gets a window
// of its own; those windows are step 23 (d). Until then such a surface
// does not show, and the key log says so once.

var (
	_ app.SurfaceFrontend   = (*window)(nil)
	_ client.SurfacePainter = (*window)(nil)
)

// maxPresses is how many presses wait for the client in the window's
// channel [choice: far more than a user clicks while the server
// acknowledges]. The event loop never waits on the client, so a press
// past it is dropped and logged (pressed).
const maxPresses = 64

// uiShared is the UI's part of the window that the session's goroutine
// and the event loop share, under w.mu.
type uiShared struct {
	// lay is the local layout (ui.md §11): the file's, or the built-in
	// one for the mode.
	lay *uilayout.Layout
	// surfaces is the newest UI state that the client gave (Surfaces).
	surfaces *a2ui.Surfaces
	// base is the layer of the session that the user started: its
	// connection is the one whose UI state shows, so its path names the
	// server in every frame (ui.md §8).
	base *layer
}

// uiDraw is the UI's part of the window that only the event loop uses.
type uiDraw struct {
	// clicks and lists are each Button's and List's widget state, by
	// surface and node key. used marks those this frame drew, so the
	// state of a node that went is dropped at the end of the frame.
	clicks map[nodeKey]*widget.Clickable
	lists  map[nodeKey]*widget.List
	used   map[nodeKey]bool
	// shown is each surface that the key log said shows, with what it
	// said of its frame, so it logs each change once.
	shown map[uint64]string
	// waiting is each surface that waits for a window of its own.
	waiting map[uint64]bool
	// buttons is where the key log said each Button is, so it logs each
	// move once.
	buttons map[nodeKey]string
	// presses is the channel that Actions gives the client.
	presses chan a2ui.ActionEvent
	// trees is each shown surface's tree (tree). A surface is never
	// changed in place (client.SurfacePainter), so its tree is built once,
	// not in every frame: a surface near view.MaxNodes takes milliseconds
	// to build. builtNow marks those this frame drew; the others go at
	// the end of the frame.
	trees    map[*a2ui.Surface]*uiview.Node
	builtNow map[*a2ui.Surface]bool
}

// nodeKey is one node of one surface: the local layout is seq 0, which
// proto never gives (ui.md §4.1).
type nodeKey struct{ seq, key uint64 }

func newUIDraw() uiDraw {
	return uiDraw{
		clicks:   map[nodeKey]*widget.Clickable{},
		lists:    map[nodeKey]*widget.List{},
		used:     map[nodeKey]bool{},
		shown:    map[uint64]string{},
		waiting:  map[uint64]bool{},
		buttons:  map[nodeKey]string{},
		presses:  make(chan a2ui.ActionEvent, maxPresses),
		trees:    map[*a2ui.Surface]*uiview.Node{},
		builtNow: map[*a2ui.Surface]bool{},
	}
}

// tree is s's tree, built when s first shows. The rows past
// view.MaxNodes do not show, and the log says so once (ui.md §7.3).
func (w *window) tree(s *a2ui.Surface) *uiview.Node {
	d := &w.uiDraw
	d.builtNow[s] = true
	root, ok := d.trees[s]
	if !ok {
		var full bool
		root, full = uiview.Build(s, false)
		if !full {
			uilogf("surface id=%d cut at %d nodes", s.Seq, uiview.MaxNodes)
		}
		d.trees[s] = root
	}
	return root
}

// uilogf logs what ui.md says is logged: a refused press, a cut surface,
// an ignored frame off. With the key log on, it is a key log line, which
// the harness reads.
func uilogf(format string, args ...any) {
	if keylog {
		keylogf(format, args...)
		return
	}
	log.Printf("moseygui: "+format, args...)
}

// loadLayout is the local layout from the layout file under configDir,
// or the built-in one when there is no file (ui.md §11). A refused file
// keeps the built-in layout, and the error goes to the log; the white
// bar shows it from step 23 (f), with the watch of the file.
func loadLayout(configDir string) *uilayout.Layout {
	l, err := uilayout.Load(configDir)
	if err != nil {
		log.Printf("moseygui: %v; the built-in layout shows", err)
		l = uilayout.Builtin(uilayout.Separate)
	}
	keylogf("layout mode=%s", l.Mode)
	return l
}

// SurfacePainter is the window: it draws the surfaces, so the client
// offers the channel type ui (ui.md §9, G20 (10)).
func (w *window) SurfacePainter() client.SurfacePainter { return w }

// Surfaces takes the newest UI state (client.SurfacePainter). s is never
// changed in place, so the window keeps it.
func (w *window) Surfaces(s *a2ui.Surfaces) {
	w.mu.Lock()
	w.ui.surfaces = s
	w.mu.Unlock()
	if w.w != nil {
		w.w.Invalidate()
	}
}

// Actions is the presses (client.SurfacePainter).
func (w *window) Actions() <-chan a2ui.ActionEvent { return w.uiDraw.presses }

// uiFrame is what one frame draws the layout from, taken under w.mu once.
type uiFrame struct {
	lay       *uilayout.Layout
	placement uilayout.Placement
	path      frame.Path
}

// uiSnapshot is the layout, where each surface goes, and the client's
// path to the server, for this frame.
func (w *window) uiSnapshot() uiFrame {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := uiFrame{lay: w.ui.lay}
	if s := w.ui.surfaces; s != nil {
		f.placement = f.lay.Place(s.All())
	} else {
		f.placement = f.lay.Place(func(func(*a2ui.Surface) bool) {})
	}
	if b := w.ui.base; b != nil {
		v := b.view()
		f.path = frame.Path{Here: v.here, Remote: v.remote, Jump: v.jump.Mark}
		if v.grid != nil {
			f.path.Server = v.grid.Host
		}
	}
	return f
}

// drawLayout draws the local layout in gtx, with the terminal where its
// Terminal is (terminal), and logs what shows.
func (w *window) drawLayout(gtx layout.Context, terminal layout.Widget) {
	f := w.uiSnapshot()
	w.logSurfaces(f)
	root, _ := uiview.Build(f.lay.Surface, true)
	r := &renderer{w: w, f: &f, terminal: terminal}
	if root == nil {
		// Each checked layout has a root with the Terminal under it
		// (layout.newLayout); this is only a guard.
		terminal(gtx)
	} else {
		r.node(gtx, 0, root)
	}
	w.logSurfaceButtons(r.buttons)
	for k := range w.uiDraw.clicks {
		if !w.uiDraw.used[k] {
			delete(w.uiDraw.clicks, k)
		}
	}
	for k := range w.uiDraw.lists {
		if !w.uiDraw.used[k] {
			delete(w.uiDraw.lists, k)
		}
	}
	clear(w.uiDraw.used)
	for s := range w.uiDraw.trees {
		if !w.uiDraw.builtNow[s] {
			delete(w.uiDraw.trees, s)
		}
	}
	clear(w.uiDraw.builtNow)
}

// logSurfaces writes to the key log each surface that comes, goes or
// changes its frame, and each that waits for a window of its own. The
// harness reads these lines (scripts/gui-smoke.sh, ui.md §16).
func (w *window) logSurfaces(f uiFrame) {
	d := &w.uiDraw
	seen := map[uint64]bool{}
	for place, ss := range f.placement.Places {
		for _, s := range ss {
			seen[s.Seq] = true
			facts := factsOf(f.path, s)
			line := fmt.Sprintf("frame id=%d hops=%d claims=%d kind=%s colour=%s off=%v",
				s.Seq, len(facts.Hops), facts.Claims(), facts.Kind, hex(facts.Colour()), facts.Off)
			old, ok := d.shown[s.Seq]
			if !ok {
				keylogf("surface shown id=%d group=%s place=%s mode=%s", s.Seq, s.Group, place, f.lay.Mode)
			}
			if old != line {
				keylogf("%s", line)
				keylogf("frame id=%d spoken=%q", s.Seq, facts.Spoken())
				if facts.OffIgnored {
					uilogf("frame id=%d off ignored: not a local surface", s.Seq)
				}
				d.shown[s.Seq] = line
			}
		}
	}
	for _, s := range f.placement.Windows {
		seen[s.Seq] = true
		if !d.waiting[s.Seq] {
			d.waiting[s.Seq] = true
			keylogf("surface waits id=%d group=%s mode=%s: a window of its own comes in step 23 (d)", s.Seq, s.Group, f.lay.Mode)
		}
	}
	for seq := range d.shown {
		if !seen[seq] {
			delete(d.shown, seq)
			keylogf("surface gone id=%d", seq)
		}
	}
	for seq := range d.waiting {
		if !seen[seq] {
			delete(d.waiting, seq)
			keylogf("surface gone id=%d", seq)
		}
	}
}

// factsOf is the frame of s on the connection with path p. No surface
// has the keyboard focus before step 23 (d) gives the focus rule, so
// every frame draws dimmed (ui.md §13).
func factsOf(p frame.Path, s *a2ui.Surface) frame.Facts {
	return frame.FactsOf(p, frame.Surface{
		Hops: s.Hops, UnknownHop: s.UnknownHop, Label: s.Label,
		FrameOff: s.FrameOff, Unreadable: s.Unreadable,
	})
}

func hex(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// The look of a surface until the theme (ui.md §7.2, step 23 (g)) maps
// each component and variant to tokens: the Dracula colours of the
// terminal (G6).
var (
	uiText    = theme.Foreground
	uiDim     = color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0x8c}
	uiPanel   = theme.Selection
	uiButton  = color.NRGBA{R: 0x62, G: 0x72, B: 0xa4, A: 0xff} // Dracula's comment colour
	uiPrimary = color.NRGBA{R: 0xbd, G: 0x93, B: 0xf9, A: 0xff} // Dracula's purple
)

// The sizes of a surface's text, in the bar's font size scale.
const (
	uiBody    = unit.Sp(theme.FontSize)
	uiCaption = unit.Sp(theme.FontSize * 0.85)
	uiTitle   = unit.Sp(theme.FontSize * 1.25)
	uiPad     = unit.Dp(4)
)
