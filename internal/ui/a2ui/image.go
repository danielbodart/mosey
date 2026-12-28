package a2ui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
)

// The bounds of an Image's picture (ui.md §15, B2 and §3.5 of
// docs/plans/base-catalog-and-themes.md). Each is a [choice] that is open
// to discussion. A picture's bytes do not count in Size, so MaxSurface
// stays the bound of the rest of a surface; these bound the pictures.
const (
	// MaxImageBytes bounds one picture's bytes, decoded from its base64
	// [choice].
	MaxImageBytes = 49_152
	// MaxSurfaceImageBytes bounds the bytes of all the pictures of one
	// surface together [choice].
	MaxSurfaceImageBytes = 65_536
	// MaxImages bounds the Images of one surface that hold a picture
	// [choice].
	MaxImages = 4
	// MaxImagePixels bounds one picture's width times its height, from
	// its header, before any pixel is decoded [choice: 4 MiB as RGBA].
	MaxImagePixels = 1_048_576
)

// imageTypes are the media types of a picture, by their place on the
// wire (ui.md §4.2): PNG and JPEG (B2). The set is open: a later release
// can append a type, which this build does not know (ErrUnknown).
var imageTypes = []string{"image/png", "image/jpeg"}

// dataPrefix is the start of a data: URL of the type t with base64 data
// [RFC 2397 §3].
func dataPrefix(t string) string { return "data:" + t + ";base64," }

// MaxDataURL bounds an Image's url in a JSON line: the longest prefix
// and the base64 of MaxImageBytes, 65,559 bytes [derived]. Only the url
// of a component may be longer than tlv.MaxString (json.go).
var MaxDataURL = len(dataPrefix("image/jpeg")) + base64.StdEncoding.EncodedLen(MaxImageBytes)

// Image is the picture of an Image: its media type and its bytes, from a
// data: URL (B2), and its size in pixels, from its header. Only the
// header is checked: the client decodes the pixels where it draws them,
// and draws nothing for a picture that does not decode.
type Image struct {
	Type          string
	Data          []byte
	Width, Height int
}

func (m *Image) equal(o *Image) bool {
	if m == nil || o == nil {
		return m == o
	}
	return m.Type == o.Type && bytes.Equal(m.Data, o.Data)
}

// DataURL is the picture as the data: URL that it came from.
func (m *Image) DataURL() string {
	return dataPrefix(m.Type) + base64.StdEncoding.EncodeToString(m.Data)
}

var errImage = errors.New("not a picture that an Image takes")

// readDataURL reads an Image's url: exactly "data:image/png;base64," or
// "data:image/jpeg;base64,", then base64 in its standard alphabet with
// its padding and no white space [RFC 4648 §4], of at most MaxImageBytes
// bytes. moseygui fetches nothing, so no other URL is taken (B2).
func readDataURL(s string) (*Image, error) {
	for _, t := range imageTypes {
		rest, ok := strings.CutPrefix(s, dataPrefix(t))
		if !ok {
			continue
		}
		if len(rest) > base64.StdEncoding.EncodedLen(MaxImageBytes) {
			return nil, fmt.Errorf("%w: a picture of more than %d bytes", errImage, MaxImageBytes)
		}
		// The decoder skips CR and LF, also when it is strict; a data:
		// URL has no white space, so one form of the bytes is the only
		// form (agreeWithJSON).
		if strings.ContainsAny(rest, "\r\n") {
			return nil, fmt.Errorf("%w: base64 with a line break", errImage)
		}
		b, err := base64.StdEncoding.Strict().DecodeString(rest)
		if err != nil {
			return nil, fmt.Errorf("%w: base64 that does not decode", errImage)
		}
		return checkImage(t, b)
	}
	return nil, fmt.Errorf("%w: only a data: URL of a PNG or a JPEG picture, in base64, is taken", errImage)
}

// checkImage holds b to the header of its type t, which only that type's
// decoder reads: a JPEG named as a PNG is refused. It reads the size
// from the header, before any pixel (image.DecodeConfig), and holds it
// to MaxImagePixels. b is at most MaxImageBytes.
func checkImage(t string, b []byte) (*Image, error) {
	if len(b) == 0 || len(b) > MaxImageBytes {
		return nil, fmt.Errorf("%w: a picture of %d bytes, not 1 to %d", errImage, len(b), MaxImageBytes)
	}
	var (
		cfg image.Config
		err error
	)
	switch t {
	case "image/png":
		cfg, err = png.DecodeConfig(bytes.NewReader(b))
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(b))
	default:
		err = errors.New("an unknown type")
	}
	if err != nil {
		return nil, fmt.Errorf("%w: a header that is not a %s's", errImage, t)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return nil, fmt.Errorf("%w: %d by %d pixels, over %d", errImage, cfg.Width, cfg.Height, MaxImagePixels)
	}
	return &Image{Type: t, Data: b, Width: cfg.Width, Height: cfg.Height}, nil
}

// ImageSize is the bytes of all the pictures of s together, which
// MaxSurfaceImageBytes bounds; Size leaves them out (ui.md §4.3).
func (s *Surface) ImageSize() int {
	_, size := s.images()
	return size
}

// images is the number of pictures in s, and their bytes together.
func (s *Surface) images() (n, size int) {
	for _, c := range s.Components {
		for _, p := range c.Props {
			if p.Image != nil {
				n++
				size += len(p.Image.Data)
			}
		}
	}
	return n, size
}

// checkImages holds the pictures of s to MaxImages and
// MaxSurfaceImageBytes (ui.md §15).
func (s *Surface) checkImages() error {
	if n, size := s.images(); n > MaxImages || size > MaxSurfaceImageBytes {
		return fmt.Errorf("%w: %d pictures of %d bytes, over %d pictures or %d bytes", errModel, n, size, MaxImages, MaxSurfaceImageBytes)
	}
	return nil
}
