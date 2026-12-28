package a2ui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// picture is a w by h picture of the type t, made longer to at least n
// bytes after its end, which its header and DecodeConfig do not read.
func picture(tb testing.TB, t string, w, h, n int) []byte {
	tb.Helper()
	m := image.NewGray(image.Rect(0, 0, w, h))
	var b bytes.Buffer
	var err error
	switch t {
	case "image/png":
		err = png.Encode(&b, m)
	case "image/jpeg":
		err = jpeg.Encode(&b, m, nil)
	}
	if err != nil {
		tb.Fatal(err)
	}
	for b.Len() < n {
		b.WriteByte(0)
	}
	return b.Bytes()
}

func dataURL(t string, b []byte) string {
	return "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func imageOf(id, url string) string {
	return `{"id":"` + id + `","component":"Image","url":"` + url + `"}`
}

// A PNG and a JPEG in a data: URL read from JSON with their size from
// their header, cross the wire and read back as the same surface; the
// JSON form is the same data: URL (ui.md §4.2, §5.3, B2).
func TestAPictureInADataURLCrossesTheJSONAndTheWire(t *testing.T) {
	png1, jpg := picture(t, "image/png", 3, 2, 0), picture(t, "image/jpeg", 5, 4, 0)
	line := create(column("root", "a", "b"),
		`{"id":"a","component":"Image","url":"`+dataURL("image/png", png1)+`","description":"a dot","fit":"cover","variant":"avatar"}`,
		imageOf("b", dataURL("image/jpeg", jpg)))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	p, _ := s.Components["a"].Prop(1)
	if m := p.Image; m == nil || m.Type != "image/png" || !bytes.Equal(m.Data, png1) || m.Width != 3 || m.Height != 2 {
		t.Errorf("the PNG reads as %+v", m)
	}
	if p, _ := s.Components["b"].Prop(1); p.Image == nil || p.Image.Type != "image/jpeg" || p.Image.Width != 5 || p.Image.Height != 4 {
		t.Errorf("the JPEG reads as %+v", p.Image)
	}
	if got, want := s.ImageSize(), len(png1)+len(jpg); got != want {
		t.Errorf("ImageSize is %d, want %d", got, want)
	}
}

// Size leaves the bytes of the pictures out, and only them: MaxSurface
// still bounds the rest of the surface (§3.5 of
// docs/plans/base-catalog-and-themes.md). The lengths in front of the
// bytes still count, so a larger picture adds only their longer varints.
func TestSizeLeavesOutOnlyThePicturesBytes(t *testing.T) {
	small := surfaceOf(t, 1, create(imageOf("root", dataURL("image/png", picture(t, "image/png", 1, 1, 0)))))
	large := surfaceOf(t, 1, create(imageOf("root", dataURL("image/png", picture(t, "image/png", 1, 1, 40_000)))))
	if d := large.Size() - small.Size(); d < 0 || d > 8 {
		t.Errorf("Size is %d with a small picture and %d with a large one", small.Size(), large.Size())
	}
	if n := len(large.appendOwned(nil)); n != large.Size()+large.ImageSize() {
		t.Errorf("the record body is %d, not Size %d and ImageSize %d", n, large.Size(), large.ImageSize())
	}
}

