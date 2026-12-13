// Package decor is where in a run of cells moseygui draws the lines that
// a cell's style adds to its text: a single, double or curly underline
// (SGR 4, 21 and 4:1 to 4:3) and a strikethrough (SGR 9).
//
// The server's emulator keeps these styles and offers them to programs,
// and each client draws what it can. moseygui is a full client, so it
// draws each style as it is [D: Dan, 2026-12-13]. Before, it drew every
// underline as one plain line, and no strikethrough.
//
// The lines are as thick as the cursor's underline (internal/gui/cursor,
// which measured GNOME Console), so the window has one line weight. A
// single underline keeps the place it had: one thickness above the
// cell's bottom. A double underline is two lines with one thickness
// between them, the lower on the cell's bottom. A curly underline is a
// sine wave, one period to a cell, so the waves of two runs meet where
// the runs meet; the window strokes it as thick as a line. A
// strikethrough is one line near the middle of a lower-case letter.
//
// The package is plain arithmetic, with no Gio, so that a test can check
// the geometry under `mise run check` (docs/plans/gui-and-platforms.md
// §3.8). cmd/moseygui fills and strokes what it gives.
package decor
