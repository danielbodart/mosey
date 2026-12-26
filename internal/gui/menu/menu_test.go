package menu

import (
	"math"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/theme"
)

// shell is the built-in theme's menu shape.
var shell = func() Shape {
	m := theme.Builtin().Menu
	return Shape{Pad: float32(m.Pad), Row: float32(m.Row), Gap: int(m.Gap)}
}()

func TestTheMenuHasCopyAndPaste(t *testing.T) {
	m := Open(100, 100, false, 10, 20, 800, 600, shell)
	if !slices.Equal(m.Items, []Item{Copy, Paste}) {
		t.Errorf("Items = %v", m.Items)
	}
}

func TestTheMenuHasOpenLinkOnALink(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600, shell)
	if !slices.Equal(m.Items, []Item{Copy, Paste, OpenLink}) {
		t.Errorf("Items = %v", m.Items)
	}
}

func TestTheMenuStartsAtThePointer(t *testing.T) {
	m := Open(100, 50, true, 10, 20, 800, 600, shell)
	// "Open link" is 9 cells and "Ctrl+Shift+C" 12, with 3 between them
	// and one at each end: 26 cells. The margin is 0.4 of a cell's
	// height on each side, and a row is 1.75 cell heights.
	if m.X != 100 || m.Y != 50 || m.W != 276 || m.H != 121 || m.Pad != 8 || m.Row != 35 || m.Cell != 10 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestTheShortcutEndsOneCellFromTheRowsEnd(t *testing.T) {
	m := Open(100, 50, true, 10, 20, 800, 600, shell)
	if x := m.LabelX(); x != 118 {
		t.Errorf("LabelX = %v, want 118", x)
	}
	_, _, x1, _ := m.RowRect(0)
	for _, it := range m.Items {
		if end := m.ShortcutX(it) + float32(len(it.Shortcut()))*m.Cell; end != x1-m.Cell {
			t.Errorf("%v's shortcut ends at %v, want %v", it, end, x1-m.Cell)
		}
		if m.ShortcutX(it) < m.LabelX()+float32(len(it.String())+shell.Gap)*m.Cell {
			t.Errorf("%v's shortcut is too close to its label", it)
		}
	}
}

func TestTheMenuMovesToStayInTheWindow(t *testing.T) {
	m := Open(790, 590, false, 10, 20, 800, 600, shell)
	if m.X+m.W != 800 || m.Y+m.H != 600 {
		t.Errorf("Menu = %+v, past the window's edge", m)
	}
}

func TestATooSmallWindowGetsTheMenuAtItsTopLeft(t *testing.T) {
	m := Open(5, 5, true, 10, 20, 30, 30, shell)
	if m.X != 0 || m.Y != 0 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestAPointerThatIsNotANumberGetsTheMenuAtTheTopLeft(t *testing.T) {
	nan := float32(math.NaN())
	m := Open(nan, float32(math.Inf(1)), false, 10, 20, 800, 600, shell)
	if m.X != 0 || m.Y != 0 {
		t.Errorf("Menu = %+v", m)
	}
}

func TestAtIsTheItemOnThatRow(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600, shell)
	// The rows start at the margin, 108, and are 35 high.
	for _, c := range []struct {
		y    float32
		want Item
		row  int
	}{{108, Copy, 0}, {142.9, Copy, 0}, {143, Paste, 1}, {212.9, OpenLink, 2}} {
		got, row, ok := m.At(150, c.y)
		if !ok || got != c.want || row != c.row {
			t.Errorf("At(150, %v) = %v, %d, %v; want %v, %d", c.y, got, row, ok, c.want, c.row)
		}
	}
}

func TestAPointOnTheMarginOrOutsideTheMenuHitsNoItem(t *testing.T) {
	m := Open(100, 100, true, 10, 20, 800, 600, shell)
	nan := float32(math.NaN())
	for _, p := range [][2]float32{
		{99, 120}, {377, 120}, {150, 99}, {150, 222},
		// The margin: 8 pixels on each side.
		{104, 120}, {370, 120}, {150, 104}, {150, 215},
		{nan, 120}, {150, nan},
	} {
		if it, _, ok := m.At(p[0], p[1]); ok {
			t.Errorf("At(%v) = %v; want no item", p, it)
		}
	}
	if _, _, ok := (Menu{}).At(0, 0); ok {
		t.Error("an empty menu has an item")
	}
}

func TestEachItemHasALabelAndAShortcut(t *testing.T) {
	for _, it := range []Item{Copy, Paste, OpenLink} {
		if it.String() == "" || it.Shortcut() == "" {
			t.Errorf("item %d has label %q and shortcut %q", it, it.String(), it.Shortcut())
		}
	}
}
