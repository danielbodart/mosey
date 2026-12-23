package main

import (
	"strings"

	"github.com/danielbodart/mosey/internal/screen"
)

// screenRows is the text rows of g, with no styles and no trailing
// blanks: what the driver's screen gives (docs/spec/driver.md §4). The
// harness waits on it, for example until the prompt shows, rather than
// wait for a fixed time (GO6).
func screenRows(g *screen.Grid) []string {
	_, rows := g.Size()
	out := make([]string, rows)
	for y := range rows {
		var line strings.Builder
		for _, c := range g.Row(y) {
			switch {
			case c.Width == 0: // the right half of a wide character
			case c.Text == "":
				line.WriteByte(' ')
			default:
				line.WriteString(c.Text)
			}
		}
		out[y] = strings.TrimRight(line.String(), " ")
	}
	return out
}
