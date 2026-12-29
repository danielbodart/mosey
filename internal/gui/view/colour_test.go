package view

import (
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

func pickerOf(t *testing.T, value string) *Node {
	t.Helper()
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"ColorPicker","label":"Accent","value":{"@path":"/c"}}`, `{"c":`+value+`}`)
	root, _ := Build(s, false)
	return root
}

// A ColorPicker builds into its parts (§4.1 of
// plans/base-catalog-and-themes.md): three Sliders for L, C and h with
// the colour's OKLCH, and a TextField with its hex, each with the
// picker's path.
func TestAColorPickerBuildsIntoThreeSlidersAndAHexField(t *testing.T) {
	n := pickerOf(t, `"#5fe3b8"`)
	want := oklch.FromSRGB(hexColour(t, "#5fe3b8"))
	if n.Type != "ColorPicker" || n.Text != "Accent" || n.Value != "#5fe3b8" || n.Colour != want || n.Path.String() != "/c" {
		t.Fatalf("the picker is %+v", n)
	}
	if len(n.Children) != 4 {
		t.Fatalf("%d parts", len(n.Children))
	}
	for i, w := range []struct {
		typ     string
		part    ColourPart
		number  float64
		max     float64
		label   string
		variant string
	}{
		{"Slider", PartL, want.L, 1, "Lightness", ""},
		{"Slider", PartC, want.C, oklch.MaxChroma, "Chroma", ""},
		{"Slider", PartH, want.H, 360, "Hue", ""},
		{"TextField", PartHex, 0, 0, "Hex", "shortText"},
	} {
		k := n.Children[i]
		if k.Type != w.typ || k.Part != w.part || k.Number != w.number || k.Max != w.max || k.Min != 0 || k.Steps != 0 ||
			k.Text != w.label || k.Variant != w.variant || k.Picker != n.Key || k.ID != n.ID || !slices.Equal(k.Path, n.Path) {
			t.Errorf("part %d is %+v", i, k)
		}
	}
	if hex := n.Children[3]; hex.Value != "#5fe3b8" {
		t.Errorf("the hex field shows %q", hex.Value)
	}
}

func hexColour(t *testing.T, s string) color.NRGBA {
	t.Helper()
	c, ok := oklch.ParseHex(s)
	if !ok {
		t.Fatalf("%q is no colour", s)
	}
	return c
}

// A value that is no colour shows as it is in the hex field, and the
// sliders show 0: nothing reads it as a colour.
func TestAValueThatIsNoColourShowsInTheHexFieldAndZeroesTheSliders(t *testing.T) {
	for _, v := range []string{`"red"`, `"#fff"`, `12`, `null`} {
		n := pickerOf(t, v)
		if _, ok := ColourOf(n); ok {
			t.Errorf("%s reads as a colour", v)
		}
		for _, k := range n.Children[:3] {
			if k.Number != 0 {
				t.Errorf("%s: the %s slider is at %v", v, k.Text, k.Number)
			}
		}
		if want := strings.Trim(v, `"`); v != "null" && n.Children[3].Value != want {
			t.Errorf("%s: the hex field shows %q", v, n.Children[3].Value)
		}
	}
}

// Each part is a stop of its own, in the order L, C, h, hex, and the
// keys of its kind move it: a Slider's arrows step its channel (§4.2 of
// plans/base-catalog-and-themes.md: "the parts of ColorPicker").
func TestEachPartOfAColorPickerIsAStop(t *testing.T) {
	n := pickerOf(t, `"#808080"`)
	parts := Parts(n, AllShown{})
	if len(parts) != 4 {
		t.Fatalf("%d stops", len(parts))
	}
	for i, p := range parts {
		if p.Rows[0].Node != n.Children[i] {
			t.Errorf("stop %d is %+v", i, p.Rows[0].Node)
		}
	}
	sel := On(n.Children[0])
	st := Select(parts, sel, "ArrowRight", 1)
	if st.Set != n.Children[0] || st.To != SliderStep(n.Children[0], 1) || st.To <= n.Children[0].Number {
		t.Errorf("ArrowRight on L gives %+v", st)
	}
	if st := Select(parts, sel, "Tab", 1); st.Sel.Key != n.Children[1].Key {
		t.Errorf("Tab goes to %x", st.Sel.Key)
	}
	if st := Select(parts, On(n.Children[3]), "ArrowRight", 1); st.Taken {
		t.Errorf("the hex field took ArrowRight: %+v", st)
	}
}

