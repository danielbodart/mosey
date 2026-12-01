package titlebar

import (
	"image/color"
	"math"
	"testing"
)

// TestOKLabAgreesWithOttossonsTable checks the conversion against the test
// values in Ottosson's post: XYZ in, OKLab out, at three decimals. The XYZ
// goes to linear sRGB first, through the XYZ to sRGB matrix of
// IEC 61966-2-1. That matrix has four decimals, so the check allows a
// little more than the table's rounding.
func TestOKLabAgreesWithOttossonsTable(t *testing.T) {
	cases := []struct{ x, y, z, L, a, b float64 }{
		{0.950, 1.000, 1.089, 1.000, 0.000, 0.000},
		{1.000, 0.000, 0.000, 0.450, 1.236, -0.019},
		{0.000, 1.000, 0.000, 0.922, -0.671, 0.263},
		{0.000, 0.000, 1.000, 0.153, -1.415, -0.449},
	}
	for _, c := range cases {
		r := 3.2406*c.x - 1.5372*c.y - 0.4986*c.z
		g := -0.9689*c.x + 1.8758*c.y + 0.0415*c.z
		b := 0.0557*c.x - 0.2040*c.y + 1.0570*c.z
		L, A, B := linearToOKLab(r, g, b)
		if math.Abs(L-c.L) > 0.003 || math.Abs(A-c.a) > 0.003 || math.Abs(B-c.b) > 0.003 {
			t.Errorf("XYZ %v %v %v gives OKLab %.4f %.4f %.4f, want %v %v %v",
				c.x, c.y, c.z, L, A, B, c.L, c.a, c.b)
		}
	}
}

func TestWhiteAndBlackAreTheEndsOfLightnessWithNoChroma(t *testing.T) {
	w := FromSRGB(color.NRGBA{0xff, 0xff, 0xff, 0xff})
	if math.Abs(w.L-1) > 1e-4 || w.C > 1e-4 {
		t.Errorf("white is %+v, want L 1 and C 0", w)
	}
	k := FromSRGB(color.NRGBA{0, 0, 0, 0xff})
	if k.L != 0 || k.C != 0 {
		t.Errorf("black is %+v, want L 0 and C 0", k)
	}
}

func TestEverySRGBColourSurvivesTheRoundTrip(t *testing.T) {
	// Every fifth level of each channel, and the top one: 140,608 colours.
	levels := []int{}
	for v := 0; v < 255; v += 5 {
		levels = append(levels, v)
	}
	levels = append(levels, 255)
	for _, r := range levels {
		for _, g := range levels {
			for _, b := range levels {
				c := color.NRGBA{uint8(r), uint8(g), uint8(b), 0xff}
				if got := SRGB(FromSRGB(c)); got != c {
					t.Fatalf("%v comes back as %v", c, got)
				}
			}
		}
	}
}

func TestAnOutOfGamutColourKeepsItsLightnessAndHue(t *testing.T) {
	in := OKLCH{L: 0.7, C: 0.4, H: 150}
	got := FromSRGB(SRGB(in))
	if got.C >= in.C {
		t.Errorf("chroma %v was not reduced from %v", got.C, in.C)
	}
	if math.Abs(got.L-in.L) > 0.01 || math.Abs(got.H-in.H) > 1 {
		t.Errorf("%+v became %+v: lightness or hue moved", in, got)
	}
}

func TestOutOfRangeInputGivesAValidColour(t *testing.T) {
	for _, o := range []OKLCH{{-1, 0.1, 0}, {2, 0.1, 0}, {0.5, -1, 0}, {0.5, 5, 720}} {
		if c := SRGB(o); c.A != 0xff {
			t.Errorf("%+v gives %v, want an opaque colour", o, c)
		}
	}
}
