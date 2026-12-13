// Package bell decides when moseygui's title bar flashes for a
// program's bell (BEL), and for how long.
//
// The emulator counts bells in the grid's Bell, and a full client shows
// what the emulator offers [D: Dan, 2026-12-13]. moseygui shows a bell
// as a short flash of its title bar: no sound, and never a desktop
// notification (docs/plans/gui-and-platforms.md §3.7).
//
// Counter keeps the terminal client's rules for the count (screen.md
// §8.4): only a rise rings, the first grid only records the count, so an
// attach never rings an old bell, and a session under the top of the
// window's stack rings nothing, but its count goes on.
//
// Flash limits the flashes, so that a flood of bells does not redraw the
// window without end: a flash lasts FlashTime, and a bell within
// MinGap of the last flash's start is dropped, not kept for later. A
// flood then draws at most two frames in each MinGap.
//
// It is pure Go with no Gio, so that `mise run check` tests it
// (docs/plans/gui-and-platforms.md §3.8). Time comes from the caller.
package bell
