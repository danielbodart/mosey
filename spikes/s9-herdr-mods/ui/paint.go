package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// Painter draws a laid-out tree with Gio and measures text for Layout.
type Painter struct {
	Shaper *text.Shaper
	// Scale is pixels per dp.
	Scale float32
	// Assets is the folder svg() and image() paths are relative to:
	// herdr-app's defaults, read at run time.
	Assets string
	// Hover is the node under the pointer.
	Hover *Node
	Now   time.Time

	mu    sync.Mutex
	icons map[string]paint.ImageOp
	// sizes is the text cache for Text: shaping is the slow part.
	sizes map[sizeKey][2]float32
	// inked counts each rasterised icon's visible pixels, for tests.
	inked map[string]int
}

type sizeKey struct {
	s      string
	size   float32
	weight int
	maxW   float32
	wrap   bool
}

// NewPainter uses the Go fonts: herdr uses the system's UI font, which a
// spike need not find.
func NewPainter(assets string, scale float32) *Painter {
	return &Painter{
		Shaper: text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection())),
		Scale:  scale,
		Assets: assets,
		icons:  map[string]paint.ImageOp{},
		sizes:  map[sizeKey][2]float32{},
		inked:  map[string]int{},
	}
}

func (p *Painter) gtx(ops *op.Ops, maxW float32) layout.Context {
	w := int(math.Ceil(float64(maxW * p.Scale)))
	if maxW >= inf/2 {
		w = 1 << 24
	}
	return layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: p.Scale, PxPerSp: p.Scale},
		Constraints: layout.Constraints{Max: image.Pt(w, 1<<24)},
	}
}

func label(wrap bool) widget.Label {
	l := widget.Label{}
	if !wrap {
		l.MaxLines = 1
		l.Truncator = "…"
	}
	return l
}

// Text is Measurer's.
func (p *Painter) Text(s string, size float32, weight int, maxW float32, wrap bool) (float32, float32) {
	k := sizeKey{s, size, weight, maxW, wrap}
	if !wrap {
		k.maxW = inf
		maxW = inf
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.sizes[k]; ok {
		return v[0], v[1]
	}
	ops := new(op.Ops)
	d := label(wrap).Layout(p.gtx(ops, maxW), p.Shaper, fontOf(weight), unit.Sp(size), s, op.CallOp{})
	v := [2]float32{float32(d.Size.X) / p.Scale, float32(d.Size.Y) / p.Scale}
	p.sizes[k] = v
	return v[0], v[1]
}

func fontOf(weight int) font.Font {
	if weight == 0 {
		weight = 400
	}
	return font.Font{Weight: font.Weight(weight - 400)}
}

func (p *Painter) px(v float32) int { return int(math.Round(float64(v * p.Scale))) }

func (p *Painter) rect(n *Node) image.Rectangle {
	return image.Rect(p.px(n.X), p.px(n.Y), p.px(n.X+n.W), p.px(n.Y+n.H))
}

// Paint draws n and everything below it.
func (p *Painter) Paint(ops *op.Ops, n *Node, ts TextStyle) {
	s := &n.S
	if n == p.Hover && len(n.Hover) > 0 {
		hs := n.S
		for _, f := range n.Hover {
			f(&hs)
		}
		s = &hs
	}
	ts = ts.Inherit(s)
	r := p.rect(n)
	rr := clip.RRect{Rect: r, NW: p.px(s.Radius[0]), NE: p.px(s.Radius[1]), SE: p.px(s.Radius[2]), SW: p.px(s.Radius[3])}
	if s.Bg != nil && s.Bg.A > 0 {
		paint.FillShape(ops, *s.Bg, rr.Op(ops))
	}
	if s.BorderColor != nil {
		p.border(ops, r, rr, s)
	}
	if s.SpinMS > 0 {
		// One turn every SpinMS: drawn at the angle of the frame's time.
		a := float32(math.Mod(float64(p.Now.UnixMilli()), float64(s.SpinMS))/float64(s.SpinMS)) * 2 * math.Pi
		c := f32.Pt(float32(r.Min.X+r.Max.X)/2, float32(r.Min.Y+r.Max.Y)/2)
		defer op.Affine(f32.AffineId().Rotate(c, a)).Push(ops).Pop()
	}
	switch n.Kind {
	case Text:
		p.text(ops, n, r, ts)
		return
	case SVG, Image:
		p.icon(ops, n, r, ts)
		return
	}
	if s.OverflowX != Visible || s.OverflowY != Visible || s.Ellipsis {
		defer rr.Push(ops).Pop()
	}
	for _, k := range n.Kids {
		p.Paint(ops, k, ts)
	}
}

func (p *Painter) border(ops *op.Ops, r image.Rectangle, rr clip.RRect, s *Style) {
	b := s.Border
	c := *s.BorderColor
	if b[0] == b[1] && b[1] == b[2] && b[2] == b[3] {
		if b[0] <= 0 {
			return
		}
		w := float32(p.px(b[0]))
		if w < 1 {
			w = 1
		}
		// A stroke is centred on its path: inset by half its width.
		h := int(w / 2)
		in := rr
		in.Rect = r.Inset(h)
		paint.FillShape(ops, c, clip.Stroke{Path: in.Path(ops), Width: w}.Op())
		return
	}
	// Sides of different widths: straight strips, corners not rounded.
	side := func(rect image.Rectangle) { paint.FillShape(ops, c, clip.Rect(rect).Op()) }
	if b[0] > 0 {
		side(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+max(1, p.px(b[0]))))
	}
	if b[2] > 0 {
		side(image.Rect(r.Min.X, r.Max.Y-max(1, p.px(b[2])), r.Max.X, r.Max.Y))
	}
	if b[3] > 0 {
		side(image.Rect(r.Min.X, r.Min.Y, r.Min.X+max(1, p.px(b[3])), r.Max.Y))
	}
	if b[1] > 0 {
		side(image.Rect(r.Max.X-max(1, p.px(b[1])), r.Min.Y, r.Max.X, r.Max.Y))
	}
}

