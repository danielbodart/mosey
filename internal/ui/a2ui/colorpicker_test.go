package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

func colorPicker(id, members string) string {
	return `{"id":"` + id + `","component":"ColorPicker",` + members + `}`
}

// A ColorPicker's value and label take a literal, a binding or a call
// (§3.1 of docs/plans/base-catalog-and-themes.md). Each reads from JSON,
// crosses the wire and reads back from both as the same surface (ui.md
// §4.2, §5.3).
func TestAColorPickerCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"c":"#5fe3b8","bad":"red"}`, column("root", "a", "b", "c"),
		colorPicker("a", `"label":"Accent","value":{"@path":"/c"},"weight":1`),
		colorPicker("b", `"value":"#ABCDEF"`),
		colorPicker("c", `"value":{"@path":"/bad"},"label":{"@path":"/l"}`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["b"].Prop(1); !ok || p.Dyn.Lit.S != "#ABCDEF" {
		t.Errorf("the value reads as %+v", p)
	}
}

// value is critical, so it is required, and a literal one is "#rrggbb":
// a ColorPicker that breaks either is refused with an error for the
// owner. A bound value is the data model's, so the checks take it.
func TestAColorPickerRefusesALiteralThatIsNoColour(t *testing.T) {
	for name, m := range map[string]string{
		"no value":          `"label":"x"`,
		"a short colour":    `"value":"#fff"`,
		"a colour's alpha":  `"value":"#ffffff80"`,
		"a named colour":    `"value":"red"`,
		"no hash":           `"value":"ffffff"`,
		"a number value":    `"value":16777215`,
		"an unknown member": `"value":"#000000","alpha":1`,
	} {
		if _, err := check(t, create(colorPicker("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for _, m := range []string{`"value":"#000000"`, `"value":"#aBcDeF","label":"Tint"`, `"value":{"@path":"/c"}`} {
		if _, err := check(t, create(colorPicker("root", m)), Remote); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
}

// On the wire, a literal value that is no colour is malformed, as the
// JSON checks refuse it: no release sends it.
func TestAColorPickersLiteralOnTheWireIsAColour(t *testing.T) {
	pd, _ := byName["ColorPicker"].Prop("value")
	read := func(s string) error {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(wireDyn(nil, Dyn{Lit: StringValue(s)})), pd, tlv.NewReader(nil))
		return err
	}
	for _, s := range []string{"#000000", "#FfFfFf"} {
		if err := read(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "#fff", "#gggggg", "#0000000"} {
		if err := read(s); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%q: %v, want malformed", s, err)
		}
	}
}

// ColorPicker is mosey's own (B3): under the basic catalog's id it is
// refused, as its own id or as the surface's default, and under mosey's
// id it is taken (§3.7 rule 4 of docs/plans/base-catalog-and-themes.md).
func TestAColorPickerIsRefusedUnderTheBasicCatalog(t *testing.T) {
	cp := colorPicker("p", `"value":"#123456"`)
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{createIn(CatalogID, column("root", "p"), cp), true},
		{createIn(BasicCatalogID, column("root", "p"), tagged(CatalogID, cp)), true},
		{createIn(BasicCatalogID, column("root", "p"), cp), false},
		{createIn(CatalogID, column("root", "p"), tagged(BasicCatalogID, cp)), false},
	} {
		if _, err := check(t, c.line, Remote); (err == nil) != c.ok {
			t.Errorf("%s: %v, want taken %v", c.line, err, c.ok)
		}
	}
}

// A ColorPicker's bound value is an input, as a TextField's is (§3.3 of
// docs/plans/base-catalog-and-themes.md): the owner's write at its path
// counts, so it wins over the user's edit, also inside a tab and a
// Modal's content (fields).
func TestAWriteAtAColorPickersPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"d":"#000000","e":"#000000","f":"#000000","g":""}`, column("root", "a", "b", "t", "m"),
		colorPicker("a", `"value":{"@path":"/d"}`), colorPicker("b", `"value":"#ffffff"`),
		`{"id":"t","component":"Tabs","tabs":[{"title":"A","child":"x"},{"title":"B","child":"ta"}]}`,
		`{"id":"x","component":"Text","text":"x"}`, colorPicker("ta", `"value":{"@path":"/e"}`),
		`{"id":"m","component":"Modal","trigger":"mt","content":"ma"}`, `{"id":"mt","component":"Text","text":"open"}`,
		colorPicker("ma", `"value":{"@path":"/f"}`)))
	for p, want := range map[string]bool{"/": true, "/d": true, "/e": true, "/f": true, "/g": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}

func TestIsColourTakesOnlyHashAndSixHexDigits(t *testing.T) {
	for s, want := range map[string]bool{
		"#000000": true, "#AbCdEf": true, "#fff": false, "#ffffff80": false, "ffffff": false,
		"#gggggg": false, "": false, "#+fffff": false, " #ffffff": false,
	} {
		if IsColour(s) != want {
			t.Errorf("IsColour(%q) is %v, want %v", s, !want, want)
		}
	}
}
