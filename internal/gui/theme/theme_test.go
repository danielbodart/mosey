package theme

import (
	"image/color"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

func TestTheFirstSixteenColoursAreDraculas(t *testing.T) {
	if got, want := Palette[1], rgb(0xff5555); got != want {
		t.Errorf("red is %v, want %v", got, want)
	}
	if got, want := Palette[15], rgb(0xffffff); got != want {
		t.Errorf("bright white is %v, want %v", got, want)
	}
}

func TestTheCubeAndGreyRampAreXterms(t *testing.T) {
	cases := map[int]color.NRGBA{
		16:  {0, 0, 0, 0xff},
		17:  {0, 0, 95, 0xff},
		21:  {0, 0, 255, 0xff},
		196: {255, 0, 0, 0xff},
		231: {255, 255, 255, 0xff},
		232: {8, 8, 8, 0xff},
		255: {238, 238, 238, 0xff},
	}
	for i, want := range cases {
		if got := Palette[i]; got != want {
			t.Errorf("colour %d is %v, want %v", i, got, want)
		}
	}
}

func TestResolveGivesTheDefaultOnlyForTheDefaultColour(t *testing.T) {
	def := color.NRGBA{1, 2, 3, 0xff}
	if got := Resolve(screen.DefaultColor, def); got != def {
		t.Errorf("default resolves to %v, want %v", got, def)
	}
	if got := Resolve(screen.Palette(4), def); got != Palette[4] {
		t.Errorf("palette 4 resolves to %v, want %v", got, Palette[4])
	}
	if got, want := Resolve(screen.RGB(10, 20, 30), def), (color.NRGBA{10, 20, 30, 0xff}); got != want {
		t.Errorf("RGB resolves to %v, want %v", got, want)
	}
}

func TestReportedColoursAreWhatIsDrawn(t *testing.T) {
	c := Reported()
	fg, bg, ansi16 := c.Foreground, c.Background, c.Palette
	if got := Resolve(fg, color.NRGBA{}); got != Foreground {
		t.Errorf("reported foreground draws as %v, want %v", got, Foreground)
	}
	if got := Resolve(bg, color.NRGBA{}); got != Background {
		t.Errorf("reported background draws as %v, want %v", got, Background)
	}
	for i, c := range ansi16 {
		if got := Resolve(c, color.NRGBA{}); got != Palette[i] {
			t.Errorf("reported colour %d draws as %v, want %v", i, got, Palette[i])
		}
	}
}
