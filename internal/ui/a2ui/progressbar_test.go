package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

func progressBar(id, members string) string {
	if members != "" {
		members = "," + members
	}
	return `{"id":"` + id + `","component":"ProgressBar"` + members + `}`
}

// A ProgressBar's value takes a literal, a binding or a call, and its
// variant is an enum (§3.1 of docs/plans/base-catalog-and-themes.md). It
// has no critical property, so a bar with no property is taken. Each
// reads from JSON, crosses the wire and reads back from both as the same
// surface (ui.md §4.2, §5.3).
func TestAProgressBarCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"p":0.25}`, column("root", "a", "b", "c", "d"),
		progressBar("a", `"value":{"@path":"/p"},"weight":1`),
		progressBar("b", `"variant":"indeterminate"`),
		progressBar("c", `"value":7,"variant":"determinate"`),
		progressBar("d", ""))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["b"].Prop(2); !ok || p.Text != "indeterminate" {
		t.Errorf("the variant reads as %+v", p)
	}
}

// A ProgressBar's value is a number, and its variant one of the two:
// another type, another variant or a property that the plan does not
// give is refused with an error for the owner. A literal value outside
// 0 to 1 is taken: the renderer holds it to the range, as it holds a
// bound one, which no check can see.
func TestAProgressBarRefusesAValueThatIsNoNumber(t *testing.T) {
	for name, m := range map[string]string{
		"a string value":    `"value":"0.5"`,
		"a boolean value":   `"value":true`,
		"a call of a bool":  `"value":{"@call":"required","args":{"value":1}}`,
		"another variant":   `"variant":"pulsate"`,
		"a bound variant":   `"variant":{"@path":"/v"}`,
		"a label":           `"label":"Copying"`,
		"an unknown member": `"max":1`,
	} {
		if _, err := check(t, create(progressBar("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for _, v := range []string{"-1", "0", "1", "1e300"} {
		if _, err := check(t, create(progressBar("root", `"value":`+v)), Remote); err != nil {
			t.Errorf("a value of %s: %v", v, err)
		}
	}
}

// ProgressBar is mosey's own (B3): under the basic catalog's id it is
// refused, as its own id or as the surface's default, and under mosey's
// id it is taken from a remote program (§3.7 rule 4 of
// docs/plans/base-catalog-and-themes.md).
func TestAProgressBarIsRefusedUnderTheBasicCatalog(t *testing.T) {
	bar := progressBar("p", `"value":0.5`)
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{createIn(CatalogID, column("root", "p"), bar), true},
		{createIn(BasicCatalogID, column("root", "p"), tagged(CatalogID, bar)), true},
		{createIn(BasicCatalogID, column("root", "p"), bar), false},
		{createIn(CatalogID, column("root", "p"), tagged(BasicCatalogID, bar)), false},
	} {
		if _, err := check(t, c.line, Remote); (err == nil) != c.ok {
			t.Errorf("%s: %v, want taken %v", c.line, err, c.ok)
		}
	}
}

// A ProgressBar is not an input: the user cannot change it, so the
// owner's write at its path is not counted as a write that wins over an
// edit (§3.3 of docs/plans/base-catalog-and-themes.md).
func TestAProgressBarsPathIsNoInput(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"p":0.5}`, progressBar("root", `"value":{"@path":"/p"}`)))
	if s.Covers(pointer(t, "/p")) {
		t.Error("the owner's write at a ProgressBar's path counts")
	}
}
