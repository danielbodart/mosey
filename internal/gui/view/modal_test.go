package view

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// renameModal is a surface with a Modal whose trigger is a Button, as
// A2UI's own sample has [A2UI catalogs/basic/v1/examples/modal.json],
// with a form in its content and a second Modal, whose trigger is a Text,
// inside that.
const renameModal = `{"id":"root","component":"Column","children":["m","ok"]},` +
	`{"id":"m","component":"Modal","trigger":"open","content":"form"},` +
	`{"id":"open","component":"Button","child":"openText","action":{"event":{"name":"openModalEvent"}}},` +
	`{"id":"openText","component":"Text","text":"Rename"},` +
	`{"id":"form","component":"Column","children":["name","save","help"]},` +
	`{"id":"name","component":"TextField","label":"Name","value":{"@path":"/n"}},` +
	`{"id":"save","component":"Button","child":"saveText","action":{"event":{"name":"save"}}},` +
	`{"id":"saveText","component":"Text","text":"Save"},` +
	`{"id":"help","component":"Modal","trigger":"helpText","content":"helpBody"},` +
	`{"id":"helpText","component":"Text","text":"Help"},` +
	`{"id":"helpBody","component":"CheckBox","label":"Got it","value":true},` +
	`{"id":"ok","component":"Button","child":"okText","action":{"event":{"name":"ok"}}},` +
	`{"id":"okText","component":"Text","text":"OK"}`

// opened is the renderer's state in which the Modals with these ids are
// open, and every other child shows.
type opened []string

func (o opened) Shows(n *Node, i int) bool {
	return n.Type != "Modal" || i == 0 || slices.Contains(o, n.ID)
}

func ids(parts []Part) []string {
	var out []string
	for _, p := range parts {
		for _, r := range p.Rows {
			out = append(out, r.Node.ID)
		}
	}
	return out
}

// A Modal's node holds its trigger, then its content [A2UI Modal].
func TestAModalNodeHoldsItsTriggerThenItsContent(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	m := root.Children[0]
	if m.Type != "Modal" || len(m.Children) != 2 || m.Children[0].ID != "open" || m.Children[1].ID != "form" {
		t.Fatalf("the Modal %+v", m)
	}
}

// A closed Modal gives the stops of its trigger only, and a press there
// opens it [A2UI's guide: "the user only sees the trigger child
// component"]. Open, it gives its close button first, then the stops of
// its content, and none of the rest of the surface: Tab goes round
// inside it (§4.1 of plans/base-catalog-and-themes.md).
func TestAnOpenModalHoldsTheStopsWithItsCloseButtonFirst(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	if got, want := ids(Parts(root, opened{})), []string{"open", "ok"}; !slices.Equal(got, want) {
		t.Errorf("closed, the stops are %v, want %v", got, want)
	}
	parts := Parts(root, opened{"m"})
	if got, want := ids(parts), []string{"m", "name", "save", "help"}; !slices.Equal(got, want) {
		t.Fatalf("open, the stops are %v, want %v", got, want)
	}
	m := root.Children[0]
	for _, p := range parts {
		if p.Modal != m {
			t.Errorf("the part %q is not the Modal's", p.Rows[0].Node.ID)
		}
	}
	at := Selection{Key: parts[len(parts)-1].Rows[0].Node.Key, Set: true}
	if st := Select(parts, at, "Tab", 1); st.Sel.Key != m.Key {
		t.Errorf("Tab from the last stop goes to %x, not round to the close button", st.Sel.Key)
	}
}

// Enter on the trigger's Button presses it and opens the Modal, as
// A2UI's renderers open on a tap that the Button takes too.
func TestAPressInTheTriggerAlsoOpensTheModal(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	m, open := root.Children[0], root.Children[0].Children[0]
	st := Select(Parts(root, opened{}), Selection{Key: open.Key, Set: true}, "Enter", 1)
	if st.Press != open || st.Open != m || st.Close != nil {
		t.Errorf("Enter on the trigger: %+v", st)
	}
	ok := root.Children[1]
	if st := Select(Parts(root, opened{}), Selection{Key: ok.Key, Set: true}, "Enter", 1); st.Press != ok || st.Open != nil {
		t.Errorf("Enter on a Button outside the trigger: %+v", st)
	}
}

