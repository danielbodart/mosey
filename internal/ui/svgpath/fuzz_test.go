package svgpath

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

// FuzzParse holds Parse to its invariants on any data, as a hostile
// owner can send it in an Icon's svgPath: it never panics; it refuses
// with ErrInvalid and no path, or gives at most MaxSegments segments
// that start with a MoveTo, each of a known kind with every point finite
// and within MaxCoord; the path that it gives reads back as the same
// segments from Format; and two parses agree.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"", "M0 0", "M1 2L3 4Z", "m.5.5-1e1,2E-1", "M0 0a1 1 0 00 2 0", "M0 0A3 2 30 1 0 5 5",
		"M0 0C1 1 2 2 3 3S5 5 6 6", "M0 0Q1 1 2 0T4 0t2 0", "M1 1h2v3H0V0z", "M0 0A0 1 0 0 1 2 0",
		"M65536 -65536", "M0 0l65536 0", "M1,,2", "M1 2,", "M0 0A1 1 0 2 0 1 1", "M1e999 0",
		"M234-276q51-39 114-61.5T480-360q69 0 132 22.5T726-276Zm246-164q-59 0-99.5-40.5Z",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := Parse(s)
		if err != nil {
			if !errors.Is(err, ErrInvalid) || p != nil {
				t.Fatalf("a refusal %v with %v", err, p)
			}
			return
		}
		if len(p) == 0 || len(p) > MaxSegments || p[0].Op != MoveTo {
			t.Fatalf("%d segments, the first %v", len(p), p)
		}
		for _, seg := range p {
			if seg.Op < MoveTo || seg.Op > Close {
				t.Fatalf("a segment of kind %d", seg.Op)
			}
			for _, x := range seg.P {
				if !(math.Abs(x.X) <= MaxCoord && math.Abs(x.Y) <= MaxCoord) {
					t.Fatalf("a point %v", x)
				}
			}
		}
		again, err := parse(Format(p))
		if err != nil || !reflect.DeepEqual(p, again) {
			t.Fatalf("%q gave %v; Format gave %q, which gives %v, %v", s, p, Format(p), again, err)
		}
		if twice, _ := Parse(s); !reflect.DeepEqual(p, twice) {
			t.Fatal("two parses differ")
		}
	})
}