// A move of a slider changes only its own channel, and a colour outside
// sRGB keeps its lightness and hue and loses chroma (oklch.Gamut), so
// that the written hex is the colour that the sliders show.
func TestAMoveOutsideTheGamutLosesOnlyChroma(t *testing.T) {
	o := oklch.FromSRGB(hexColour(t, "#5fe3b8"))
	got := SetChannel(o, PartC, oklch.MaxChroma)
	if got.L != o.L || got.H != o.H || got.C >= oklch.MaxChroma || got.C < o.C {
		t.Errorf("%+v became %+v", o, got)
	}
	if l := SetChannel(o, PartL, 0.2); l.L != 0.2 || l.H != o.H {
		t.Errorf("the lightness move gives %+v", l)
	}
	if h := SetChannel(o, PartH, 30); h.H != 30 || h.L != o.L {
		t.Errorf("the hue move gives %+v", h)
	}
	if hex := ColourHex(got); !a2ui.IsColour(hex) || hex != strings.ToLower(hex) {
		t.Errorf("the colour writes as %q", hex)
	}
}

// Keep shows the user's own OKLCH value while it draws as the picker's
// colour, and the colour's own OKLCH once the colour is another.
func TestKeepShowsTheUsersValueOnlyWhileItIsTheColour(t *testing.T) {
	n := pickerOf(t, `"#808080"`)
	grey := n.Colour
	mine := oklch.OKLCH{L: grey.L, C: 0, H: 200}
	if !Keep(n, mine) || n.Colour.H != 200 || n.Children[2].Number != 200 || n.Children[3].Colour != n.Colour {
		t.Fatalf("Keep did not show %+v: %+v", mine, n.Colour)
	}
	other := pickerOf(t, `"#808080"`)
	if Keep(other, oklch.OKLCH{L: 0.9, C: 0, H: 200}) || other.Colour != grey {
		t.Errorf("a value of another colour shows: %+v", other.Colour)
	}
	bad := pickerOf(t, `"grey"`)
	if Keep(bad, mine) {
		t.Error("a value shows on a picker whose value is no colour")
	}
}

// A key step of the hue of a colour with little chroma often gives the
// same 8-bit colour. With the user's value kept, each step still moves
// the hue slider, so the keys never stick.
func TestHueStepsOfAGreyishColourNeverStick(t *testing.T) {
	n := pickerOf(t, `"#7f8081"`)
	h := n.Children[2]
	start := h.Number
	for i := range 20 {
		before := h.Number
		o := SetChannel(n.Colour, PartH, SliderStep(h, 1))
		// The renderer writes the hex and keeps o; the next build reads
		// the hex.
		n = pickerOf(t, strconv.Quote(ColourHex(o)))
		if !Keep(n, o) {
			t.Fatalf("step %d: %+v does not draw as %s", i, o, n.Value)
		}
		h = n.Children[2]
		if !(h.Number > before) {
			t.Fatalf("step %d: the hue stayed at %v", i, h.Number)
		}
	}
	if math.Abs(h.Number-start-20*3.6) > 3.6 {
		t.Errorf("20 steps moved the hue from %v to %v", start, h.Number)
	}
}

// The sliders show their values as CSS Color 4 writes oklch().
func TestChannelTextIsAPercentageThreePlacesAndDegrees(t *testing.T) {
	for _, c := range []struct {
		p    ColourPart
		v    float64
		want string
	}{{PartL, 0.7234, "72.3%"}, {PartC, 0.12345, "0.123"}, {PartH, 145.25, "145.2°"}} {
		if got := ChannelText(c.p, c.v); got != c.want {
			t.Errorf("%v %v gives %q, want %q", c.p, c.v, got, c.want)
		}
	}
}

// The parts of a ColorPicker are nodes, so MaxNodes counts them, and a
// tree cut there holds exactly MaxNodes nodes.
func TestTheColorPickersPartsCountTowardMaxNodes(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":{"componentId":"p","path":"/rows"}},`+
		`{"id":"p","component":"ColorPicker","value":{"@path":"c"}}`, `{"rows":[`+strings.Repeat(`{"c":"#000000"},`, 1000)+`{}]}`)
	root, full := Build(s, false)
	if full || count(root) != MaxNodes {
		t.Errorf("%d nodes, full %v", count(root), full)
	}
}
