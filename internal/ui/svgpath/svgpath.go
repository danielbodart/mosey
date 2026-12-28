package svgpath

import (
	"errors"
	"fmt"
	"math"
	"strconv"
)

// The bounds of one path (ui.md §15). Each is a [choice] that is open to
// discussion: a path that breaks one is refused whole.
const (
	// MaxBytes bounds the path data [choice: B11 and §7 of
	// docs/plans/base-catalog-and-themes.md, MaxSVGPath]. The longest of
	// the 59 icons of the built-in set is 474 bytes, in its own box.
	MaxBytes = 2048
	// MaxSegments bounds the segments that Parse gives, after the arcs
	// are cut into curves [choice: §7 of the same plan].
	MaxSegments = 512
	// MaxCoord bounds every number of the path data and every point that
	// Parse gives, in absolute value [choice: far beyond a 24 by 24 box
	// and the built-in set's 960 by 960 box, so no drawing needs more,
	// and well inside a float32, so the renderer's points stay finite].
	MaxCoord = 65536
)

// Op is what one segment does.
type Op uint8

const (
	// MoveTo starts a new subpath at P[0].
	MoveTo Op = iota + 1
	// LineTo draws a straight line to P[0].
	LineTo
	// QuadTo draws a quadratic Bézier curve with the control point P[0]
	// to P[1].
	QuadTo
	// CubeTo draws a cubic Bézier curve with the control points P[0] and
	// P[1] to P[2].
	CubeTo
	// Close draws a straight line back to the start of the subpath, and
	// ends it. The next segment starts there.
	Close
)

// Point is a point in the path's own coordinates.
type Point struct{ X, Y float64 }

// Segment is one segment of a path, in absolute coordinates.
type Segment struct {
	Op Op
	// P holds the points that Op uses, in the order of Op's comment.
	P [3]Point
}

// Path is a path as Parse gives it: at least one segment, the first a
// MoveTo.
type Path []Segment

// ErrInvalid is every refusal of path data.
var ErrInvalid = errors.New("svgpath: invalid path data")

// Parse reads s, SVG path data, as a Path. It refuses the whole path at
// its first error, and a path over a bound (MaxBytes, MaxSegments,
// MaxCoord). The empty path, which SVG draws as nothing, is refused too:
// an Icon with nothing to draw is a mistake.
func Parse(s string) (Path, error) {
	if len(s) > MaxBytes {
		return nil, fmt.Errorf("%w: %d bytes, over %d", ErrInvalid, len(s), MaxBytes)
	}
	return parse(s)
}

// parse is Parse without the bound on the bytes, so that the fuzz target
// can read back what Format writes: absolute numbers take more bytes than
// the relative ones that they came from.
func parse(s string) (Path, error) {
	p := parser{s: s}
	if err := p.path(); err != nil {
		return nil, fmt.Errorf("%w: %w at byte %d", ErrInvalid, err, p.i)
	}
	return p.out, nil
}

// parser reads one path. cur is the current point and start the start of
// the subpath. ctrl is the last control point of the segment before, and
// prev that segment's command in upper case, for the smooth curves S and
// T, which reflect it.
type parser struct {
	s          string
	i          int
	out        Path
	cur, start Point
	ctrl       Point
	prev       byte
}

// wsp says whether c is white space in path data [SVG 2 §9.3.9: space,
// tab, line feed, form feed and carriage return].
func wsp(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' }

func (p *parser) skipWsp() {
	for p.i < len(p.s) && wsp(p.s[p.i]) {
		p.i++
	}
}

// numberStart says whether a number can start at the parser's place.
func (p *parser) numberStart() bool {
	if p.i >= len(p.s) {
		return false
	}
	c := p.s[p.i]
	return c >= '0' && c <= '9' || c == '.' || c == '-' || c == '+'
}

// path reads the whole path data: white space, then command groups that
// start with a moveto, then white space [SVG 1.1 §8.3.9].
func (p *parser) path() error {
	p.skipWsp()
	if p.i == len(p.s) {
		return errors.New("an empty path")
	}
	if c := p.s[p.i]; c != 'M' && c != 'm' {
		return errors.New("a path that does not start with a moveto")
	}
	for {
		p.skipWsp()
		if p.i == len(p.s) {
			return nil
		}
		if err := p.command(); err != nil {
			return err
		}
	}
}

// command reads one command letter and its parameter sets: one set, or
// for every command but Z one or more, with an optional comma between
// them. A comma must be followed by another set.
func (p *parser) command() error {
	c := p.s[p.i]
	p.i++
	rel := c >= 'a' && c <= 'z'
	up := c &^ 0x20
	if up == 'Z' {
		if err := p.emit(Segment{Op: Close}); err != nil {
			return err
		}
		p.cur, p.prev = p.start, 'Z'
		return nil
	}
	if !validCommand(up) {
		return fmt.Errorf("the command %q", c)
	}
	p.skipWsp()
	for first := true; ; first = false {
		if err := p.set(up, rel, first); err != nil {
			return err
		}
		p.skipWsp()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			p.skipWsp()
			if !p.numberStart() {
				return errors.New("a comma with no parameters after it")
			}
			continue
		}
		if !p.numberStart() {
			return nil
		}
	}
}

