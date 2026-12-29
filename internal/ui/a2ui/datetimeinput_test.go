package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

func dateTime(id, members string) string {
	return `{"id":"` + id + `","component":"DateTimeInput",` + members + `}`
}

// A DateTimeInput's value, label, min and max take a literal, a binding
// or a call, and enableDate and enableTime are literal booleans [A2UI
// DateTimeInput]. Each reads from JSON, crosses the wire and reads back
// from both as the same surface (ui.md §4.2, §5.3).
func TestADateTimeInputCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"when":"2026-12-29T14:30","lo":"bad"}`, column("root", "a", "b", "c"),
		dateTime("a", `"label":"When","value":{"@path":"/when"},"enableDate":true,"enableTime":true,`+
			`"min":"2026-01-01T00:00:00Z","max":{"@path":"/lo"},"@checks":[{"condition":{"@path":"/ok"}}],"weight":1`),
		dateTime("b", `"value":"","enableTime":true,"min":"09:00","max":"17:30:00+01:00"`),
		dateTime("c", `"value":"not a date","label":{"@path":"/l"}`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["a"].Prop(5); !ok || p.Dyn.Lit.S != "2026-01-01T00:00:00Z" {
		t.Errorf("min read as %+v", p)
	}
	if p, ok := s.Components["b"].Prop(4); !ok || !p.Dyn.Lit.B {
		t.Errorf("enableTime read as %+v", p)
	}
}

// A2UI makes value required, enableDate and enableTime booleans, and a
// literal min or max a date, a time or a date-time: a DateTimeInput that
// breaks any of these is refused with an error for the owner. A value
// that is no date shows as it is, so the checks take it.
func TestADateTimeInputRefusesWhatA2UIsSchemaRefuses(t *testing.T) {
	for name, m := range map[string]string{
		"no value":              `"label":"x"`,
		"a number value":        `"value":20261229`,
		"a bound enableDate":    `"value":"","enableDate":{"@path":"/d"}`,
		"a string enableTime":   `"value":"","enableTime":"true"`,
		"a min that is no date": `"value":"","min":"tomorrow"`,
		"a max out of range":    `"value":"","max":"2026-02-30"`,
		"a number max":          `"value":"","max":2026`,
		"an unknown member":     `"value":"","format":"date"`,
	} {
		if _, err := check(t, create(dateTime("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for _, m := range []string{`"value":"yesterday"`, `"value":"","min":{"@path":"/m"}`, `"value":"","min":"23:59:60Z","max":"2026-12-29t10:00z"`} {
		if _, err := check(t, create(dateTime("root", m)), Remote); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
}

// On the wire, a literal min or max that is no date, time or date-time
// is malformed, as the JSON checks refuse it: no release sends it.
func TestADateTimeInputsBoundsOnTheWireAreDates(t *testing.T) {
	pd, _ := byName["DateTimeInput"].Prop("min")
	read := func(s string) error {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(wireDyn(nil, Dyn{Lit: StringValue(s)})), pd, tlv.NewReader(nil))
		return err
	}
	for _, s := range []string{"2026-12-29", "10:00", "2026-12-29T10:00:00.5-03:00"} {
		if err := read(s); err != nil {
			t.Errorf("min %q: %v", s, err)
		}
	}
	for _, s := range []string{"", "2026-13-01", "10:00 PM"} {
		if err := read(s); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("min %q: %v, want malformed", s, err)
		}
	}
}

// A DateTimeInput's bound value is an input, as a TextField's is (§3.3
// of docs/plans/base-catalog-and-themes.md): the owner's write at its
// path counts, so it wins over the user's edit, also inside a tab and a
// Modal's content (fields).
func TestAWriteAtADateTimeInputsPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"d":"","e":"","f":"","g":""}`, column("root", "a", "b", "t", "m"),
		dateTime("a", `"value":{"@path":"/d"}`), dateTime("b", `"value":"2026-12-29"`),
		`{"id":"t","component":"Tabs","tabs":[{"title":"A","child":"x"},{"title":"B","child":"ta"}]}`,
		`{"id":"x","component":"Text","text":"x"}`, dateTime("ta", `"value":{"@path":"/e"}`),
		`{"id":"m","component":"Modal","trigger":"mt","content":"ma"}`, `{"id":"mt","component":"Text","text":"open"}`,
		dateTime("ma", `"value":{"@path":"/f"}`)))
	for p, want := range map[string]bool{"/": true, "/d": true, "/e": true, "/f": true, "/g": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}
