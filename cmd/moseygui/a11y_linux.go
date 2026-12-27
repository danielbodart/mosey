package main

import (
	"github.com/danielbodart/mosey/cmd/moseygui/internal/atspibus"
)

// startA11y starts the AT-SPI bridge's controller
// (docs/spec/accessibility.md §2). With AT_SPI_BUS_ADDRESS set the bridge
// is on at once; else it follows the session bus's org.a11y.Status, as Qt
// does [D: Claude, 2026-12-27]. Without a session bus, or with no
// org.a11y.Bus on it, it stays off. It returns at once.
func (w *window) startA11y() {
	c := atspibus.NewController(w, "moseygui", version, func(on bool) {
		keylogf("accessibility bridge on=%v", on)
		if on {
			w.a11yRedraw()
		}
	}, keylogf)
	w.a11y.set(c)
	go func() {
		if w.env.ATSPIBus != "" {
			if err := c.Start(w.env.ATSPIBus); err != nil {
				keylogf("accessibility: %v", err)
			}
			return
		}
		conn, err := sessionBus(w.env)
		if err != nil {
			keylogf("accessibility: %v", err)
			return
		}
		if err := atspibus.Watch(conn, c); err != nil {
			keylogf("accessibility: %v", err)
		}
	}()
}
