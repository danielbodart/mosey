package images

import (
	"bytes"
	"image/jpeg"
	"image/png"
	"testing"
)

// FuzzDecode holds Decode to its bounds on any bytes: it gives a picture
// or an error, never both, never a panic; a picture is within the bound
// of pixels and at the size of its header, which its type's own
// DecodeConfig reads; and a second decode agrees.
func FuzzDecode(f *testing.F) {
	for _, typ := range []string{"image/png", "image/jpeg"} {
		for _, n := range []int{1, 3, 17} {
			f.Add(typ == "image/jpeg", picture(f, typ, n, n+1))
		}
	}
	f.Add(false, []byte("\x89PNG\r\n\x1a\n"))
	f.Add(true, []byte{0xff, 0xd8, 0xff, 0xd9})
	const maxPixels = 1 << 16
	f.Fuzz(func(t *testing.T, isJPEG bool, b []byte) {
		typ := "image/png"
		if isJPEG {
			typ = "image/jpeg"
		}
		m, err := Decode(typ, b, maxPixels)
		if (m == nil) == (err == nil) {
			t.Fatalf("a picture %v and an error %v", m, err)
		}
		if err != nil {
			return
		}
		r := m.Bounds()
		if r.Dx()*r.Dy() > maxPixels || r.Dx() <= 0 || r.Dy() <= 0 {
			t.Fatalf("a picture of %v, over the bound", r)
		}
		var cfgW, cfgH int
		if isJPEG {
			c, err := jpeg.DecodeConfig(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			cfgW, cfgH = c.Width, c.Height
		} else {
			c, err := png.DecodeConfig(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			cfgW, cfgH = c.Width, c.Height
		}
		if r.Dx() != cfgW || r.Dy() != cfgH {
			t.Fatalf("%v, but the header says %d by %d", r, cfgW, cfgH)
		}
		m2, err := Decode(typ, b, maxPixels)
		if err != nil || m2.Bounds() != r {
			t.Fatalf("a second decode: %v, %v", m2, err)
		}
	})
}
