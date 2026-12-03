package main

import (
	"log"
	"os"
	"strings"
	"sync"

	"github.com/danielbodart/mosey/internal/screen"
)

// screenFile is MOSEYGUI_SCREEN (main.go): a file that gets the screen's
// text on each Render, so that the headless harness can wait until a
// prompt or an output shows instead of waiting for a fixed time (GO6). It is
// set once by newWindow.
var screenFile string

var screenFileOnce sync.Once

// writeScreen writes the text rows of g to screenFile, one line each,
// with no styles and no trailing blanks. It writes a temporary file and
// renames it, so a reader never sees half a screen.
func writeScreen(g *screen.Grid) {
	if screenFile == "" {
		return
	}
	var b strings.Builder
	_, rows := g.Size()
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
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	tmp := screenFile + ".tmp"
	err := os.WriteFile(tmp, []byte(b.String()), 0o600)
	if err == nil {
		err = os.Rename(tmp, screenFile)
	}
	if err != nil {
		screenFileOnce.Do(func() { log.Printf("moseygui: writing the screen to %s: %v", screenFile, err) })
	}
}
