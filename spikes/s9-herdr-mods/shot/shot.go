// Package shot draws a Shell's last frame with Gio's headless renderer
// and writes it as a PNG. It is apart from package shell because the
// headless renderer needs cgo.
package shot

import (
	"fmt"
	"image"
	"image/png"
	"os"

	"gioui.org/gpu/headless"
	"gioui.org/op"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/shell"
)

// PNG writes s's last frame, w x h dp at s's scale, to path.
func PNG(s *shell.Shell, w, h int, path string) error {
	pw, ph := int(float32(w)*s.P.Scale), int(float32(h)*s.P.Scale)
	win, err := headless.NewWindow(pw, ph)
	if err != nil {
		return fmt.Errorf("making the headless window: %w", err)
	}
	defer win.Release()
	ops := new(op.Ops)
	s.Paint(ops)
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
