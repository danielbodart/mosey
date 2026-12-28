package a2ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

func icon(id, name string) string {
	return `{"id":"` + id + `","component":"Icon","name":` + name + `}`
}

// An Icon's name is a name of the list, an svgPath or a binding to a
// name [A2UI Icon.name], and each form reads from JSON, crosses the wire
// and reads back from both as the same surface (ui.md §4.2, §5.3).
func TestEachFormOfAnIconsNameCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"i":"star","p":"M0 0h24v24z"}`, column("root", "a", "b", "c", "d", "e"),
		icon("a", `"accountCircle"`), icon("b", `"warning"`), icon("c", `{"@path":"/i"}`),
		icon("d", `{"svgPath":"M12 2a10 10 0 1 0 0.001 0z"}`), icon("e", `{"svgPath":{"@path":"/p"}}`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	p, _ := s.Components["d"].Prop(1)
	if p.Text != IconSVGPath || p.Dyn.Lit.S != "M12 2a10 10 0 1 0 0.001 0z" {
		t.Errorf("an svgPath reads as %+v", p)
	}
	if p, _ := s.Components["b"].Prop(1); p.Text != "" || p.Dyn.Lit.S != "warning" {
		t.Errorf("a name reads as %+v", p)
	}
}

// Every name of A2UI v1.0's list is a name; anything else, a call, and a
// literal svgPath that is not SVG path data within the bounds are refused
// with an error for the owner.
func TestAnIconRefusesWhatIsNotANameAPathOrABinding(t *testing.T) {
	for _, n := range IconNames {
		if _, err := check(t, create(icon("root", `"`+n+`"`)), Remote); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for name, v := range map[string]string{
		"an unknown name":           `"rocket"`,
		"a name in snake case":      `"account_circle"`,
		"a number":                  `1`,
		"a call":                    `{"@call":"formatString","args":{"value":"star"}}`,
		"an object of another form": `{"name":"star"}`,
		"an svgPath with a member":  `{"svgPath":"M0 0h1","size":2}`,
		"an svgPath of a number":    `{"svgPath":1}`,
		"an empty svgPath":          `{"svgPath":""}`,
		"an svgPath of bad data":    `{"svgPath":"M0 0 Q"}`,
		"an svgPath over the bound": `{"svgPath":"M0 0` + strings.Repeat(" ", 2045) + `"}`,
		"an svgPath of 513 lines":   `{"svgPath":"M0 0` + strings.Repeat("h1", 512) + `"}`,
		"a missing name":            ``,
	} {
		c := icon("root", v)
		if v == "" {
			c = `{"id":"root","component":"Icon"}`
		}
		if _, err := check(t, create(c), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if _, err := check(t, create(icon("root", `{"svgPath":"M0 0`+strings.Repeat("h1", 511)+`"}`)), Remote); err != nil {
		t.Errorf("an svgPath of 512 segments: %v", err)
	}
}

// On the wire, a name's place past the list or a form that this build
// does not know is a later release's: it refuses the component
// (ErrUnknown). An svgPath that is not path data is malformed: no
// release sends it.
func TestAnIconOnTheWireRefusesALaterNameSoftAndABadPathHard(t *testing.T) {
	pd, _ := byName["Icon"].Prop("name")
	read := func(b []byte) error {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(b), pd, tlv.NewReader(nil))
		return err
	}
	if err := read(tlv.AppendUvarint([]byte{iconName}, uint64(len(IconNames)-1))); err != nil {
		t.Errorf("the last name: %v", err)
	}
	if err := read(tlv.AppendUvarint([]byte{iconName}, uint64(len(IconNames)))); !errors.Is(err, tlv.ErrUnknown) {
		t.Errorf("a later name: %v, want unknown", err)
	}
	if err := read([]byte{3}); !errors.Is(err, tlv.ErrUnknown) {
		t.Errorf("a later form: %v, want unknown", err)
	}
	bad := wireDyn([]byte{iconPath}, Dyn{Lit: StringValue("M0 0 Q")})
	if err := read(bad); !errors.Is(err, tlv.ErrMalformed) {
		t.Errorf("a bad svgPath: %v, want malformed", err)
	}
	if err := read(wireDyn([]byte{iconPath}, Dyn{Lit: NumberValue(1)})); !errors.Is(err, tlv.ErrMalformed) {
		t.Errorf("an svgPath of a number: %v, want malformed", err)
	}
	if err := read(tlv.AppendStr([]byte{iconBinding}, "a b\x00")); !errors.Is(err, tlv.ErrMalformed) {
		t.Errorf("a binding outside the grammar: %v, want malformed", err)
	}
}
