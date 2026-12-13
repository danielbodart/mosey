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

// curlAmp is a curly underline's height above and below its middle, as
// a fraction of the cell's height (Wave).
const curlAmp = 0.075

// Point is a point of a wave, in pixels.
type Point struct{ X, Y float32 }

// Wave is the centre line of a curly underline under cell, for a stroke
// t pixels thick: a sine wave with one period in each cellW pixels from
// the pixel x0, the left edge of column 0, so the waves of neighbouring
// runs join. Its peaks are t, or 0.075 of the cell's height if that is
// more, above and below its middle, and the stroke touches the cell's
// bottom: with a 1 px line in a 20 px cell, a wave 3 px from crest to
// trough, which shows as a wave and not as a rough line [D]. It has a
// point every t pixels or so, and one on each edge of the cell.
func Wave(cell image.Rectangle, x0, cellW float32, t int) []Point {
	t = max(t, 1)
	if cell.Dx() <= 0 || cellW <= 0 {
		return nil
	}
	amp := max(float64(t), curlAmp*float64(cell.Dy()))
	mid := float32(cell.Max.Y) - float32(amp+float64(t)/2)
	n := max(cell.Dx()/t, 2)
	pts := make([]Point, 0, n+1)
	for i := range n + 1 {
		x := float32(cell.Min.X) + float32(cell.Dx())*float32(i)/float32(n)
		phase := 2 * math.Pi * float64((x-x0)/cellW)
		pts = append(pts, Point{X: x, Y: mid - float32(amp*math.Sin(phase))})
	}
	return pts
}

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
