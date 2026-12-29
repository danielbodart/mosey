package oklch

import (
	"image/color"
	"math"
)

// OKLCH is a colour in the OKLCH space: lightness L (0 to 1), chroma C
// and hue H in degrees. It is OKLab in polar form (doc.go).
type OKLCH struct{ L, C, H float64 }

// MaxChroma is the end of the ColorPicker's chroma slider. CSS Color 4
// takes 0.4 as 100% of an oklch() chroma (§9.4), and no sRGB colour has
// a chroma above about 0.33, so the range holds every sRGB colour.
const MaxChroma = 0.4

// FromSRGB converts an 8-bit sRGB colour to OKLCH. It ignores alpha.
func FromSRGB(c color.NRGBA) OKLCH {
	L, a, b := linearToOKLab(toLinear(c.R), toLinear(c.G), toLinear(c.B))
	h := math.Atan2(b, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return OKLCH{L: L, C: math.Hypot(a, b), H: h}
}

// SRGB converts o to an opaque 8-bit sRGB colour. A colour outside the
// sRGB gamut is gamut mapped first (Gamut).
func SRGB(o OKLCH) color.NRGBA {
	r, g, b := Gamut(o).linear()
	return color.NRGBA{R: fromLinear(r), G: fromLinear(g), B: fromLinear(b), A: 0xff}
}

// Gamut is o held to the sRGB gamut. The lightness is held to 0 to 1 and
// the chroma to at least 0. A colour outside the gamut then keeps its
// lightness and hue, and loses chroma until it fits: the chroma search
// of CSS Color 4's "CSS Gamut Mapping to an RGB Destination" (§14.2), with no
// "just noticeable difference" step (doc.go). A part that is not a finite
// number reads as 0, so the result is always finite. The hue is kept as
// it is: it can be outside 0 to 360, which means the same hue.
func Gamut(o OKLCH) OKLCH {
	o.L = min(max(finite(o.L), 0), 1)
	o.C = max(finite(o.C), 0)
	o.H = finite(o.H)
	if inGamut(o.linear()) {
		return o
	}
	lo, hi := 0.0, o.C
	// 40 halvings take the chroma error far below one 8-bit step.
	for range 40 {
		mid := (lo + hi) / 2
		if inGamut(OKLCH{o.L, mid, o.H}.linear()) {
			lo = mid
		} else {
			hi = mid
		}
	}
	o.C = lo
	return o
}

// finite is v, or 0 when v is NaN or an infinity. min and max pass a NaN
// on, so a NaN must go before them.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (o OKLCH) linear() (r, g, b float64) {
	h := o.H * math.Pi / 180
	return okLabToLinear(o.L, o.C*math.Cos(h), o.C*math.Sin(h))
}

// gamutSlack lets float rounding count as in the gamut. 1e-6 is far below
// one 8-bit step (1/255), so it changes no output colour.
const gamutSlack = 1e-6

func inGamut(r, g, b float64) bool {
	in := func(v float64) bool { return v >= -gamutSlack && v <= 1+gamutSlack }
	return in(r) && in(g) && in(b)
}

// linearToOKLab is Ottosson's linear_srgb_to_oklab.
func linearToOKLab(r, g, b float64) (L, A, B float64) {
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

// okLabToLinear is Ottosson's oklab_to_linear_srgb.
func okLabToLinear(L, A, B float64) (r, g, b float64) {
	l := L + 0.3963377774*A + 0.2158037573*B
	m := L - 0.1055613458*A - 0.0638541728*B
	s := L - 0.0894841775*A - 1.2914855480*B
	l, m, s = l*l*l, m*m*m, s*s*s
	return +4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

// toLinear and fromLinear are the sRGB transfer function and its inverse,
// from IEC 61966-2-1.
func toLinear(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func fromLinear(c float64) uint8 {
	c = min(max(c, 0), 1)
	if c <= 0.0031308 {
		c *= 12.92
	} else {
		c = 1.055*math.Pow(c, 1/2.4) - 0.055
	}
	return uint8(math.Round(c * 255))
}
