// Package cursor is where in its cell moseygui draws the cursor, for
// each DECSCUSR shape (docs/plans/gui-and-platforms.md §3.6): a block
// fills the cell, an underline is a line along the cell's bottom, and a
// bar is a line down the cell's left edge.
//
// The lines are as thick as GNOME Console's, which Dan asked moseygui to
// match. VTE, which draws Console's terminal, takes the line's thickness
// from GTK's gtk-cursor-aspect-ratio setting: a fraction of the cell's
// height, 0.04 by default (GTK 4 docs, GtkSettings), and at least one
// pixel (GNOME bug 789137, comment 1). We measured Console 50 with grim
// in the headless harness [M], 2026-12-01: with a 9x20 pixel cell at
// scale 1, both lines are 1 pixel thick, the bar full height at the left
// edge and the underline full width on the bottom row; at scale 2, with
// an 18x40 pixel cell, both are 2 pixels. That is 0.04 of the height,
// but never under one logical pixel, rounded to device pixels.
//
// The package is plain arithmetic on rectangles, with no Gio, so that a
// test can check the geometry. The blink is internal/gui/blink's.
package cursor
