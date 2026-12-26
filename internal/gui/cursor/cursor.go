package cursor

import (
	"image"
	"math"

	"github.com/danielbodart/mosey/internal/screen"
)

// AspectRatio is the line's thickness as a fraction of the cell's
// height: GTK's default gtk-cursor-aspect-ratio, which VTE uses (doc.go).
// It is the built-in theme's terminal.line-ratio; the theme gives the
// ratio that draws (B15).
const AspectRatio = 0.04

// Thickness is how many device pixels thick an underline or a bar is in
// a cell cellH device pixels tall, with pxPerDp device pixels to a
// logical pixel: ratio of the height, but at least one logical pixel,
// rounded, and never less than one device pixel (doc.go).
func Thickness(cellH int, pxPerDp float32, ratio float64) int {
	t := max(float64(pxPerDp), ratio*float64(cellH))
	return max(int(math.Round(t)), 1)
}

// Rect is the part of cell that the cursor covers for this DECSCUSR
// shape [xterm ctlseqs, CSI Ps SP q]: 0 to 2 a block (the whole cell),
// 3 and 4 an underline along the bottom, 5 and 6 a bar at the left
// edge. Whether it blinks is the shape's too, but not this package's. A
// shape out of range, which the wire does not carry (CURSTYLE), is a
// block. A line is never thicker than the cell. ratio is as Thickness
// has it.
func Rect(cell image.Rectangle, shape screen.CursorShape, pxPerDp float32, ratio float64) image.Rectangle {
	t := Thickness(cell.Dy(), pxPerDp, ratio)
	switch shape {
	case 3, 4:
		return image.Rect(cell.Min.X, max(cell.Max.Y-t, cell.Min.Y), cell.Max.X, cell.Max.Y)
	case 5, 6:
		return image.Rect(cell.Min.X, cell.Min.Y, min(cell.Min.X+t, cell.Max.X), cell.Max.Y)
	}
	return cell
}

// Line says whether the shape is a thin line, an underline or a bar,
// rather than a block. The window draws a line opaque: there is no text
// under it to show through, as there is under a block.
func Line(shape screen.CursorShape) bool {
	return shape >= 3 && shape <= 6
}