func validCommand(up byte) bool {
	switch up {
	case 'M', 'L', 'H', 'V', 'C', 'S', 'Q', 'T', 'A':
		return true
	}
	return false
}

// set reads one parameter set of the command up and emits its segments.
// first says that it is the set right after the letter: a moveto's later
// sets are linetos [SVG 1.1 §8.3.2].
func (p *parser) set(up byte, rel, first bool) error {
	var n [7]float64
	for k := range params(up) {
		if k > 0 {
			p.sep()
		}
		var err error
		if up == 'A' && (k == 3 || k == 4) {
			n[k], err = p.flag()
		} else {
			n[k], err = p.number()
		}
		if err != nil {
			return err
		}
	}
	// at is the point (x, y), relative to the current point for a
	// lower-case command.
	at := func(x, y float64) Point {
		if rel {
			return Point{p.cur.X + x, p.cur.Y + y}
		}
		return Point{x, y}
	}
	switch up {
	case 'M':
		pt := at(n[0], n[1])
		if !first {
			return p.line(pt)
		}
		if err := p.emit(Segment{Op: MoveTo, P: [3]Point{pt}}); err != nil {
			return err
		}
		p.cur, p.start, p.prev = pt, pt, 'M'
	case 'L':
		return p.line(at(n[0], n[1]))
	case 'H':
		x := n[0]
		if rel {
			x += p.cur.X
		}
		return p.line(Point{x, p.cur.Y})
	case 'V':
		y := n[0]
		if rel {
			y += p.cur.Y
		}
		return p.line(Point{p.cur.X, y})
	case 'C':
		return p.cube(at(n[0], n[1]), at(n[2], n[3]), at(n[4], n[5]))
	case 'S':
		c1 := p.cur
		if p.prev == 'C' || p.prev == 'S' {
			c1 = mirror(p.ctrl, p.cur)
		}
		return p.cube(c1, at(n[0], n[1]), at(n[2], n[3]))
	case 'Q':
		return p.quad(at(n[0], n[1]), at(n[2], n[3]))
	case 'T':
		c := p.cur
		if p.prev == 'Q' || p.prev == 'T' {
			c = mirror(p.ctrl, p.cur)
		}
		return p.quad(c, at(n[0], n[1]))
	case 'A':
		return p.arc(n[0], n[1], n[2], n[3] != 0, n[4] != 0, at(n[5], n[6]))
	}
	return nil
}

// params is the number of parameters in one set of the command up.
func params(up byte) int {
	switch up {
	case 'H', 'V':
		return 1
	case 'M', 'L', 'T':
		return 2
	case 'S', 'Q':
		return 4
	case 'C':
		return 6
	}
	return 7 // A
}

// sep skips the optional comma and white space between two numbers of a
// set.
func (p *parser) sep() {
	p.skipWsp()
	if p.i < len(p.s) && p.s[p.i] == ',' {
		p.i++
		p.skipWsp()
	}
}

// number reads one number: an optional sign, digits with an optional
// fraction or a fraction alone, then an optional exponent with digits
// [SVG 1.1 §8.3.9]. Its absolute value is at most MaxCoord.
func (p *parser) number() (float64, error) {
	from := p.i
	digits := func() int {
		n := 0
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			n++
		}
		return n
	}
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	whole := digits()
	frac := 0
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		frac = digits()
	}
	if whole == 0 && frac == 0 {
		return 0, errors.New("no number")
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return 0, errors.New("an exponent with no digits")
		}
	}
	f, err := strconv.ParseFloat(p.s[from:p.i], 64)
	if err != nil || math.Abs(f) > MaxCoord {
		return 0, fmt.Errorf("a number %.32q beyond ±%d", p.s[from:p.i], MaxCoord)
	}
	return f, nil
}

// flag reads an arc's flag: one character, 0 or 1. Nothing needs to
// separate it from what follows [SVG 1.1 §8.3.9].
func (p *parser) flag() (float64, error) {
	if p.i < len(p.s) && (p.s[p.i] == '0' || p.s[p.i] == '1') {
		p.i++
		return float64(p.s[p.i-1] - '0'), nil
	}
	return 0, errors.New("an arc flag that is not 0 or 1")
}

// mirror is c reflected through the point at.
func mirror(c, at Point) Point { return Point{2*at.X - c.X, 2*at.Y - c.Y} }

// emit adds s, once each of its points is within MaxCoord and there is
// room for it.
func (p *parser) emit(s ...Segment) error {
	if len(p.out)+len(s) > MaxSegments {
		return fmt.Errorf("more than %d segments", MaxSegments)
	}
	for _, x := range s {
		for _, pt := range x.P {
			if !(math.Abs(pt.X) <= MaxCoord && math.Abs(pt.Y) <= MaxCoord) {
				return fmt.Errorf("a point beyond ±%d", MaxCoord)
			}
		}
	}
	p.out = append(p.out, s...)
	return nil
}

