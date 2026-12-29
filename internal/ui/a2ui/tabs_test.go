package a2ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

func tabsOf(id, members string) string {
	return `{"id":"` + id + `","component":"Tabs",` + members + `}`
}

// A Tabs's titles take literals, bindings and calls, and each tab names
// its child [A2UI Tabs]. It reads from JSON, crosses the wire and reads
// back from both as the same surface (ui.md §4.2, §5.3).
func TestTabsCrossTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"t":"Sound"}`,
		tabsOf("root", `"tabs":[{"title":"General","child":"a"},{"title":{"@path":"/t"},"child":"b"},`+
			`{"title":{"@call":"formatString","args":{"value":"More"}},"child":"c"}],"weight":2`),
		text("a"), column("b", "d"), text("c"), text("d"))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["root"].Prop(1); !ok || len(p.Pairs) != 3 || p.Pairs[1].Text != "b" || !p.Pairs[1].Label.Bound {
		t.Errorf("the tabs read as %+v", p)
	}
}

// A2UI makes tabs required, a list of at least one tab, each exactly a
// title and a child: a Tabs that breaks any of these, or that has more
// than MaxTabs tabs, is refused with an error for the owner.
func TestTabsRefuseNoTabsAndMalformedOnes(t *testing.T) {
	var many []string
	for i := range MaxTabs + 1 {
		many = append(many, fmt.Sprintf(`{"title":"T","child":"t%d"}`, i))
	}
	for name, c := range map[string]string{
		"no tabs property":       `{"id":"root","component":"Tabs"}`,
		"an empty list":          tabsOf("root", `"tabs":[]`),
		"a tab with no child":    tabsOf("root", `"tabs":[{"title":"A"}]`),
		"a tab with no title":    tabsOf("root", `"tabs":[{"child":"a"}]`),
		"a member more":          tabsOf("root", `"tabs":[{"title":"A","child":"a","icon":"home"}]`),
		"a child that is a list": tabsOf("root", `"tabs":[{"title":"A","child":["a"]}]`),
		"an unknown property":    tabsOf("root", `"tabs":[{"title":"A","child":"a"}],"active":0`),
		"one tab too many":       tabsOf("root", `"tabs":[`+strings.Join(many, ",")+`]`),
	} {
		if _, err := check(t, create(c, text("a")), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// The child of a tab is a child of its Tabs in the strict tree (ui.md
// §5.3 step 3): a missing one, one named twice, or the root refuses the
// surface.
func TestATabsChildIsInTheStrictTree(t *testing.T) {
	for name, line := range map[string]string{
		"a missing child": create(tabsOf("root", `"tabs":[{"title":"A","child":"a"}]`)),
		"a child twice":   create(tabsOf("root", `"tabs":[{"title":"A","child":"a"},{"title":"B","child":"a"}]`), text("a")),
		"root as a tab":   create(tabsOf("root", `"tabs":[{"title":"A","child":"root"}]`)),
	} {
		if _, err := newSurface(t, line); !errors.Is(err, errModel) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}
