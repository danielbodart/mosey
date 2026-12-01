package selection_test

import (
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/gui/selection"
)

const ms = time.Millisecond

func TestFastPressesOnOneCellCountUpToATripleClick(t *testing.T) {
	var c selection.Clicks
	p := selection.Pos{Row: 7, Col: 3}
	for i, want := range []int{1, 2, 3} {
		if got := c.Press(p, time.Duration(i)*100*ms); got != want {
			t.Fatalf("press %d: count %d, want %d", i+1, got, want)
		}
	}
}

func TestAPressAfterATripleClickStartsANewSeries(t *testing.T) {
	var c selection.Clicks
	p := selection.Pos{Row: 1, Col: 1}
	var got []int
	for i := range 5 {
		got = append(got, c.Press(p, time.Duration(i)*100*ms))
	}
	want := []int{1, 2, 3, 1, 2}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("counts %v, want %v", got, want)
		}
	}
}

func TestAPressAfterTheClickTimeIsASingleClick(t *testing.T) {
	var c selection.Clicks
	p := selection.Pos{Row: 2, Col: 5}
	c.Press(p, 0)
	if got := c.Press(p, selection.ClickTime); got != 2 {
		t.Fatalf("a press at exactly ClickTime: count %d, want 2", got)
	}
	if got := c.Press(p, 2*selection.ClickTime+ms); got != 1 {
		t.Fatalf("a press after ClickTime: count %d, want 1", got)
	}
}

func TestAPressOnAnotherCellIsASingleClick(t *testing.T) {
	var c selection.Clicks
	c.Press(selection.Pos{Row: 2, Col: 5}, 0)
	if got := c.Press(selection.Pos{Row: 2, Col: 6}, 10*ms); got != 1 {
		t.Fatalf("another column: count %d, want 1", got)
	}
	if got := c.Press(selection.Pos{Row: 3, Col: 6}, 20*ms); got != 1 {
		t.Fatalf("another row: count %d, want 1", got)
	}
}

func TestATimeThatGoesBackIsASingleClick(t *testing.T) {
	var c selection.Clicks
	p := selection.Pos{Row: 0, Col: 0}
	c.Press(p, time.Second)
	if got := c.Press(p, time.Second-ms); got != 1 {
		t.Fatalf("count %d, want 1", got)
	}
}

func TestResetMakesTheNextPressASingleClick(t *testing.T) {
	var c selection.Clicks
	p := selection.Pos{Row: 0, Col: 0}
	c.Press(p, 0)
	c.Reset()
	if got := c.Press(p, ms); got != 1 {
		t.Fatalf("count %d, want 1", got)
	}
}