// Each bound of a picture holds at its value, and one past it is
// refused, from JSON and from the wire (ui.md §15).
func TestThePictureBoundsHoldAtTheirValue(t *testing.T) {
	at := picture(t, "image/png", 1, 1, MaxImageBytes)
	if _, err := check(t, create(imageOf("root", dataURL("image/png", at))), Remote); err != nil {
		t.Errorf("a picture of MaxImageBytes: %v", err)
	}
	over := picture(t, "image/png", 1, 1, MaxImageBytes+1)
	if _, err := check(t, create(imageOf("root", dataURL("image/png", over))), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a picture over MaxImageBytes: %v", err)
	}
	if _, err := check(t, create(imageOf("root", dataURL("image/png", picture(t, "image/png", 1024, 1024, 0)))), Remote); err != nil {
		t.Errorf("a picture of MaxImagePixels: %v", err)
	}
	if _, err := check(t, create(imageOf("root", dataURL("image/png", picture(t, "image/png", 1025, 1024, 0)))), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a picture over MaxImagePixels: %v", err)
	}

	each := MaxSurfaceImageBytes / MaxImages
	var ids []string
	var comps []string
	for i := range MaxImages {
		id := string(rune('a' + i))
		ids = append(ids, id)
		comps = append(comps, imageOf(id, dataURL("image/png", picture(t, "image/png", 1, 1, each))))
	}
	surface := func(cs ...string) error {
		m, err := check(t, create(cs...), Remote)
		if err != nil {
			return err
		}
		_, err = NewSurface(1, m)
		return err
	}
	if err := surface(append([]string{column("root", ids...)}, comps...)...); err != nil {
		t.Errorf("MaxImages pictures of MaxSurfaceImageBytes: %v", err)
	}
	more := append([]string{column("root", append(ids, "z")...)}, append(comps, imageOf("z", dataURL("image/png", picture(t, "image/png", 1, 1, 0))))...)
	if err := surface(more...); err == nil {
		t.Error("a picture over MaxImages is taken")
	}
	comps[0] = imageOf("a", dataURL("image/png", picture(t, "image/png", 1, 1, each+1)))
	if err := surface(append([]string{column("root", ids...)}, comps...)...); err == nil {
		t.Error("pictures over MaxSurfaceImageBytes are taken")
	}
}

// An update that would take a surface over MaxImages is refused, and
// the surface does not change (ui.md §5.3: a refused message changes
// nothing).
func TestAnUpdateOverMaxImagesChangesNothing(t *testing.T) {
	var ids, comps []string
	for i := range MaxImages {
		id := string(rune('a' + i))
		ids = append(ids, id)
		comps = append(comps, imageOf(id, dataURL("image/png", picture(t, "image/png", 1, 1, 0))))
	}
	s := surfaceOf(t, 1, create(append([]string{column("root", append(ids, "t")...), `{"id":"t","component":"Text","text":"x"}`}, comps...)...))
	m, err := check(t, updateOf(imageOf("t", dataURL("image/png", picture(t, "image/png", 1, 1, 0)))), Remote)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(m); err == nil {
		t.Error("an update to a fifth picture is taken")
	}
	if s.ImageSize() == 0 || len(s.Components) != MaxImages+2 {
		t.Error("the refused update changed the surface")
	}
}

