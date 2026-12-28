package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

func checkBox(id, label, value string) string {
	return `{"id":"` + id + `","component":"CheckBox","label":` + label + `,"value":` + value + `}`
}

// A CheckBox's label and value take a literal, a binding or a call, and
// its @checks take checks [A2UI CheckBox, Checkable]. Each reads from
// JSON, crosses the wire and reads back from both as the same surface
// (ui.md §4.2, §5.3).
func TestACheckBoxCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"agree":false,"l":"News"}`, column("root", "a", "b", "c"),
		checkBox("a", `"I agree"`, `{"@path":"/agree"}`),
		checkBox("b", `{"@path":"/l"}`, `true`),
		`{"id":"c","component":"CheckBox","label":"x","value":{"@call":"not","args":{"value":{"@path":"/agree"}}},`+
			`"@checks":[{"condition":{"@path":"/agree"},"message":"Agree first"}],"weight":2}`)
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["c"].Prop(3); !ok || len(p.Pairs) != 1 || p.Pairs[0].Text != "Agree first" {
		t.Errorf("the checks read as %+v", p)
	}
}

// A2UI makes label and value required, and value a DynamicBoolean: a
// CheckBox without either, or with a value that is no boolean, a binding
// or a call that gives one, is refused with an error for the owner.
func TestACheckBoxRefusesAMissingLabelOrValueAndAValueOfAnotherType(t *testing.T) {
	for name, c := range map[string]string{
		"no label":             `{"id":"root","component":"CheckBox","value":true}`,
		"no value":             `{"id":"root","component":"CheckBox","label":"x"}`,
		"a string value":       checkBox("root", `"x"`, `"true"`),
		"a number value":       checkBox("root", `"x"`, `1`),
		"a call of a string":   checkBox("root", `"x"`, `{"@call":"formatString","args":{"value":"x"}}`),
		"an unknown property":  `{"id":"root","component":"CheckBox","label":"x","value":true,"checked":true}`,
		"checks of a string":   `{"id":"root","component":"CheckBox","label":"x","value":true,"@checks":[{"condition":"x"}]}`,
		"a label of an object": checkBox("root", `{"a":1}`, `true`),
	} {
		if _, err := check(t, create(c), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// A CheckBox's bound value is an input, as a TextField's is (§3.3 of
// docs/plans/base-catalog-and-themes.md): the owner's write at its path
// or at a parent counts, so it wins over the user's edit there, also in
// each row of a template. A literal value is no input.
func TestAWriteAtACheckBoxsPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"agree":false,"rows":[{"on":true}],"fixed":true}`,
		column("root", "a", "l", "f"), checkBox("a", `"I agree"`, `{"@path":"/agree"}`),
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}}`,
		checkBox("r", `"row"`, `{"@path":"on"}`), checkBox("f", `"fixed"`, `true`)))
	for p, want := range map[string]bool{
		"/": true, "/agree": true, "/rows": true, "/rows/4/on": true, "/rows/0/x": false, "/fixed": false,
	} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
	n := writeAt(t, s, "/agree", BoolValue(true))
	if !n.Writes.Since(pointer(t, "/agree"), s.Writes.Last()) {
		t.Errorf("the write at /agree took no count: %v", n.Writes)
	}
}

// A CheckBox that goes takes its path's edit with it, as a TextField
// does (ui.md §4.1): the components that take its path away count a
// write there.
func TestACheckBoxThatGoesCountsAWriteAtItsPath(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"agree":false}`, column("root", "a", "t"),
		checkBox("a", `"I agree"`, `{"@path":"/agree"}`), text("t")))
	n := updateComponents(t, s, column("root", "t"))
	if !n.Writes.Since(pointer(t, "/agree"), s.Writes.Last()) {
		t.Errorf("the CheckBox went and no write counts at its path: %v", n.Writes)
	}
}
