package cursor_test

import (
	"image"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/cursor"
	"github.com/danielbodart/mosey/internal/screen"
)

// The cells GNOME Console drew in the harness (doc.go): 9x20 at scale 1
// and 18x40 at scale 2. Its underline and bar were 1 and 2 pixels thick.
func TestLinesAreAsThickAsGNOMEConsoles(t *testing.T) {
	for _, c := range []struct {
		cell    image.Rectangle
		pxPerDp float32
		want    int
	}{
		{image.Rect(24, 47, 33, 67), 1, 1},
		{image.Rect(48, 94, 66, 134), 2, 2},
	} {
		if got := cursor.Thickness(c.cell.Dy(), c.pxPerDp, cursor.AspectRatio); got != c.want {
			t.Errorf("a %d px cell at scale %v: %d px, want %d", c.cell.Dy(), c.pxPerDp, got, c.want)
		}
		under := cursor.Rect(c.cell, 4, c.pxPerDp, cursor.AspectRatio)
		if want := image.Rect(c.cell.Min.X, c.cell.Max.Y-c.want, c.cell.Max.X, c.cell.Max.Y); under != want {
			t.Errorf("underline in %v: %v, want %v", c.cell, under, want)
		}
		bar := cursor.Rect(c.cell, 6, c.pxPerDp, cursor.AspectRatio)
		if want := image.Rect(c.cell.Min.X, c.cell.Min.Y, c.cell.Min.X+c.want, c.cell.Max.Y); bar != want {
			t.Errorf("bar in %v: %v, want %v", c.cell, bar, want)
		}
	}
}

// A zoomed font makes a taller cell and a thicker line: 0.04 of 60 px is
// 2.4, so 2 px, more than the one logical pixel.
func TestATallCellHasAThickerLine(t *testing.T) {
	if got := cursor.Thickness(60, 1, cursor.AspectRatio); got != 2 {
		t.Fatalf("a 60 px cell: %d px, want 2", got)
	}
	if got := cursor.Thickness(100, 1, cursor.AspectRatio); got != 4 {
		t.Fatalf("a 100 px cell: %d px, want 4", got)
	}
}

// A fractional scale rounds to whole device pixels, and nothing is thinner
// than one.
func TestTheLineIsAtLeastOneDevicePixel(t *testing.T) {
	for _, c := range []struct {
		cellH   int
		pxPerDp float32
		want    int
	}{{25, 1.25, 1}, {30, 1.5, 2}, {1, 0.1, 1}, {0, 0, 1}} {
		if got := cursor.Thickness(c.cellH, c.pxPerDp, cursor.AspectRatio); got != c.want {
			t.Errorf("a %d px cell at scale %v: %d px, want %d", c.cellH, c.pxPerDp, got, c.want)
		}
	}
}

func TestBlockShapesFillTheCell(t *testing.T) {
	cell := image.Rect(10, 20, 19, 40)
	for _, s := range []screen.CursorShape{0, 1, 2, 7, 255} {
		if got := cursor.Rect(cell, s, 1, cursor.AspectRatio); got != cell {
			t.Errorf("shape %d: %v, want the cell %v", s, got, cell)
		}
		if cursor.Line(s) {
			t.Errorf("shape %d is a line", s)
		}
	}
	for s := screen.CursorShape(3); s <= 6; s++ {
		if !cursor.Line(s) {
			t.Errorf("shape %d is not a line", s)
		}
	}
}

// Blinking and steady shapes of one kind are drawn the same.
func TestBlinkingAndSteadyShapesHaveOneGeometry(t *testing.T) {
	cell := image.Rect(0, 0, 9, 20)
	if cursor.Rect(cell, 3, 1, cursor.AspectRatio) != cursor.Rect(cell, 4, 1, cursor.AspectRatio) {
		t.Error("the blinking and the steady underline differ")
	}
	if cursor.Rect(cell, 5, 1, cursor.AspectRatio) != cursor.Rect(cell, 6, 1, cursor.AspectRatio) {
		t.Error("the blinking and the steady bar differ")
	}
}

// A line never leaves its cell, however thick the rule makes it.
func TestALineStaysInATinyCell(t *testing.T) {
	cell := image.Rect(5, 5, 6, 7)
	for s := screen.CursorShape(3); s <= 6; s++ {
		if got := cursor.Rect(cell, s, 4, cursor.AspectRatio); !got.In(cell) || got.Empty() {
			t.Errorf("shape %d in %v: %v", s, cell, got)
		}
	}
}
