package mouse

import (
	"math"
	"testing"
)

func TestCellIsTheCellUnderThePixel(t *testing.T) {
	for _, c := range []struct {
		x, y     float32
		col, row int
	}{
		{0, 0, 0, 0},
		{8.39, 16.9, 0, 0},
		{8.4, 17, 1, 1},
		{79 * 8.4, 23 * 17, 79, 23},
	} {
		col, row := Cell(c.x, c.y, 8.4, 17, 80, 24)
		if col != c.col || row != c.row {
			t.Errorf("Cell(%v, %v) = %d, %d, want %d, %d", c.x, c.y, col, row, c.col, c.row)
		}
	}
}

func TestAPointOutsideTheGridGivesTheNearestCellOnItsEdge(t *testing.T) {
	for _, c := range []struct {
		x, y     float32
		col, row int
	}{
		{-5, -5, 0, 0},
		{10000, 10000, 79, 23},
		{float32(math.Inf(1)), float32(math.Inf(-1)), 79, 0},
		{float32(math.NaN()), float32(math.NaN()), 0, 0},
	} {
		col, row := Cell(c.x, c.y, 8.4, 17, 80, 24)
		if col != c.col || row != c.row {
			t.Errorf("Cell(%v, %v) = %d, %d, want %d, %d", c.x, c.y, col, row, c.col, c.row)
		}
	}
}

func TestAGridWithNoCellsGivesTheFirstCell(t *testing.T) {
	for _, c := range []struct {
		w, h       float32
		cols, rows int
	}{
		{8, 17, 0, 0},
		{0, 0, 80, 24},
		{float32(math.NaN()), float32(math.Inf(1)), 80, 24},
	} {
		if col, row := Cell(100, 100, c.w, c.h, c.cols, c.rows); col != 0 || row != 0 {
			t.Errorf("Cell in %+v = %d, %d, want 0, 0", c, col, row)
		}
	}
}

func TestResetForgetsAHeldButtonSoTheNextPressDecidesAgain(t *testing.T) {
	var tr Tracker
	tr.Handle(clicksSGR, Event{Kind: Press, Button: Left, Mod: Shift})
	tr.Reset()
	if tr.Held() {
		t.Fatal("a button is still down after Reset")
	}
	to, b := tr.Handle(clicksSGR, Event{Kind: Press, Button: Left})
	if to != Program || string(b) != "\x1b[<0;1;1M" {
		t.Errorf("the press after Reset goes to %v with %q, want the program with a press", to, b)
	}
}