func (p *parser) line(to Point) error {
	if err := p.emit(Segment{Op: LineTo, P: [3]Point{to}}); err != nil {
		return err
	}
	p.cur, p.prev = to, 'L'
	return nil
}

func (p *parser) cube(c1, c2, to Point) error {
	if err := p.emit(Segment{Op: CubeTo, P: [3]Point{c1, c2, to}}); err != nil {
		return err
	}
	p.cur, p.ctrl, p.prev = to, c2, 'C'
	return nil
}

func (p *parser) quad(c, to Point) error {
	if err := p.emit(Segment{Op: QuadTo, P: [3]Point{c, to}}); err != nil {
		return err
	}
	p.cur, p.ctrl, p.prev = to, c, 'Q'
	return nil
}

// arc emits an elliptical arc from the current point to to as up to
// four cubic curves, one for each quarter turn or less. The radii rx and
// ry, the rotation phi in degrees and the two flags are SVG's [SVG 1.1
// §8.3.8]. The steps follow SVG 1.1 Appendix F.6.5 (from the endpoints
// to the centre) and F.6.6 (radii that are too small grow until the arc
// fits); each piece of angle d is a cubic whose controls lie at 4/3 ×
// tan(d/4) along the tangents, the usual approximation of a circular
// arc, here of the unit circle before the ellipse's scale and rotation.
func (p *parser) arc(rx, ry, phi float64, large, sweep bool, to Point) error {
	from := p.cur
	if from == to {
		// F.6.2: an arc whose ends are the same point is left out.
		p.prev = 'A'
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		// F.6.2: a radius of zero makes a straight line.
		return p.line(to)
	}
	sin, cos := math.Sincos(math.Mod(phi, 360) * math.Pi / 180)
	dx, dy := (from.X-to.X)/2, (from.Y-to.Y)/2
	x1 := cos*dx + sin*dy
	y1 := -sin*dx + cos*dy
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	coef := math.Sqrt(max(num/den, 0))
	if large == sweep {
		coef = -coef
	}
	cx1, cy1 := coef*rx*y1/ry, -coef*ry*x1/rx
	cx := cos*cx1 - sin*cy1 + (from.X+to.X)/2
	cy := sin*cx1 + cos*cy1 + (from.Y+to.Y)/2
	t1 := math.Atan2((y1-cy1)/ry, (x1-cx1)/rx)
	t2 := math.Atan2((-y1-cy1)/ry, (-x1-cx1)/rx)
	dt := t2 - t1
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := min(max(int(math.Ceil(math.Abs(dt)/(math.Pi/2)-1e-9)), 1), 4)
	d := dt / float64(n)
	k := 4.0 / 3 * math.Tan(d/4)
	// on maps a point of the unit circle onto the ellipse.
	on := func(ux, uy float64) Point {
		return Point{cx + rx*cos*ux - ry*sin*uy, cy + rx*sin*ux + ry*cos*uy}
	}
	segs := make([]Segment, 0, n)
	for i := range n {
		a, b := t1+float64(i)*d, t1+float64(i+1)*d
		sa, ca := math.Sincos(a)
		sb, cb := math.Sincos(b)
		end := on(cb, sb)
		if i == n-1 {
			end = to // the arc ends exactly where SVG says, with no drift
		}
		segs = append(segs, Segment{Op: CubeTo, P: [3]Point{on(ca-k*sa, sa+k*ca), on(cb+k*sb, sb-k*cb), end}})
	}
	for _, s := range segs {
		for _, pt := range s.P {
			if math.IsNaN(pt.X) || math.IsNaN(pt.Y) {
				return errors.New("an arc that has no shape")
			}
		}
	}
	if err := p.emit(segs...); err != nil {
		return err
	}
	p.cur, p.prev = to, 'A'
	return nil
}

// Format writes path as path data, every segment as an absolute command
// with its numbers in the shortest form that reads back as the same
// float64. Parse of the result, within MaxBytes, gives path again.
func Format(path Path) string {
	var b []byte
	num := func(v float64) {
		b = append(b, ' ')
		b = strconv.AppendFloat(b, v, 'g', -1, 64)
	}
	for i, s := range path {
		if i > 0 {
			b = append(b, ' ')
		}
		n := 0
		switch s.Op {
		case MoveTo:
			b, n = append(b, 'M'), 1
		case LineTo:
			b, n = append(b, 'L'), 1
		case QuadTo:
			b, n = append(b, 'Q'), 2
		case CubeTo:
			b, n = append(b, 'C'), 3
		case Close:
			b = append(b, 'Z')
		}
		for _, pt := range s.P[:n] {
			num(pt.X)
			num(pt.Y)
		}
	}
	return string(b)
}
