package main

import (
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/gui/driver"
)

// The accessibility bridge's feed (docs/spec/accessibility.md): at the
// end of a frame, each window gives the bridge its tree, the driver's
// (driver.go), so the roles, names, states and extents are found once,
// for both [D: Dan, 2026-12-27, option a]. Only while a bridge is on
// does a frame build the tree.

// a11ySink is the bridge's side: cmd/moseygui/internal/atspibus's
// Controller, on Linux.
type a11ySink interface {
	On() bool
	SetWindow(w driver.Window)
	RemoveWindow(name string)
}

// a11yEvery bounds how often one window gives its tree [D: Claude,
// 2026-12-27]: a terminal that prints draws up to a frame a refresh, and
// a screen reader needs no more than a change each tenth of a second. A
// frame inside the bound asks for one more frame at the bound's end, so
// the last change always goes.
const a11yEvery = 100 * time.Millisecond

// a11yFeed gives a sink each window's tree.
type a11yFeed struct {
	mu   sync.Mutex
	sink a11ySink
	// last is when each window gave its tree, and armed says that a
	// frame is asked for at the bound's end.
	last  map[string]time.Time
	armed map[string]bool
}

func (a *a11yFeed) set(s a11ySink) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sink = s
	a.last, a.armed = map[string]time.Time{}, map[string]bool{}
}

// frame gives the sink the window's tree, which build makes, unless the
// window gave one less than a11yEvery ago: then invalidate asks for a
// frame at the bound's end. Only the window's event loop calls it.
func (a *a11yFeed) frame(name string, build func() driver.Window, invalidate func()) {
	a.mu.Lock()
	sink := a.sink
	if sink == nil || !sink.On() {
		a.mu.Unlock()
		return
	}
	now := time.Now()
	if wait := a.last[name].Add(a11yEvery).Sub(now); wait > 0 {
		if !a.armed[name] {
			a.armed[name] = true
			time.AfterFunc(wait, func() {
				a.mu.Lock()
				a.armed[name] = false
				a.mu.Unlock()
				invalidate()
			})
		}
		a.mu.Unlock()
		return
	}
	a.last[name] = now
	a.mu.Unlock()
	sink.SetWindow(build())
}

// closed says that the window closed.
func (a *a11yFeed) closed(name string) {
	a.mu.Lock()
	sink := a.sink
	delete(a.last, name)
	a.mu.Unlock()
	if sink != nil {
		sink.RemoveWindow(name)
	}
}

// a11yRedraw asks each window for a frame, so that a bridge that starts
// gets each window's tree.
func (w *window) a11yRedraw() {
	w.mu.Lock()
	wins := make([]*surfaceWin, 0, len(w.ui.wins))
	for _, sw := range w.ui.wins {
		wins = append(wins, sw)
	}
	w.mu.Unlock()
	w.invalidateAll(wins)
}