// Escape closes the open Modal from any of its stops, also with none
// selected; Enter and Space on its close button close it too. With no
// Modal open, Escape is not taken, so it goes on to mosey_keys.
func TestEscapeOrTheCloseButtonClosesTheOpenModal(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	m := root.Children[0]
	parts := Parts(root, opened{"m"})
	sels := []Selection{{}}
	for _, id := range ids(parts) {
		sels = append(sels, Selection{Key: nodeByID(t, root, id).Key, Set: true})
	}
	for _, sel := range sels {
		if st := Select(parts, sel, "Escape", 1); !st.Taken || st.Close != m || st.Sel != sel {
			t.Errorf("Escape at %+v: %+v", sel, st)
		}
	}
	for _, k := range []string{"Enter", "Space"} {
		if st := Select(parts, Selection{Key: m.Key, Set: true}, k, 1); st.Close != m || st.Open != nil {
			t.Errorf("%s on the close button: %+v", k, st)
		}
	}
	if st := Select(Parts(root, opened{}), Selection{Key: root.Children[1].Key, Set: true}, "Escape", 1); st.Taken || st.Close != nil {
		t.Errorf("Escape with no Modal open: %+v", st)
	}
}

// A Modal whose trigger has no stop, such as a Text, is a stop itself,
// so that the keys can open it. Inside an open Modal, the second one
// that is open holds the stops in turn.
func TestAModalWhoseTriggerHasNoStopIsItsOwnStop(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	help := nodeByID(t, root, "help")
	parts := Parts(root, opened{"m"})
	st := Select(parts, Selection{Key: help.Key, Set: true}, "Space", 1)
	if st.Open != help || st.Close != nil || st.Press != nil {
		t.Errorf("Space on the Modal with a Text trigger: %+v", st)
	}
	inner := Parts(root, opened{"m", "help"})
	if got, want := ids(inner), []string{"help", "helpBody"}; !slices.Equal(got, want) || inner[0].Modal != help {
		t.Errorf("with both open, the stops are %v of %v, want %v", got, inner[0].Modal.ID, want)
	}
	if st := Select(inner, Selection{}, "Escape", 1); st.Close != help {
		t.Errorf("Escape closes %v, not the inner Modal", st.Close)
	}
}

// A Modal in a List's row gives the rows of its trigger, or is a row
// itself when its trigger has no stop.
func TestAModalInAListIsARowOfIt(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":["a","b"]},`+
		`{"id":"a","component":"Modal","trigger":"at","content":"ac"},{"id":"at","component":"Text","text":"row"},{"id":"ac","component":"Text","text":"in"},`+
		`{"id":"b","component":"Modal","trigger":"bt","content":"bc"},{"id":"bt","component":"Button","child":"btt","action":{"event":{"name":"go"}}},`+
		`{"id":"btt","component":"Text","text":"go"},{"id":"bc","component":"Text","text":"in"}`, ""), false)
	parts := Parts(root, opened{})
	if len(parts) != 1 || !slices.Equal(ids(parts), []string{"a", "bt"}) {
		t.Fatalf("parts %v", ids(parts))
	}
	if r := parts[0].Rows; r[0].Opens != root.Children[0] || r[1].Opens != root.Children[1] || r[1].Child != 1 {
		t.Errorf("rows %+v", r)
	}
}

func nodeByID(t *testing.T, root *Node, id string) *Node {
	t.Helper()
	var found *Node
	var walk func(*Node)
	walk = func(n *Node) {
		if n.ID == id {
			found = n
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	if found == nil {
		t.Fatalf("no node %q", id)
	}
	return found
}

// After a Modal closes, the selection goes back to its trigger: to the
// stop that opened it, or else the trigger's first stop, also when the
// pointer opened it from no selection.
func TestTheSelectionGoesBackToTheTriggerWhenAModalCloses(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, renameModal, `{"n":"a"}`), false)
	m, help := root.Children[0], nodeByID(t, root, "help")
	closed := Parts(root, opened{})
	open := Selection{Key: m.Children[0].Key, Set: true}
	for _, prev := range []Selection{open, {}, {Key: root.Children[1].Key, Set: true}} {
		if got := Closed(closed, m, prev); got != open {
			t.Errorf("from %+v: %+v, want the trigger's Button", prev, got)
		}
	}
	inner := Parts(root, opened{"m"})
	if got := Closed(inner, help, Selection{}); got != (Selection{Key: help.Key, Set: true}) {
		t.Errorf("after the inner Modal: %+v, want the Modal that is its own trigger", got)
	}
}
