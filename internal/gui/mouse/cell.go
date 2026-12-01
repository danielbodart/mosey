package mouse

import "math"

// Cell is the cell under the pixel (x, y) of a grid of cols by rows
// cells of cellW by cellH pixels, with the grid's top left at (0, 0).
// A point outside the grid gives the nearest cell on its edge: a drag
// that leaves the window still reports, at the edge. A
// grid with no cells, or a cell that is not a positive, finite size,
// gives (0, 0).
func Cell(x, y, cellW, cellH float32, cols, rows int) (col, row int) {
	return axis(x, cellW, cols), axis(y, cellH, rows)
}

// axis is the index of the cell of size size that holds p, from 0 to
// n-1.
func axis(p, size float32, n int) int {
	s := float64(size)
	if n < 1 || !(s > 0) || math.IsInf(s, 0) {
		return 0
	}
	i := math.Floor(float64(p) / s)
	switch {
	case !(i >= 0): // also NaN
		return 0
	case i >= float64(n):
		return n - 1
	}
	return int(i)
}
