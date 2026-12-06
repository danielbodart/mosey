// s13shot draws spike S13's scenes (the desktop layout with an agent's
// task panel, the same desktop with tabs, the phone layout) from the A2UI
// documents, with Gio's headless renderer, and writes one PNG for each.
//
//	scripts/build.sh ./cmd/s13shot /tmp/s13shot && /tmp/s13shot -o ../../docs/spikes/s13-a2ui
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/gioui"
)

func main() {
	out := flag.String("o", ".", "the folder for the PNGs")
	scale := flag.Float64("scale", 1.5, "pixels per dp")
	flag.Parse()
	for _, s := range gioui.Scenes {
		if err := shoot(s, float32(*scale), filepath.Join(*out, s.Name+".png")); err != nil {
			log.Fatalf("%s: %v", s.Name, err)
		}
		fmt.Println("wrote", s.Name+".png")
	}
}

func shoot(s gioui.Scene, scale float32, path string) error {
	h, err := gioui.NewHost(s)
	if err != nil {
		return err
	}
	pw, ph := int(float32(s.W)*scale), int(float32(s.H)*scale)
	win, err := headless.NewWindow(pw, ph)
	if err != nil {
		return fmt.Errorf("making the headless window: %w", err)
	}
	defer win.Release()
	ops := new(op.Ops)
	h.Frame(layout.Context{Ops: ops, Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale},
		Constraints: layout.Exact(image.Pt(pw, ph))})
	if err := win.Frame(ops); err != nil {
		return fmt.Errorf("drawing: %w", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	if err := win.Screenshot(img); err != nil {
		return fmt.Errorf("reading the pixels: %w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
