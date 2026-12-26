package decor

import (
	"image"
	"math"
)

// Underline is a cell's underline style.
type Underline uint8

const (
	NoUnderline Underline = iota
	Single
	Double
	Curly
)

// Lines is the rectangles of a single or double underline under cell,
// lines t pixels thick, or none for another style. A line never leaves
// the cell.
func Lines(cell image.Rectangle, u Underline, t int) []image.Rectangle {
	t = max(t, 1)
	line := func(top int) image.Rectangle {
		top = max(top, cell.Min.Y)
		return image.Rect(cell.Min.X, top, cell.Max.X, min(top+t, cell.Max.Y))
	}
	switch u {
	case Single:
		return []image.Rectangle{line(cell.Max.Y - 2*t)}
	case Double:
		return []image.Rectangle{line(cell.Max.Y - 3*t), line(cell.Max.Y - t)}
	}
	return nil
}

// CurlHeight is a curly underline's height above and below its middle,
// as a fraction of the cell's height (Wave). It is the built-in theme's
// terminal.curl-height; the theme gives the height that draws (B15).
const CurlHeight = 0.075

// Point is a point of a wave, in pixels.
type Point struct{ X, Y float32 }

// Wave is the centre line of a curly underline under cell, for a stroke
// t pixels thick: a sine wave with one period in each cellW pixels from
// the pixel x0, the left edge of column 0, so the waves of neighbouring
// runs join. Its peaks are t, or curl of the cell's height if that is
// more (CurlHeight: 0.075), above and below its middle, and the stroke touches the cell's
// bottom: with a 1 px line in a 20 px cell, a wave 3 px from crest to
// trough, which shows as a wave and not as a rough line [D]. It has
// a point at each eighth of a period, and one on each edge of the cell:
// a screen of curly text is then a few points per cell, not one per
// pixel, and the eighths need no math.Sin [D].
func Wave(cell image.Rectangle, x0, cellW float32, t int, curl float64) []Point {
	t = max(t, 1)
	if cell.Dx() <= 0 || cellW <= 0 {
		return nil
	}
	amp := float32(max(float64(t), curl*float64(cell.Dy())))
	mid := float32(cell.Max.Y) - amp - float32(t)/2
	at := func(x float32) Point {
		phase := 2 * math.Pi * float64((x-x0)/cellW)
		return Point{X: x, Y: mid - amp*float32(math.Sin(phase))}
	}
	minX, maxX := float32(cell.Min.X), float32(cell.Max.X)
	step := cellW / wavePoints
	k := int(math.Floor(float64((minX-x0)/step))) + 1
	pts := make([]Point, 0, int(float32(cell.Dx())/step)+3)
	pts = append(pts, at(minX))
	for ; ; k++ {
		x := x0 + float32(k)*step
		if x >= maxX {
			break
		}
		if x > minX {
			pts = append(pts, Point{X: x, Y: mid - amp*eighths[(k%wavePoints+wavePoints)%wavePoints]})
		}
	}
	return append(pts, at(maxX))
}

// wavePoints is the points in one period of a curly underline, and
// eighths the sine at each of them.
const wavePoints = 8

var eighths = [wavePoints]float32{0, math.Sqrt2 / 2, 1, math.Sqrt2 / 2, 0, -math.Sqrt2 / 2, -1, -math.Sqrt2 / 2}

// Strike is the rectangle of a strikethrough across cell, a line t
// pixels thick. Its middle is a third of the font's ascent above the
// baseline, which is ascent pixels below the cell's top: near the middle
// of a lower-case letter, so the line crosses "a" and "A" alike [D]. A
// line never leaves the cell.
func Strike(cell image.Rectangle, ascent, t int) image.Rectangle {
	t = max(t, 1)
	mid := cell.Min.Y + ascent - ascent/3
	top := max(min(mid-t/2, cell.Max.Y-t), cell.Min.Y)
	return image.Rect(cell.Min.X, top, cell.Max.X, min(top+t, cell.Max.Y))
}
