package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

func slider(id, members string) string {
	return `{"id":"` + id + `","component":"Slider",` + members + `}`
}

// A Slider's value takes a literal, a binding or a call, and min, max and
// steps are literal numbers [A2UI Slider]. Each reads from JSON, crosses
// the wire and reads back from both as the same surface (ui.md §4.2,
// §5.3).
func TestASliderCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"v":3}`, column("root", "a", "b"),
		slider("a", `"label":"Volume","value":{"@path":"/v"},"min":-1.5,"max":10,"steps":4,"@checks":[{"condition":{"@path":"/ok"}}],"weight":1`),
		slider("b", `"value":2,"max":1e300`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["a"].Prop(5); !ok || p.Dyn.Lit.N != 4 {
		t.Errorf("steps read as %+v", p)
	}
}

// A2UI makes value and max required, min and max numbers, and steps an
// integer of at least 1: a Slider that breaks any of these is refused
// with an error for the owner.
func TestASliderRefusesWhatA2UIsSchemaRefuses(t *testing.T) {
	for name, m := range map[string]string{
		"no value":          `"max":1`,
		"no max":            `"value":1`,
		"a bound max":       `"value":1,"max":{"@path":"/m"}`,
		"a string min":      `"value":1,"max":1,"min":"0"`,
		"a bound steps":     `"value":1,"max":1,"steps":{"@path":"/s"}`,
		"steps of 0":        `"value":1,"max":1,"steps":0`,
		"steps of -2":       `"value":1,"max":1,"steps":-2`,
		"steps of 1.5":      `"value":1,"max":1,"steps":1.5`,
		"a string value":    `"value":"1","max":1`,
		"a call of a bool":  `"value":{"@call":"required","args":{"value":1}},"max":1`,
		"a boolean label":   `"value":1,"max":1,"label":true`,
		"an unknown member": `"value":1,"max":1,"step":1`,
	} {
		if _, err := check(t, create(slider("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for _, steps := range []string{"1", "1.0", "1e3"} {
		if _, err := check(t, create(slider("root", `"value":1,"max":1,"steps":`+steps)), Remote); err != nil {
			t.Errorf("steps of %s: %v", steps, err)
		}
	}
}

// On the wire, steps that are not a whole number of at least 1 are
// malformed, as the JSON checks refuse them: no release sends them.
func TestASlidersStepsOnTheWireAreAWholeNumber(t *testing.T) {
	pd, _ := byName["Slider"].Prop("steps")
	read := func(n float64) error {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(tlv.AppendValue(nil, NumberValue(n))), pd, tlv.NewReader(nil))
		return err
	}
	for _, n := range []float64{1, 2, 1e15} {
		if err := read(n); err != nil {
			t.Errorf("steps of %v: %v", n, err)
		}
	}
	for _, n := range []float64{0, 0.5, -1, 2.25} {
		if err := read(n); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("steps of %v: %v, want malformed", n, err)
		}
	}
}

// A Slider's bound value is an input, as a TextField's is (§3.3 of
// docs/plans/base-catalog-and-themes.md): the owner's write at its path
// counts, so it wins over the user's edit.
func TestAWriteAtASlidersPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"v":1,"w":2}`, column("root", "a", "b"),
		slider("a", `"value":{"@path":"/v"},"max":5`), slider("b", `"value":2,"max":5`)))
	for p, want := range map[string]bool{"/": true, "/v": true, "/w": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}
