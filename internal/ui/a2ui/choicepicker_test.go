package a2ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

func picker(id, members string) string {
	return `{"id":"` + id + `","component":"ChoicePicker",` + members + `}`
}

// A ChoicePicker's options take labels that are literals, bindings or
// calls, its value a list, a binding or a call that gives one, and its
// enums, filterable and @checks [A2UI ChoicePicker]. Each reads from
// JSON, crosses the wire and reads back from both as the same surface
// (ui.md §4.2, §5.3).
func TestAChoicePickerCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"c":["r"],"l":"Green"}`, column("root", "a", "b"),
		picker("a", `"label":"Colour","options":[{"label":"Red","value":"r"},{"label":{"@path":"/l"},"value":"g"}],`+
			`"value":{"@path":"/c"},"variant":"multipleSelection","displayStyle":"chips","filterable":true,`+
			`"@checks":[{"condition":{"@path":"/ok"},"message":"Pick one"}],"weight":1`),
		picker("b", `"options":[],"value":["x"]`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["a"].Prop(1); !ok || len(p.Pairs) != 2 || p.Pairs[1].Text != "g" || !p.Pairs[1].Label.Bound {
		t.Errorf("the options read as %+v", p)
	}
	if p, ok := s.Components["a"].Prop(5); !ok || p.Text != "chips" {
		t.Errorf("displayStyle read as %+v", p)
	}
}

// A2UI makes options and value required, each option exactly a label
// and a string value, value a DynamicStringList and filterable a
// boolean: a ChoicePicker that breaks any of these, or that has more
// than MaxOptions options, is refused with an error for the owner.
func TestAChoicePickerRefusesWhatA2UIsSchemaRefuses(t *testing.T) {
	many := strings.Repeat(`{"label":"x","value":"x"},`, MaxOptions) + `{"label":"x","value":"x"}`
	for name, m := range map[string]string{
		"no options":                  `"value":[]`,
		"no value":                    `"options":[]`,
		"an option of a number value": `"options":[{"label":"x","value":1}],"value":[]`,
		"an option with no label":     `"options":[{"value":"x"}],"value":[]`,
		"an option with more":         `"options":[{"label":"x","value":"x","icon":"y"}],"value":[]`,
		"a string value":              `"options":[],"value":"x"`,
		"a list of numbers":           `"options":[],"value":[1]`,
		"a bound filterable":          `"options":[],"value":[],"filterable":{"@path":"/f"}`,
		"a string filterable":         `"options":[],"value":[],"filterable":"true"`,
		"too many options":            `"options":[` + many + `],"value":[]`,
		"an unknown member":           `"options":[],"value":[],"multiple":true`,
	} {
		if _, err := check(t, create(picker("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// A ChoicePicker's bound value is an input, as a TextField's is (§3.3 of
// docs/plans/base-catalog-and-themes.md): the owner's write at its path
// or a parent counts, so it wins over the user's choice. A write in
// the list, at a child of the path, does not (ui.md §4.1).
func TestAWriteAtAChoicePickersPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"c":[],"d":[]}`, column("root", "a", "b"),
		picker("a", `"options":[{"label":"x","value":"x"}],"value":{"@path":"/c"}`),
		picker("b", `"options":[{"label":"x","value":"x"}],"value":["x"]`)))
	for p, want := range map[string]bool{"/": true, "/c": true, "/c/0": false, "/d": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}