func (p *Painter) text(ops *op.Ops, n *Node, r image.Rectangle, ts TextStyle) {
	wrap := !ts.NoWrap && !ts.Ellipsis
	defer op.Offset(r.Min).Push(ops).Pop()
	gtx := p.gtx(ops, n.W)
	gtx.Constraints.Min.X = r.Dx()
	gtx.Constraints.Max.X = r.Dx()
	l := label(wrap)
	switch ts.Align {
	case Center:
		l.Alignment = text.Middle
	case End:
		l.Alignment = text.End
	}
	m := op.Record(ops)
	paint.ColorOp{Color: ts.Color}.Add(ops)
	mat := m.Stop()
	l.Layout(gtx, p.Shaper, fontOf(ts.Weight), unit.Sp(ts.Size), n.Text, mat)
}

func (p *Painter) icon(ops *op.Ops, n *Node, r image.Rectangle, ts TextStyle) {
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	tint := ""
	if n.Kind == SVG {
		tint = hex(ts.Color)
	}
	img, ok := p.load(n.Path, tint, r.Dx(), r.Dy())
	if !ok {
		return
	}
	defer op.Offset(r.Min).Push(ops).Pop()
	img.Add(ops)
	paint.PaintOp{}.Add(ops)
}

var emSize = regexp.MustCompile(` (?:width|height)="[0-9.]+em"`)

var urlPaint = regexp.MustCompile(`="url\(#[^)]*\)"`)

func parseHex(s string) (color.NRGBA, bool) {
	var c color.NRGBA
	if len(s) != 7 {
		return c, false
	}
	_, err := fmt.Sscanf(s, "#%02x%02x%02x", &c.R, &c.G, &c.B)
	c.A = 255
	return c, err == nil
}

func hex(c color.NRGBA) string {
	const d = "0123456789abcdef"
	b := []byte{'#', d[c.R>>4], d[c.R&15], d[c.G>>4], d[c.G&15], d[c.B>>4], d[c.B&15]}
	return string(b)
}

// load rasterises an SVG at w x h pixels. svg() icons are drawn in the
// text colour: their currentColor becomes it, as GPUI tints a monochrome
// SVG. image() keeps the file's colours. Raster images are not needed by
// these mods.
func (p *Painter) load(path, tint string, w, h int) (paint.ImageOp, bool) {
	key := fmt.Sprintf("%s|%s|%dx%d", path, tint, w, h)
	p.mu.Lock()
	defer p.mu.Unlock()
	if img, ok := p.icons[key]; ok {
		return img, img.Size().X > 0
	}
	data, err := os.ReadFile(filepath.Join(p.Assets, path))
	if err != nil || !strings.HasSuffix(path, ".svg") {
		p.icons[key] = paint.ImageOp{}
		return paint.ImageOp{}, false
	}
	// oksvg reads neither currentColor nor a url(#gradient) paint. A
	// tinted icon is recoloured below anyway; a gradient becomes grey.
	data = bytes.ReplaceAll(data, []byte("currentColor"), []byte("#000000"))
	// Nor a size in em: the lobe-icons set says width="1em".
	data = emSize.ReplaceAll(data, nil)
	data = spellArcs(data)
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		data = urlPaint.ReplaceAll(data, []byte(`="#888888"`))
		icon, err = oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	}
	if err != nil {
		p.icons[key] = paint.ImageOp{}
		return paint.ImageOp{}, false
	}
	icon.SetTarget(0, 0, float64(w), float64(h))
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	sc := rasterx.NewScannerGV(w, h, rgba, rgba.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, sc), 1)
	if tint != "" {
		// svg() is a mask: GPUI paints its alpha in the text colour,
		// whatever colours the file names.
		c, _ := parseHex(tint)
		for i := 0; i < len(rgba.Pix); i += 4 {
			a := uint32(rgba.Pix[i+3])
			rgba.Pix[i] = uint8(uint32(c.R) * a / 255)
			rgba.Pix[i+1] = uint8(uint32(c.G) * a / 255)
			rgba.Pix[i+2] = uint8(uint32(c.B) * a / 255)
		}
	}
	ink := 0
	for i := 3; i < len(rgba.Pix); i += 4 {
		if rgba.Pix[i] > 0 {
			ink++
		}
	}
	p.inked[fmt.Sprintf("%s|%d", path, w)] = ink
	img := paint.NewImageOp(rgba)
	p.icons[key] = img
	return img, true
}

// HitTest is the path from root to the deepest node whose box holds (x, y),
// deepest first.
func HitTest(root *Node, x, y float32) []*Node {
	var path []*Node
	var walk func(n *Node) bool
	walk = func(n *Node) bool {
		if x < n.X || y < n.Y || x >= n.X+n.W || y >= n.Y+n.H {
			return false
		}
		for i := len(n.Kids) - 1; i >= 0; i-- {
			if walk(n.Kids[i]) {
				break
			}
		}
		path = append(path, n)
		return true
	}
	walk(root)
	return path
}
