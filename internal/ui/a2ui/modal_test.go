package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

func modalOf(id, members string) string {
	return `{"id":"` + id + `","component":"Modal",` + members + `}`
}

// openButton is a Button that names the Text t, as A2UI's own Modal
// sample's trigger does [A2UI catalogs/basic/v1/examples/modal.json].
func openButton(id, t string) string {
	return `{"id":"` + id + `","component":"Button","child":"` + t + `","action":{"event":{"name":"openModalEvent","context":{}}}}`
}

// A Modal names its trigger and its content [A2UI Modal]. It reads from
// JSON, crosses the wire and reads back from both as the same surface
// (ui.md §4.2, §5.3).
func TestAModalCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{}`, column("root", "m"),
		modalOf("m", `"trigger":"b","content":"c","weight":1`),
		openButton("b", "bt"), text("bt"), column("c", "ct"), text("ct"))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	m := s.Components["m"]
	if p, ok := m.Prop(1); !ok || p.Text != "b" {
		t.Errorf("the trigger reads as %+v", p)
	}
	if p, ok := m.Prop(2); !ok || p.Text != "c" {
		t.Errorf("the content reads as %+v", p)
	}
}

// A2UI makes trigger and content required, each a Child: a Modal that
// lacks one, names a list, or has a property that A2UI's Modal does not
// have (such as an open state, which is the renderer's) is refused with
// an error for the owner.
func TestAModalRefusesAMissingTriggerOrContentAndUnknownProperties(t *testing.T) {
	for name, c := range map[string]string{
		"no trigger":           modalOf("root", `"content":"a"`),
		"no content":           modalOf("root", `"trigger":"a"`),
		"a trigger list":       modalOf("root", `"trigger":["a"],"content":"b"`),
		"a content that binds": modalOf("root", `"trigger":"a","content":{"@path":"/c"}`),
		"an open state":        modalOf("root", `"trigger":"a","content":"b","open":true`),
	} {
		if _, err := check(t, create(c, text("a"), text("b")), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// The trigger and the content are children of the Modal in the strict
// tree (ui.md §5.3 step 3): a missing one, one named twice, or the root
// refuses the surface.
func TestAModalsTriggerAndContentAreInTheStrictTree(t *testing.T) {
	for name, line := range map[string]string{
		"a missing content":     create(modalOf("root", `"trigger":"a","content":"b"`), text("a")),
		"the same child twice":  create(modalOf("root", `"trigger":"a","content":"a"`), text("a")),
		"the root as a trigger": create(modalOf("root", `"trigger":"root","content":"a"`), text("a")),
	} {
		if _, err := newSurface(t, line); !errors.Is(err, errModel) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}
