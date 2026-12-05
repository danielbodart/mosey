// probe checks that Gio's headless renderer works on this machine: it
// draws one red square and writes a PNG.
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"

	"gioui.org/gpu/headless"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

func main() {
	w, err := headless.NewWindow(200, 100)
	if err != nil {
		log.Fatalf("making the headless window: %v", err)
	}
	ops := new(op.Ops)
	paint.FillShape(ops, color.NRGBA{R: 0xff, A: 0xff}, clip.Rect(image.Rect(10, 10, 90, 90)).Op())
	if err := w.Frame(ops); err != nil {
		log.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	if err := w.Screenshot(img); err != nil {
		log.Fatal(err)
	}
	f, _ := os.Create(os.Args[1])
	png.Encode(f, img)
	f.Close()
}
