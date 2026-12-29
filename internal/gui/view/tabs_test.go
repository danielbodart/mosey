package view

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

const settingsTabs = `{"id":"root","component":"Column","children":["tabs","ok"]},` +
	`{"id":"tabs","component":"Tabs","tabs":[{"title":"General","child":"g"},{"title":{"@path":"/t"},"child":"s"},{"title":"About","child":"a"}]},` +
	`{"id":"g","component":"CheckBox","label":"Start at login","value":{"@path":"/login"}},` +
	`{"id":"s","component":"Slider","value":{"@path":"/v"},"max":10},` +
	`{"id":"a","component":"Text","text":"mosey"},` +
	`{"id":"ok","component":"Button","child":"okText","action":{"event":{"name":"ok"}}},` +
	`{"id":"okText","component":"Text","text":"OK"}`

// tabShown is the renderer's state in which each Tabs shows its tab i.
type tabShown int

func (s tabShown) Shows(n *Node, i int) bool { return n.Type != "Tabs" || i == int(s) }

// A Tabs's node holds each tab's title, resolved, with its child in the
// same place [A2UI Tabs].
func TestATabsNodeHoldsATitleForEachChild(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, settingsTabs, `{"t":"Sound","v":3}`), false)
	tabs := root.Children[0]
	if tabs.Type != "Tabs" || !slices.Equal(tabs.Titles, []string{"General", "Sound", "About"}) {
		t.Fatalf("the tabs %q of a %s", tabs.Titles, tabs.Type)
	}
	if len(tabs.Children) != 3 || tabs.Children[1].Type != "Slider" {
		t.Fatalf("the children %+v", tabs.Children)
	}
}

// The strip of a Tabs is a stop, before the stops of its active tab; a
// tab that is not active gives no stop (§4.2 of
// plans/base-catalog-and-themes.md).
func TestOnlyTheActiveTabGivesStops(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, settingsTabs, `{"t":"Sound","v":3}`), false)
	ids := func(ui UIState) []string {
		var out []string
		for _, p := range Parts(root, ui) {
			out = append(out, p.Rows[0].Node.ID)
		}
		return out
	}
	for ui, want := range map[UIState][]string{
		tabShown(0): {"tabs", "g", "ok"},
		tabShown(1): {"tabs", "s", "ok"},
		tabShown(2): {"tabs", "ok"},
	} {
		if got := ids(ui); !slices.Equal(got, want) {
			t.Errorf("with tab %v active the stops are %v, want %v", ui, got, want)
		}
	}
	if p := Parts(root, tabShown(1)); p[0].Rows[0].Active != 1 {
		t.Errorf("the strip's active tab is %d", p[0].Rows[0].Active)
	}
}

// ArrowLeft and ArrowRight make the previous or the next tab active,
// round at the ends, and Home and End the first and the last [WAI-ARIA
// APG, Tabs pattern]. Space and Enter are not the strip's keys.
func TestTheStripsKeysMoveTheActiveTabRoundItsEnds(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, settingsTabs, `{"t":"Sound","v":3}`), false)
	tabs := root.Children[0]
	at := Selection{Key: tabs.Key, Set: true}
	for _, c := range []struct {
		active int
		key    string
		want   int
	}{
		{0, "ArrowRight", 1}, {2, "ArrowRight", 0}, {0, "ArrowLeft", 2}, {1, "ArrowLeft", 0},
		{1, "Home", 0}, {0, "End", 2},
	} {
		st := Select(Parts(root, tabShown(c.active)), at, c.key, 1)
		if !st.Taken || st.Tab != tabs || st.TabTo != c.want || st.Sel != at {
			t.Errorf("%s at tab %d: %+v, want tab %d", c.key, c.active, st, c.want)
		}
	}
	for _, k := range []string{"Space", "Enter", "ArrowDown"} {
		if st := Select(Parts(root, tabShown(0)), at, k, 1); st.Taken || st.Tab != nil {
			t.Errorf("%s is taken: %+v", k, st)
		}
	}
	if st := Select(Parts(root, tabShown(0)), at, "Tab", 1); st.Sel.Key != tabs.Children[0].Key {
		t.Errorf("Tab from the strip goes to %x, not to the active tab's CheckBox", st.Sel.Key)
	}
}

// A Tabs in a List's row is a row of it, and the rows of its active tab
// follow it, so ArrowDown goes from the strip into the tab.
func TestATabsInAListIsARowBeforeItsActiveTabsRows(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":["tabs"]},`+
		`{"id":"tabs","component":"Tabs","tabs":[{"title":"A","child":"a"},{"title":"B","child":"b"}]},`+
		`{"id":"a","component":"CheckBox","label":"a","value":true},{"id":"b","component":"CheckBox","label":"b","value":true}`, ""), false)
	parts := Parts(root, tabShown(1))
	if len(parts) != 1 || len(parts[0].Rows) != 2 || parts[0].Rows[0].Node.ID != "tabs" || parts[0].Rows[1].Node.ID != "b" {
		t.Fatalf("parts %+v", parts)
	}
	st := Select(parts, Selection{Key: parts[0].Rows[0].Node.Key, Set: true}, "ArrowDown", 1)
	if st.Sel.Key != parts[0].Rows[1].Node.Key {
		t.Errorf("ArrowDown from the strip: %+v", st)
	}
}
