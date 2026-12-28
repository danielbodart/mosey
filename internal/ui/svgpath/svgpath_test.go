package svgpath

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) Path {
	t.Helper()
	p, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return p
}

func pt(x, y float64) Point { return Point{x, y} }

// Every command, in upper and lower case, gives absolute segments of the
// four kinds and a close [SVG 1.1 §8.3].
func TestEveryCommandGivesAbsoluteSegments(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Path
	}{
		{"M1 2L3 4", Path{{Op: MoveTo, P: [3]Point{pt(1, 2)}}, {Op: LineTo, P: [3]Point{pt(3, 4)}}}},
		{"m1 2l3 4", Path{{Op: MoveTo, P: [3]Point{pt(1, 2)}}, {Op: LineTo, P: [3]Point{pt(4, 6)}}}},
		{"M1 2 3 4", Path{{Op: MoveTo, P: [3]Point{pt(1, 2)}}, {Op: LineTo, P: [3]Point{pt(3, 4)}}}},
		{"m1 2 3 4", Path{{Op: MoveTo, P: [3]Point{pt(1, 2)}}, {Op: LineTo, P: [3]Point{pt(4, 6)}}}},
		{"M1 2H5V7h-1v-1", Path{{Op: MoveTo, P: [3]Point{pt(1, 2)}}, {Op: LineTo, P: [3]Point{pt(5, 2)}},
			{Op: LineTo, P: [3]Point{pt(5, 7)}}, {Op: LineTo, P: [3]Point{pt(4, 7)}}, {Op: LineTo, P: [3]Point{pt(4, 6)}}}},
		{"M0 0C1 1 2 2 3 3S5 5 6 6", Path{{Op: MoveTo}, {Op: CubeTo, P: [3]Point{pt(1, 1), pt(2, 2), pt(3, 3)}},
			{Op: CubeTo, P: [3]Point{pt(4, 4), pt(5, 5), pt(6, 6)}}}},
		{"M0 0s1 1 2 0", Path{{Op: MoveTo}, {Op: CubeTo, P: [3]Point{pt(0, 0), pt(1, 1), pt(2, 0)}}}},
		{"M0 0Q1 1 2 0T4 0", Path{{Op: MoveTo}, {Op: QuadTo, P: [3]Point{pt(1, 1), pt(2, 0)}},
			{Op: QuadTo, P: [3]Point{pt(3, -1), pt(4, 0)}}}},
		{"M0 0q1 1 2 0t2 0", Path{{Op: MoveTo}, {Op: QuadTo, P: [3]Point{pt(1, 1), pt(2, 0)}},
			{Op: QuadTo, P: [3]Point{pt(3, -1), pt(4, 0)}}}},
		{"M0 0T2 0", Path{{Op: MoveTo}, {Op: QuadTo, P: [3]Point{pt(0, 0), pt(2, 0)}}}},
		{"M1 1h2z l1 1", Path{{Op: MoveTo, P: [3]Point{pt(1, 1)}}, {Op: LineTo, P: [3]Point{pt(3, 1)}},
			{Op: Close}, {Op: LineTo, P: [3]Point{pt(2, 2)}}}},
	} {
		if got := mustParse(t, c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// Numbers follow SVG's grammar: they need no separator where a sign or a
// second point ends the one before, and an arc's flags need none at all
// [SVG 1.1 §8.3.9].
func TestNumbersNeedNoSeparatorWhereTheGrammarEndsThem(t *testing.T) {
	got := mustParse(t, "M.5.5-1e1,2E-1")
	want := Path{{Op: MoveTo, P: [3]Point{pt(.5, .5)}}, {Op: LineTo, P: [3]Point{pt(-10, .2)}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	a := mustParse(t, "M0 0a1 1 0 00 2 0")
	b := mustParse(t, "M0 0 a 1,1 0 0,0 2,0")
	if !reflect.DeepEqual(a, b) {
		t.Errorf("flags with no separator: %v, with one: %v", a, b)
	}
}

// An arc becomes cubic curves that end exactly at the arc's end; a half
// circle of radius 1 takes two, each with its controls 4/3 × tan(π/8)
// along the tangents, and stays on the circle at its middle.
func TestAnArcBecomesCurvesOnItsEllipse(t *testing.T) {
	p := mustParse(t, "M0 0A1 1 0 0 1 2 0")
	if len(p) != 3 || p[1].Op != CubeTo || p[2].Op != CubeTo {
		t.Fatalf("a half circle = %v", p)
	}
	if p[2].P[2] != pt(2, 0) {
		t.Errorf("the arc ends at %v", p[2].P[2])
	}
	mid := p[1].P[2]
	if math.Abs(mid.X-1) > 1e-12 || math.Abs(math.Abs(mid.Y)-1) > 1e-12 {
		t.Errorf("the half circle's middle is %v", mid)
	}
	// sweep 1 goes the positive way of the angle, which is down in SVG's
	// y-down coordinates: through (1, -1).
	if mid.Y > 0 {
		t.Errorf("sweep 1 went through %v", mid)
	}
	k := 4.0 / 3 * math.Tan(math.Pi/8)
	if c := p[1].P[0]; math.Abs(c.X-0) > 1e-12 || math.Abs(c.Y+k) > 1e-12 {
		t.Errorf("the first control is %v, want (0, %v)", c, -k)
	}
	// A radius of zero is a line; ends that are the same point give no
	// segment; radii too small grow until the arc fits (F.6.2, F.6.6).
	if l := mustParse(t, "M0 0A0 1 0 0 1 2 0"); len(l) != 2 || l[1].Op != LineTo {
		t.Errorf("a radius of zero: %v", l)
	}
	if l := mustParse(t, "M1 1A1 1 0 0 1 1 1"); len(l) != 1 {
		t.Errorf("an arc to its own start: %v", l)
	}
	if l := mustParse(t, "M0 0A.1 .1 0 0 1 2 0"); len(l) != 3 || math.Abs(l[1].P[2].X-1) > 1e-12 {
		t.Errorf("radii too small: %v", l)
	}
	// A large arc of a full turn's worth takes four.
	if l := mustParse(t, "M0 0A1 1 0 1 1 0.001 0"); len(l) != 5 {
		t.Errorf("an almost full circle took %d segments", len(l)-1)
	}
}

// What SVG's grammar does not take is refused whole, with no partial
// path (doc.go).
func TestAPathOutsideTheGrammarIsRefusedWhole(t *testing.T) {
	for _, s := range []string{
		"", "   ", "L1 2", "1 2", "M", "M1", "M1 2 3", "M1,,2", "M,1 2", "M1 2,", "M1 2L", "M1 2X3 4",
		"M1e 2", "M1e+ 2", "M. 2", "M- 2", "M1 2Z3 4", "M0 0A1 1 0 2 0 1 1", "M0 0A1 1 0 0", "M1 2\x00",
		"M1 2 l1 2,", "M nan 1", "M inf 1", "M0x1 0",
	} {
		if p, err := Parse(s); !errors.Is(err, ErrInvalid) || p != nil {
			t.Errorf("Parse(%q) = %v, %v: want a refusal", s, p, err)
		}
	}
}

// The bounds: MaxBytes of data, MaxSegments segments after the arcs are
// cut, and MaxCoord for every number and every point.
func TestThePathsBoundsHold(t *testing.T) {
	long := "M0 0" + strings.Repeat(" ", MaxBytes-4)
	if _, err := Parse(long); err != nil {
		t.Errorf("%d bytes: %v", len(long), err)
	}
	if _, err := Parse(long + " "); !errors.Is(err, ErrInvalid) {
		t.Errorf("%d bytes: %v, want a refusal", len(long)+1, err)
	}
	segs := "M0 0" + strings.Repeat("h1", MaxSegments-1)
	if _, err := Parse(segs); err != nil {
		t.Errorf("%d segments: %v", MaxSegments, err)
	}
	if _, err := Parse(segs + "h1"); !errors.Is(err, ErrInvalid) {
		t.Errorf("%d segments: %v, want a refusal", MaxSegments+1, err)
	}
	// Each arc of a quarter turn or more takes its own curves.
	arcs := "M0 0" + strings.Repeat("a1 1 0 1 1 0 .001a1 1 0 1 1 0 -.001", MaxSegments/8)
	if _, err := Parse(arcs); !errors.Is(err, ErrInvalid) {
		t.Errorf("%d full circles: %v, want a refusal", MaxSegments/4, err)
	}
	for _, s := range []string{"M65537 0", "M0 0l65536 0l1 0", "M0 0h1e9", "M0 0A1e6 1 0 0 1 1 0"} {
		if _, err := Parse(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q): %v, want a refusal", s, err)
		}
	}
	if _, err := Parse("M65536 -65536"); err != nil {
		t.Errorf("a point at the bound: %v", err)
	}
}

// Format writes what Parse reads back as the same segments.
func TestFormatReadsBackAsTheSamePath(t *testing.T) {
	for _, s := range []string{"M1 2L3 4", "m.1.2q1 1 2 0t2 0z", "M0 0A3 2 30 1 0 5 5", "M1e-7 3C1 1 2 2 3 3ZM4 4"} {
		p := mustParse(t, s)
		if again := mustParse(t, Format(p)); !reflect.DeepEqual(p, again) {
			t.Errorf("%q: %v, then %v from %q", s, p, again, Format(p))
		}
	}
}
