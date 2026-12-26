package titlebar

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/theme"
)

func TestButtonLayoutsReadAsGNOMEWritesThem(t *testing.T) {
	cases := []struct {
		in          string
		left, right []Button
	}{
		{"appmenu:close", nil, []Button{Close}},
		{"appmenu:minimize,maximize,close", nil, []Button{Minimize, Maximize, Close}},
		{"close,minimize,maximize:", []Button{Close, Minimize, Maximize}, nil},
		{"close:appmenu", []Button{Close}, nil},
		{"menu:minimize,spacer,close", nil, []Button{Minimize, Close}},
		{"icon,close:maximize", []Button{Close}, []Button{Maximize}},
		// No colon: all on the left.
		{"close", []Button{Close}, nil},
		{"", nil, nil},
		{":", nil, nil},
		// A button shows once, the first time it is named.
		{"close:close,minimize", []Button{Close}, []Button{Minimize}},
		{" minimize , close ", []Button{Minimize, Close}, nil},
		// Unknown names, and names that run into a second colon.
		{"foo:bar,close:maximize", nil, nil},
		{"Close:", nil, nil},
		{strings.Repeat(",", maxLayout) + ":close", nil, nil},
	}
	for _, c := range cases {
		got := ParseButtons(c.in)
		if !slices.Equal(got.Left, c.left) || !slices.Equal(got.Right, c.right) {
			t.Errorf("ParseButtons(%q) = %v:%v, want %v:%v", c.in, got.Left, got.Right, c.left, c.right)
		}
	}
}

func TestTheDefaultLayoutIsOnlyCloseOnTheRight(t *testing.T) {
	b := ParseButtons(DefaultButtons)
	if len(b.Left) != 0 || !slices.Equal(b.Right, []Button{Close}) {
		t.Errorf("the default layout is %v", b)
	}
}

// px1 is a display scale of one pixel per dp.
func px1(v float64) int { return int(v) }

// adwaita is the built-in theme's metrics, libadwaita's, at px1.
func adwaita() Metrics { return MetricsOf(theme.Builtin().Bar.Button, px1) }

func TestButtonsAreLibadwaitasSizeCentredOnTheBar(t *testing.T) {
	m := adwaita()
	b := ParseButtons("close:minimize,maximize,close")
	placed, left, right := b.Place(800, 46, m)
	want := []Placed{
		{Close, image.Rect(7, 6, 41, 40)},
		{Minimize, image.Rect(800-7-34-3-34, 6, 800-7-34-3, 40)},
		{Maximize, image.Rect(800-7-34, 6, 800-7, 40)},
	}
	if !slices.Equal(placed, want) {
		t.Errorf("placed %v, want %v", placed, want)
	}
	if left != 41 || right != 7+34+3+34 {
		t.Errorf("sides %d and %d", left, right)
	}
	// The circles in the middle of the boxes are 24 px, 13 px apart.
	gap := (placed[2].Rect.Min.X + (m.Box-m.Circle)/2) - (placed[1].Rect.Max.X - (m.Box-m.Circle)/2)
	if m.Circle != 24 || gap != 13 {
		t.Errorf("circle %d, gap between circles %d", m.Circle, gap)
	}
}

func TestNoButtonsTakeNoSide(t *testing.T) {
	placed, left, right := Buttons{}.Place(800, 46, adwaita())
	if len(placed) != 0 || left != 0 || right != 0 {
		t.Errorf("placed %v, sides %d and %d", placed, left, right)
	}
}
