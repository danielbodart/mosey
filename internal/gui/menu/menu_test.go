package menu

import (
	"math"
	"slices"
	"testing"
)

func TestTheMenuHasCopyAndPaste(t *testing.T) {
	m := Open(100, 100, false, 10, 20, 800, 600)
	if !slices.Equal(m.Items, []Item{Copy, Paste}) {
		t.Errorf("Items = %v", m.Items)
	}
}

func TestTheMenuHasOpenLinkOnALink(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600)
	if !slices.Equal(m.Items, []Item{Copy, Paste, OpenLink}) {
		t.Errorf("Items = %v", m.Items)
	}
}

func TestTheMenuStartsAtThePointer(t *testing.T) {
	m := Open(100, 50, true, 10, 20, 800, 600)
	// "Open link" is 9 characters, and one cell on each side.
	if m.X != 100 || m.Y != 50 || m.W != 110 || m.H != 60 || m.Pad != 10 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestTheMenuMovesToStayInTheWindow(t *testing.T) {
	m := Open(790, 590, false, 10, 20, 800, 600)
	if m.X+m.W != 800 || m.Y+m.H != 600 {
		t.Errorf("Menu = %+v, past the window's edge", m)
	}
}

func TestATooSmallWindowGetsTheMenuAtItsTopLeft(t *testing.T) {
	m := Open(5, 5, true, 10, 20, 30, 30)
	if m.X != 0 || m.Y != 0 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestAPointerThatIsNotANumberGetsTheMenuAtTheTopLeft(t *testing.T) {
	nan := float32(math.NaN())
	m := Open(nan, float32(math.Inf(1)), false, 10, 20, 800, 600)
	if m.X != 0 || m.Y != 0 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestAtIsTheItemOnThatRow(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600)
	for _, c := range []struct {
		y    float32
		want Item
		row  int
	}{{100, Copy, 0}, {119.9, Copy, 0}, {120, Paste, 1}, {159.9, OpenLink, 2}} {
		got, row, ok := m.At(150, c.y)
		if !ok || got != c.want || row != c.row {
			t.Errorf("At(150, %v) = %v, %d, %v; want %v, %d", c.y, got, row, ok, c.want, c.row)
		}
	}
}

func TestAPointOutsideTheMenuHitsNoItem(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600)
	nan := float32(math.NaN())
	for _, p := range [][2]float32{{99, 110}, {210, 110}, {150, 99}, {150, 160}, {nan, 110}, {150, nan}} {
		if it, _, ok := m.At(p[0], p[1]); ok {
			t.Errorf("At(%v) = %v; want no item", p, it)
		}
	}
	if _, _, ok := (Menu{}).At(0, 0); ok {
		t.Error("an empty menu has an item")
	}
}

func TestEachItemHasALabel(t *testing.T) {
	for _, it := range []Item{Copy, Paste, OpenLink} {
		if it.String() == "" {
			t.Errorf("item %d has no label", it)
		}
	}
}
