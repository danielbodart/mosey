package images

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// picture is a w by h picture of the type t, in a colour that changes
// across it.
func picture(t testing.TB, typ string, w, h int) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 0x80, A: 0xff})
		}
	}
	var b bytes.Buffer
	var err error
	switch typ {
	case "image/png":
		err = png.Encode(&b, m)
	case "image/jpeg":
		err = jpeg.Encode(&b, m, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAPNGAndAJPEGDecodeAtTheSizeOfTheirHeader(t *testing.T) {
	for _, typ := range []string{"image/png", "image/jpeg"} {
		m, err := Decode(typ, picture(t, typ, 7, 5), 35)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if r := m.Bounds(); r.Dx() != 7 || r.Dy() != 5 {
			t.Errorf("%s: %v", typ, r)
		}
	}
}

func TestAPictureOverTheBoundOfPixelsIsNotDecoded(t *testing.T) {
	if _, err := Decode("image/png", picture(t, "image/png", 7, 5), 34); !errors.Is(err, ErrInvalid) {
		t.Errorf("a picture of 35 pixels with a bound of 34: %v", err)
	}
}

func TestOnlyTheDecoderOfItsTypeReadsAPicture(t *testing.T) {
	for typ, b := range map[string][]byte{
		"image/png":  picture(t, "image/jpeg", 4, 4),
		"image/jpeg": picture(t, "image/png", 4, 4),
		"image/gif":  picture(t, "image/png", 4, 4),
	} {
		if _, err := Decode(typ, b, 1<<20); !errors.Is(err, ErrInvalid) {
			t.Errorf("another type as %s: %v", typ, err)
		}
	}
}

func TestAPictureWhosePixelsAreCutDoesNotDecode(t *testing.T) {
	b := picture(t, "image/png", 16, 16)
	if _, err := Decode("image/png", b[:len(b)-20], 1<<20); !errors.Is(err, ErrInvalid) {
		t.Errorf("a cut PNG: %v", err)
	}
}

func TestTheCacheDropsTheLeastRecentlyUsedAtEachBound(t *testing.T) {
	var c Cache[int]
	key := func(i int) Key { return KeyOf("image/png", []byte{byte(i)}) }
	for i := range MaxCached {
		c.Put(key(i), i, true, 1)
	}
	c.Get(key(0))
	c.Put(key(MaxCached), MaxCached, true, 1)
	if _, _, found := c.Get(key(1)); found {
		t.Error("the least recently used picture stays over MaxCached")
	}
	if _, _, found := c.Get(key(0)); !found {
		t.Error("a picture that was used went")
	}
	if c.Len() != MaxCached {
		t.Errorf("%d pictures", c.Len())
	}

	c.Put(key(100), 100, true, MaxCachedPixels-1)
	if c.Pixels() > MaxCachedPixels {
		t.Errorf("%d pixels, over MaxCachedPixels", c.Pixels())
	}
	if v, ok, found := c.Get(key(100)); !found || !ok || v != 100 {
		t.Error("the large picture is not held")
	}
	c.Put(key(101), 101, true, MaxCachedPixels+1)
	if _, _, found := c.Get(key(101)); found {
		t.Error("a picture over MaxCachedPixels alone is held")
	}
}

func TestTheCacheHoldsAPictureThatDidNotDecodeAtNoPixels(t *testing.T) {
	var c Cache[*int]
	k := KeyOf("image/png", []byte("x"))
	c.Put(k, nil, false, 1<<20)
	if _, ok, found := c.Get(k); !found || ok {
		t.Errorf("ok %v, found %v", ok, found)
	}
	if c.Pixels() != 0 {
		t.Errorf("%d pixels", c.Pixels())
	}
}

func TestTheSamePictureOfAnotherTypeHasAnotherKey(t *testing.T) {
	if KeyOf("image/png", []byte("a")) == KeyOf("image/jpeg", []byte("a")) {
		t.Error("one key for two types")
	}
}
