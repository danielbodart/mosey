package oklch

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// FuzzParseHex checks the parser of a remote owner's colour against a
// simple reference, strconv: "#" and six digits that ParseUint reads in
// base 16, which takes no sign, no prefix and no underscore. A taken colour round-trips
// through FormatHex, which gives the input in lower case. a2ui.IsColour,
// which the server's checks use, takes the same strings.
func FuzzParseHex(f *testing.F) {
	for _, s := range []string{"#5fe3b8", "#5FE3B8", "#000000", "#ffffff", "#fff", "#ffffff80", "#+fffff", "#_fffff", "#0x1234", "", "#gggggg"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, ok := ParseHex(s)
		want := len(s) == HexLen && s[0] == '#'
		var v uint64
		if want {
			var err error
			v, err = strconv.ParseUint(s[1:], 16, 32)
			want = err == nil
		}
		if ok != want {
			t.Fatalf("%q: ParseHex says %v, the reference %v", s, ok, want)
		}
		if a2ui.IsColour(s) != ok {
			t.Fatalf("%q: ParseHex says %v, a2ui.IsColour %v", s, ok, !ok)
		}
		if !ok {
			if c != (color.NRGBA{}) {
				t.Fatalf("%q was refused but gave %v", s, c)
			}
			return
		}
		if got := uint64(c.R)<<16 | uint64(c.G)<<8 | uint64(c.B); got != v || c.A != 0xff {
			t.Fatalf("%q gives %v, the reference %06x", s, c, v)
		}
		if FormatHex(c) != strings.ToLower(s) {
			t.Fatalf("%q formats as %q", s, FormatHex(c))
		}
		if back, ok := ParseHex(FormatHex(c)); !ok || back != c {
			t.Fatalf("%q does not round-trip: %v %v", s, back, ok)
		}
	})
}

// FuzzConversions checks that each conversion gives finite values in
// range, that every sRGB colour survives the round trip through OKLCH
// exactly, that Gamut gives a colour in the gamut with no more chroma,
// and that an OKLCH value in the gamut comes back from 8 bits within one
// 8-bit step's worth of OKLab distance.
func FuzzConversions(f *testing.F) {
	f.Add(uint8(0x5f), uint8(0xe3), uint8(0xb8), 0.7, 0.4, 150.0)
	f.Add(uint8(0), uint8(0), uint8(0), 0.0, 0.0, 0.0)
	f.Add(uint8(255), uint8(255), uint8(255), 1.0, 0.0, 359.9)
	f.Add(uint8(255), uint8(0), uint8(0), -1.0, 5.0, 720.0)
	f.Add(uint8(1), uint8(2), uint8(3), math.NaN(), math.Inf(1), math.Inf(-1))
	f.Add(uint8(9), uint8(9), uint8(9), 0.5, 1e300, -1e300)
	f.Fuzz(func(t *testing.T, r, g, b uint8, l, c, h float64) {
		in := color.NRGBA{r, g, b, 0xff}
		o := FromSRGB(in)
		if !finite3(o) || o.L < 0 || o.L > 1+1e-9 || o.C < 0 || o.C >= MaxChroma || o.H < 0 || o.H >= 360 {
			t.Fatalf("%v gives %+v, out of range", in, o)
		}
		if back := SRGB(o); back != in {
			t.Fatalf("%v comes back as %v", in, back)
		}

		q := OKLCH{l, c, h}
		m := Gamut(q)
		if !finite3(m) || m.L < 0 || m.L > 1 || m.C < 0 {
			t.Fatalf("%+v maps to %+v, out of range", q, m)
		}
		if !math.IsNaN(c) && m.C > max(c, 0) {
			t.Fatalf("%+v maps to %+v, with more chroma", q, m)
		}
		if !inGamut(m.linear()) {
			t.Fatalf("%+v maps to %+v, outside the gamut", q, m)
		}
		out := SRGB(q)
		if out.A != 0xff {
			t.Fatalf("%+v gives %v, not opaque", q, out)
		}
		// Only a hue of an ordinary size: a hue near 1e300 is still
		// finite, but its sine has lost every digit.
		if math.Abs(m.H) > 1e6 {
			return
		}
		back := FromSRGB(out)
		if d := labDistance(m, back); d > hexTolerance {
			t.Fatalf("%+v gives %v, which is %+v, %.4f away", m, out, back, d)
		}
	})
}

// hexTolerance is the OKLab distance that rounding to 8 bits can move a
// colour. The 8-bit steps are largest near black, where the cube root of
// OKLab is steep: #010101 has L 0.0672, and an L of up to about 0.05
// rounds to #000000, since the rounding is in sRGB's encoded values, not
// in L. So the bound is that whole first step [derived]. Near black,
// gamutSlack also lets a chroma of about 0.02 count as in the gamut,
// which is below it. TestTheFirstStepFromBlackIsTheLargest checks it.
const hexTolerance = 0.068

func labDistance(x, y OKLCH) float64 {
	ax, bx := x.C*math.Cos(x.H*math.Pi/180), x.C*math.Sin(x.H*math.Pi/180)
	ay, by := y.C*math.Cos(y.H*math.Pi/180), y.C*math.Sin(y.H*math.Pi/180)
	return math.Sqrt((x.L-y.L)*(x.L-y.L) + (ax-ay)*(ax-ay) + (bx-by)*(bx-by))
}

func finite3(o OKLCH) bool {
	for _, v := range []float64{o.L, o.C, o.H} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
