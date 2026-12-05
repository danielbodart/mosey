// s9shot renders herdr's shipped tabs and agents mods, unchanged, in Gio's
// headless renderer and writes a PNG: S9's proof that goja runs them and
// the Go layout draws them. The data is world.Fake's synthetic session.
//
//	scripts/build.sh ./cmd/s9shot /tmp/s9shot && /tmp/s9shot -o shot.png
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/host"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/shell"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/shot"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/world"
)

func main() {
	home, _ := os.UserHomeDir()
	defaults := flag.String("defaults", filepath.Join(home, "Projects/herdrdev/herdr-app/defaults"), "herdr-app's defaults folder")
	out := flag.String("o", "s9shot.png", "the PNG to write")
	width := flag.Int("w", 1100, "width, dp")
	height := flag.Int("h", 520, "height, dp")
	scale := flag.Float64("scale", 2, "pixels per dp")
	hover := flag.String("hover", "", "an element id to draw as hovered")
	flag.Parse()

	w, err := world.New(*defaults)
	if err != nil {
		log.Fatal(err)
	}
	w.Fake(time.Now())
	s, err := shell.New(w, *defaults, float32(*scale))
	if err != nil {
		log.Fatal(err)
	}
	s.HoverID = *hover
	s.Frame(float32(*width), float32(*height))
	for _, e := range s.Errs {
		fmt.Println("error:", e)
	}
	fmt.Printf("frame: render %v, layout %v, %d nodes\n", s.Stats.Render, s.Stats.Layout, s.Stats.Nodes)
	fmt.Println("element methods used:", host.Report(s.H.Used))
	fmt.Println("element methods missing:", host.Report(s.H.Missing))
	fmt.Println("herdr exports used:", host.Report(s.H.HerdrUsed))
	fmt.Println("module exports missing:", host.Report(s.H.HerdrMissing))
	if err := shot.PNG(s, *width, *height, *out); err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", *out)
}
