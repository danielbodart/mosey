package decor_test

import (
	"image"
	"math"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/decor"
)

// A single underline stays where moseygui drew its one plain line: one
// pixel thick, one pixel above the cell's bottom.
func TestASingleUnderlineIsOneLineAboveTheBottom(t *testing.T) {
	cell := image.Rect(10, 20, 37, 40)
	got := decor.Lines(cell, decor.Single, 1)
	want := []image.Rectangle{image.Rect(10, 38, 37, 39)}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestADoubleUnderlineIsTwoLinesWithAGap(t *testing.T) {
	cell := image.Rect(0, 40, 18, 80)
	got := decor.Lines(cell, decor.Double, 2)
	want := []image.Rectangle{image.Rect(0, 74, 18, 76), image.Rect(0, 78, 18, 80)}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNoUnderlineAndCurlyHaveNoRectangles(t *testing.T) {
	cell := image.Rect(0, 0, 9, 20)
	for _, u := range []decor.Underline{decor.NoUnderline, decor.Curly} {
		if got := decor.Lines(cell, u, 1); len(got) != 0 {
			t.Errorf("style %d: %v, want none", u, got)
		}
	}
}

// A zoomed-out cell can be shorter than a double underline: the lines
// stay inside it.
func TestALineNeverLeavesTheCell(t *testing.T) {
	cell := image.Rect(0, 10, 9, 13)
	for _, u := range []decor.Underline{decor.Single, decor.Double} {
		for _, r := range decor.Lines(cell, u, 2) {
			if !r.In(cell) {
				t.Errorf("style %d: %v leaves %v", u, r, cell)
			}
		}
	}
}

// The wave has one period to a cell, measured from column 0, so two runs
// side by side draw one unbroken wave: the end of the first is the start
// of the second.
func TestTheWavesOfNeighbouringRunsJoin(t *testing.T) {
	const cellW = 9.25
	a := decor.Wave(image.Rect(0, 0, 28, 20), 0, cellW, 1, decor.CurlHeight)
	b := decor.Wave(image.Rect(28, 0, 46, 20), 0, cellW, 1, decor.CurlHeight)
	last, first := a[len(a)-1], b[0]
	if last != first {
		t.Fatalf("the first run ends at %v, the second starts at %v", last, first)
	}
}

// The wave stays in the bottom of the cell, stroke included, and swings
// enough to be seen as a wave: 3 px from crest to trough in a 20 px cell.
func TestTheWaveSwingsInTheBottomOfTheCell(t *testing.T) {
	cell := image.Rect(0, 0, 90, 20)
	pts := decor.Wave(cell, 0, 9, 1, decor.CurlHeight)
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, p := range pts {
		lo, hi = min(lo, p.Y), max(hi, p.Y)
		if p.X < float32(cell.Min.X) || p.X > float32(cell.Max.X) {
			t.Errorf("point %v is outside the cell's columns", p)
		}
	}
	if hi+0.5 > float32(cell.Max.Y)+0.01 {
		t.Errorf("the stroke reaches %v, below the cell's bottom %d", hi+0.5, cell.Max.Y)
	}
	if swing := hi - lo; swing < 2.9 {
		t.Errorf("the wave swings %v px, want 3", swing)
	}
	if pts[0].X != 0 || pts[len(pts)-1].X != 90 {
		t.Errorf("the wave runs from %v to %v, want the cell's edges", pts[0].X, pts[len(pts)-1].X)
	}
}

func TestAnEmptyRunHasNoWave(t *testing.T) {
	if got := decor.Wave(image.Rect(5, 0, 5, 20), 0, 9, 1, decor.CurlHeight); got != nil {
		t.Fatalf("got %v", got)
	}
}

// With a 15 px ascent in a 20 px cell, the line is
// 5 px above the baseline, through the middle of an "x".
func TestAStrikethroughCrossesTheMiddleOfALowerCaseLetter(t *testing.T) {
	cell := image.Rect(9, 20, 18, 40)
	if got, want := decor.Strike(cell, 15, 1), image.Rect(9, 30, 18, 31); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAStrikethroughNeverLeavesTheCell(t *testing.T) {
	for _, c := range []struct {
		cell      image.Rectangle
		ascent, t int
	}{
		{image.Rect(0, 0, 9, 3), 30, 2},
		{image.Rect(0, 10, 9, 12), 0, 4},
		{image.Rect(0, 10, 9, 30), -5, 1},
	} {
		if r := decor.Strike(c.cell, c.ascent, c.t); !r.In(c.cell) {
			t.Errorf("ascent %d, %d px in %v: %v leaves it", c.ascent, c.t, c.cell, r)
		}
	}
}

// A row of curly text is a few points per cell, whatever the line's
// thickness: eight to a period, and the two edges.
func TestAWaveHasEightPointsToACell(t *testing.T) {
	pts := decor.Wave(image.Rect(0, 0, 900, 40), 0, 9, 1, decor.CurlHeight)
	if want := 100*8 + 1; len(pts) != want {
		t.Fatalf("%d points for 100 cells, want %d", len(pts), want)
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].X <= pts[i-1].X {
			t.Fatalf("point %d at %v is not right of %v", i, pts[i].X, pts[i-1].X)
		}
	}
}

// A full row of curly text, 200 cells.
func BenchmarkWaveRow(b *testing.B) {
	cell := image.Rect(0, 0, 1682, 19)
	for b.Loop() {
		decor.Wave(cell, 0, 8.40625, 1, decor.CurlHeight)
	}
}