// Only a literal data: URL of a PNG or a JPEG in strict base64 is taken.
// A binding, a call, a web URL and every other form are refused with an
// error for the owner: moseygui fetches nothing (B2).
func TestAnImageTakesOnlyALiteralDataURLOfAPNGOrAJPEG(t *testing.T) {
	p := picture(t, "image/png", 2, 2, 0)
	b64 := base64.StdEncoding.EncodeToString(p)
	for name, c := range map[string]string{
		"a binding":                  `{"id":"root","component":"Image","url":{"@path":"/u"}}`,
		"a call":                     `{"id":"root","component":"Image","url":{"@call":"formatString","args":{"value":"x"}}}`,
		"a number":                   `{"id":"root","component":"Image","url":1}`,
		"no url":                     `{"id":"root","component":"Image"}`,
		"an https URL":               imageOf("root", "https://example.com/a.png"),
		"an http URL":                imageOf("root", "http://example.com/a.png"),
		"a file URL":                 imageOf("root", "file:///etc/passwd"),
		"a GIF":                      imageOf("root", "data:image/gif;base64,"+b64),
		"a SVG":                      imageOf("root", "data:image/svg+xml;base64,"+b64),
		"no base64":                  imageOf("root", "data:image/png,"+b64),
		"a type in capitals":         imageOf("root", "data:IMAGE/PNG;base64,"+b64),
		"a parameter":                imageOf("root", "data:image/png;charset=x;base64,"+b64),
		"space round it":             imageOf("root", " "+dataURL("image/png", p)),
		"base64 with a line break":   imageOf("root", "data:image/png;base64,"+b64[:8]+`\n`+b64[8:]),
		"base64 without its padding": imageOf("root", "data:image/png;base64,"+strings.TrimRight(b64, "=")),
		"the URL alphabet":           imageOf("root", "data:image/png;base64,"+strings.NewReplacer("+", "-", "/", "_").Replace(b64)),
		"no bytes":                   imageOf("root", "data:image/png;base64,"),
		"a JPEG that says PNG":       imageOf("root", dataURL("image/png", picture(t, "image/jpeg", 2, 2, 0))),
		"a PNG that says JPEG":       imageOf("root", dataURL("image/jpeg", p)),
		"not a picture":              imageOf("root", dataURL("image/png", []byte("a picture"))),
		"an unknown variant":         `{"id":"root","component":"Image","url":"` + dataURL("image/png", p) + `","variant":"huge"}`,
	} {
		if _, err := check(t, create(c), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// Only a component's url may be longer than tlv.MaxString: a long string
// anywhere else, or a long url on a component with no url, is still
// refused (ui.md §5.3 step 2).
func TestOnlyAnImagesURLMayBeALongString(t *testing.T) {
	long := `"` + strings.Repeat("x", tlv.MaxLongText+1) + `"`
	for name, c := range map[string]string{
		"a Text's url":         `{"id":"root","component":"Text","text":"a","url":` + long + `}`,
		"an Image's long text": `{"id":"root","component":"Image","url":"x","description":` + long + `}`,
	} {
		if _, err := check(t, create(c), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if _, err := check(t, dataLine(`{"url":`+long+`}`, imageOf("root", dataURL("image/png", picture(t, "image/png", 1, 1, 0)))), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a long url in the data model: %v, want a refusal", err)
	}
	if _, err := check(t, create(imageOf("root", "data:image/png;base64,"+strings.Repeat("A", MaxDataURL))), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a url over MaxDataURL: %v, want a refusal", err)
	}
}

// On the wire, a picture type that this build does not know is a later
// release's: it refuses the component (ErrUnknown). Bytes that are not a
// picture of their type, or over a bound, are malformed: no release
// sends them.
func TestAPictureOnTheWireRefusesALaterTypeSoftAndBadBytesHard(t *testing.T) {
	pd, _ := byName["Image"].Prop("url")
	read := func(t byte, b []byte) error {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(tlv.AppendBytes([]byte{t}, b)), pd, tlv.NewReader(nil))
		return err
	}
	if err := read(1, picture(t, "image/jpeg", 2, 2, 0)); err != nil {
		t.Errorf("a JPEG: %v", err)
	}
	if err := read(2, picture(t, "image/png", 2, 2, 0)); !errors.Is(err, tlv.ErrUnknown) {
		t.Errorf("a later type: %v, want unknown", err)
	}
	for name, b := range map[string][]byte{
		"a JPEG as a PNG": picture(t, "image/jpeg", 2, 2, 0),
		"no bytes":        nil,
		"over the pixels": picture(t, "image/png", 1025, 1024, 0),
		"over the bytes":  picture(t, "image/png", 1, 1, MaxImageBytes+1),
		"not a picture":   []byte("a picture"),
	} {
		if err := read(0, b); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s: %v, want malformed", name, err)
		}
	}
}

// FuzzReadDataURL holds the reader of an Image's url to its rules: it
// gives a picture or an error, never both; a picture is within its
// bounds, of a type in imageTypes, and its DataURL is the input, so a
// picture has one form only.
func FuzzReadDataURL(f *testing.F) {
	f.Add(dataURL("image/png", picture(f, "image/png", 2, 3, 0)))
	f.Add(dataURL("image/jpeg", picture(f, "image/jpeg", 3, 2, 0)))
	f.Add("data:image/png;base64,")
	f.Add("data:image/png;base64,iVBORw0KGgo=")
	f.Add("https://example.com/a.png")
	f.Fuzz(func(t *testing.T, s string) {
		m, err := readDataURL(s)
		if (m == nil) == (err == nil) {
			t.Fatalf("a picture %v and an error %v", m, err)
		}
		if err != nil {
			return
		}
		if len(m.Data) == 0 || len(m.Data) > MaxImageBytes || m.Width <= 0 || m.Height <= 0 ||
			m.Width*m.Height > MaxImagePixels || !slices.Contains(imageTypes, m.Type) {
			t.Fatalf("a picture outside its bounds: %s, %d bytes, %d by %d", m.Type, len(m.Data), m.Width, m.Height)
		}
		if got := m.DataURL(); got != s {
			t.Fatalf("the picture's url is %.80q, not its input", got)
		}
	})
}
