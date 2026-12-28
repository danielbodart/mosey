package images

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
)

// The bounds of the cache of one window [choice: §4.1 of
// docs/plans/base-catalog-and-themes.md]. 16 pictures of a total of
// 16 Mpx hold at most 64 MiB as RGBA.
const (
	MaxCached       = 16
	MaxCachedPixels = 16 << 20
)

// ErrInvalid is a picture that this package does not decode.
var ErrInvalid = errors.New("images: not a picture that decodes")

// Decode decodes b, a picture of the media type t ("image/png" or
// "image/jpeg"), of at most maxPixels pixels. It reads the size from the
// header first (image.DecodeConfig), and decodes no pixel of a picture
// over the bound. Only t's decoder reads b, so a JPEG that says it is a
// PNG does not decode.
func Decode(t string, b []byte, maxPixels int) (image.Image, error) {
	var (
		config func([]byte) (image.Config, error)
		decode func([]byte) (image.Image, error)
	)
	switch t {
	case "image/png":
		config = func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) }
		decode = func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }
	case "image/jpeg":
		config = func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) }
		decode = func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) }
	default:
		return nil, fmt.Errorf("%w: the type %.32q", ErrInvalid, t)
	}
	cfg, err := config(b)
	if err != nil {
		return nil, fmt.Errorf("%w: the header: %v", ErrInvalid, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > int64(maxPixels) {
		return nil, fmt.Errorf("%w: %d by %d pixels, over %d", ErrInvalid, cfg.Width, cfg.Height, maxPixels)
	}
	m, err := decode(b)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	// The decoders give the size of the header; a check here costs
	// nothing and keeps the bound true if one ever does not.
	if r := m.Bounds(); r.Dx() != cfg.Width || r.Dy() != cfg.Height {
		return nil, fmt.Errorf("%w: %v is not the header's %d by %d", ErrInvalid, r, cfg.Width, cfg.Height)
	}
	return m, nil
}

// Key names a picture by its type and its bytes, so that the same
// picture in two surfaces, or in each row of a template, is decoded once.
type Key [sha256.Size]byte

// KeyOf is the key of the picture of the type t with the bytes b.
func KeyOf(t string, b []byte) Key {
	h := sha256.New()
	h.Write([]byte(t))
	h.Write([]byte{0})
	h.Write(b)
	return Key(h.Sum(nil))
}

// Cache holds the most recently used pictures, at most MaxCached of them
// and MaxCachedPixels together. A picture that does not decode is held
// too, as a nil value of 0 pixels, so that it is not decoded again in
// each frame. It is for one goroutine: each window has its own.
type Cache[V any] struct {
	entries []entry[V] // the most recently used last
	pixels  int
}

type entry[V any] struct {
	key    Key
	value  V
	ok     bool
	pixels int
}

// Get is the value of k, and makes it the most recently used. ok is
// false for a picture that did not decode; found is false when k is not
// held.
func (c *Cache[V]) Get(k Key) (v V, ok, found bool) {
	for i := range c.entries {
		if c.entries[i].key == k {
			e := c.entries[i]
			c.entries = append(append(c.entries[:i:i], c.entries[i+1:]...), e)
			return e.value, e.ok, true
		}
	}
	return v, false, false
}

// Put holds v for k, a picture of pixels pixels, or a picture that did
// not decode when ok is false. It drops the least recently used
// pictures until both bounds hold. A picture over MaxCachedPixels alone
// is not held: Decode's caller bounds it far below that.
func (c *Cache[V]) Put(k Key, v V, ok bool, pixels int) {
	if !ok {
		pixels = 0
	}
	if pixels < 0 || pixels > MaxCachedPixels {
		return
	}
	for i := range c.entries {
		if c.entries[i].key == k {
			c.pixels -= c.entries[i].pixels
			c.entries = append(c.entries[:i:i], c.entries[i+1:]...)
			break
		}
	}
	for len(c.entries) >= MaxCached || c.pixels+pixels > MaxCachedPixels {
		c.pixels -= c.entries[0].pixels
		c.entries = c.entries[1:]
	}
	c.entries = append(c.entries, entry[V]{key: k, value: v, ok: ok, pixels: pixels})
	c.pixels += pixels
}

// Len is the number of pictures held, and Pixels their pixels together.
func (c *Cache[V]) Len() int    { return len(c.entries) }
func (c *Cache[V]) Pixels() int { return c.pixels }
