package a2ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// create is a createSurface line with the given components.
func create(components ...string) string {
	return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"components":[` + strings.Join(components, ",") + `]}}`
}

func text(id string) string { return `{"id":"` + id + `","component":"Text","text":"x"}` }

func column(id string, children ...string) string {
	return `{"id":"` + id + `","component":"Column","children":["` + strings.Join(children, `","`) + `"]}`
}

func newSurface(t *testing.T, line string) (*Surface, error) {
	t.Helper()
	return NewSurface(1, mustCheck(t, line, Remote))
}

func TestASurfaceThatBreaksTheTreeRulesIsRefused(t *testing.T) {
	for name, line := range map[string]string{
		"no root":            create(text("title")),
		"a missing child":    create(column("root", "title")),
		"a missing template": create(`{"id":"root","component":"List","children":{"componentId":"row","path":"/rows"}}`),
		"a missing label":    create(`{"id":"root","component":"Button","child":"label","action":{"event":{"name":"go"}}}`),
		"a cycle":            create(column("root", "a"), column("a", "b"), column("b", "a")),
		"a cycle to itself":  create(column("root", "root")),
		"a cycle off root":   create(text("root"), column("a", "b"), column("b", "a")),
	} {
		if _, err := newSurface(t, line); !errors.Is(err, errModel) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

func TestASurfaceWithNoComponentsIsValidAndOneWithATreeIs(t *testing.T) {
	if _, err := newSurface(t, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`}}`); err != nil {
		t.Errorf("a surface with no components: %v", err)
	}
	if _, err := newSurface(t, create(column("root", "a", "b"), column("a", "t"), text("b"), text("t"))); err != nil {
		t.Errorf("a tree: %v", err)
	}
}

func list(id, row string) string {
	return `{"id":"` + id + `","component":"List","children":{"componentId":"` + row + `","path":"/rows"}}`
}

func button(id, label string) string {
	return `{"id":"` + id + `","component":"Button","child":"` + label + `","action":{"event":{"name":"go"}}}`
}

// The components form a strict tree (ui.md §5.3 step 3, Dan 2026-12-12):
// each id is named as a child at most once, in all the children lists and
// child properties, so each component has at most one parent. A template
// names its row once, and is the only reuse.
func TestAComponentWithTwoParentsIsRefusedAndATemplateIsTheOnlyReuse(t *testing.T) {
	for name, line := range map[string]string{
		"two parents":                  create(column("root", "a", "b"), column("a", "t"), column("b", "t"), text("t")),
		"twice in one list":            create(column("root", "t", "t"), text("t")),
		"a label and a list":           create(column("root", "b", "t"), button("b", "t"), text("t")),
		"a template's row in a list":   create(column("root", "l", "row"), list("l", "row"), text("row")),
		"two templates of one row":     create(column("root", "l", "m"), list("l", "row"), list("m", "row"), text("row")),
		"a label that is also a child": create(column("root", "b", "c"), button("b", "t"), button("c", "t"), text("t")),
		"root as a child":              create(column("x", "root"), text("root")),
		"root as its own child":        create(column("root", "root")),
	} {
		if _, err := newSurface(t, line); !errors.Is(err, errNotTree) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if _, err := newSurface(t, create(column("root", "l"), list("l", "row"), button("row", "label"), text("label"))); err != nil {
		t.Errorf("a template: %v", err)
	}
	// An update that gives a component a second parent is refused whole.
	s, err := newSurface(t, create(column("root", "a", "b"), column("a", "t"), text("b"), text("t")))
	if err != nil {
		t.Fatal(err)
	}
	up := `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[` + column("b", "t") + `]}}`
	if _, err := s.Apply(mustCheck(t, up, Remote)); !errors.Is(err, errNotTree) {
		t.Errorf("a second parent by an update: %v, want a refusal", err)
	}
}

// chain is a component tree of the given number of levels, root included.
func chain(levels int) string {
	var cs []string
	for i := 1; i < levels; i++ {
		id := fmt.Sprintf("c%d", i)
		if i == 1 {
			cs = append(cs, column("root", id))
		} else {
			cs = append(cs, column(fmt.Sprintf("c%d", i-1), id))
		}
	}
	return create(append(cs, text(fmt.Sprintf("c%d", levels-1)))...)
}

func TestTheComponentTreeIsAtMostMaxDepthLevels(t *testing.T) {
	if _, err := newSurface(t, chain(tlv.MaxDepth)); err != nil {
		t.Errorf("%d levels: %v", tlv.MaxDepth, err)
	}
	if _, err := newSurface(t, chain(tlv.MaxDepth+1)); !errors.Is(err, errModel) {
		t.Errorf("%d levels: %v, want a refusal", tlv.MaxDepth+1, err)
	}
}

func TestUpdateComponentsReplacesByIDAndNeverChangesTheSurface(t *testing.T) {
	s, err := newSurface(t, create(column("root", "a"), text("a")))
	if err != nil {
		t.Fatal(err)
	}
	before := surfaceJSON(s)
	n, err := s.Apply(mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+column("a", "b")+`,`+text("b")+`]}}`, Remote))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(surfaceJSON(s), before) {
		t.Error("Apply changed the surface")
	}
	if len(n.Components) != 3 || n.Components["a"].Type != 1 || n.Components["root"] != s.Components["root"] {
		t.Errorf("the new surface's components: %v", n.Components)
	}
	// An update that leaves a child missing is refused whole.
	if _, err := s.Apply(mustCheck(t, `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[`+column("a", "gone")+`]}}`, Remote)); !errors.Is(err, errModel) {
		t.Errorf("a missing child after an update: %v", err)
	}
}

func data(t *testing.T, s *Surface, path, value string) (*Surface, error) {
	t.Helper()
	return s.Apply(mustCheck(t, `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"`+path+`","value":`+value+`}}`, Remote))
}

func TestUpdateDataModelUpsertsAndANullDeletes(t *testing.T) {
	s, err := NewSurface(1, mustCheck(t, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"dataModel":{"rows":[1,2]}}}`, Remote))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ path, value, want string }{
		{"/rows/2", "3", `{"rows":[1,2,3]}`},
		{"/rows/0", "null", `{"rows":[2]}`},
		{"/a/b", `"x"`, `{"a":{"b":"x"},"rows":[1,2]}`},
		{"/missing/deep", "null", `{"rows":[1,2]}`},
		{"/", `{"z":true}`, `{"z":true}`},
		{"/", "null", `{}`},
	} {
		n, err := data(t, s, step.path, step.value)
		if err != nil {
			t.Fatalf("%s = %s: %v", step.path, step.value, err)
		}
		if got := string(AppendValueJSON(nil, n.Data)); got != step.want {
			t.Errorf("%s = %s gives %s, want %s", step.path, step.value, got, step.want)
		}
	}
	if got := string(AppendValueJSON(nil, s.Data)); got != `{"rows":[1,2]}` {
		t.Errorf("the surface's own data model changed to %s", got)
	}
	for _, path := range []string{"/rows/3", "/rows/01", "/rows/-", "/rows/0/x"} {
		if _, err := data(t, s, path, "1"); !errors.Is(err, errModel) {
			t.Errorf("%s: %v, want a refusal", path, err)
		}
	}
}

// A data change can make a value that is too large although the message
// is not: the result is held to the value rules (ui.md §5.3 step 5).
func TestADataChangeThatBreaksABoundIsRefused(t *testing.T) {
	deep := strings.Repeat("[", tlv.MaxDepth-1) + strings.Repeat("]", tlv.MaxDepth-1)
	s, err := NewSurface(1, mustCheck(t, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"dataModel":{"a":{}}}}`, Remote))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data(t, s, "/b", deep); err != nil {
		t.Errorf("a value of %d levels at the root's member: %v", tlv.MaxDepth-1, err)
	}
	if _, err := data(t, s, "/a/b", deep); !errors.Is(err, errModel) {
		t.Errorf("a value one level deeper: %v, want a refusal", err)
	}
	items := "[" + strings.TrimSuffix(strings.Repeat("0,", tlv.MaxItems), ",") + "]"
	full, err := data(t, s, "/list", items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data(t, full, fmt.Sprintf("/list/%d", tlv.MaxItems), "0"); !errors.Is(err, errModel) {
		t.Errorf("item %d: %v, want a refusal", tlv.MaxItems+1, err)
	}
}

// The key names are W3C KeyboardEvent.key names, "Space" for the space
// bar, an upper-case letter, a digit or ASCII punctuation, a lookup in a
// fixed table, with the modifiers Ctrl, Shift, Alt and Super in that
// order, each at most once (ui.md §12, Dan 2026-12-12). Gio's names that
// the standard spells otherwise are not names.
func TestTheKeyGrammarTakesW3CKeyNamesSpaceAndModifiersInOrderOnce(t *testing.T) {
	for k, ok := range map[string]bool{
		"A": true, "0": true, "Ctrl+Shift+N": true, "Ctrl+=": true, "Ctrl++": true, "Ctrl+-": true,
		"Shift+PageUp": true, "Ctrl+Shift+Alt+Super+F12": true, "+": true, "Ctrl+Tab": true, "F1": true,
		"Enter": true, "Tab": true, "Escape": true, "Backspace": true, "Delete": true, "ArrowUp": true,
		"ArrowDown": true, "ArrowLeft": true, "Alt+ArrowRight": true, "PageDown": true, "Home": true, "End": true,
		"Space": true, "Ctrl+Space": true, "Ctrl+Shift+Space": true, "Z": true, "9": true, "~": true, "!": true,
		"a": false, "Shift+Ctrl+N": false, "Ctrl+Ctrl+N": false, "Ctrl+": false, "": false, " ": false,
		"F13": false, "F0": false, "Ctrl": false, "⏎": false, "Ctrl+Shift": false, "Meta+A": false,
		"Return": false, "UpArrow": false, "DeleteBackward": false, "space": false, "Ctrl+ ": false, "z": false, "Ctrl+z": false, "enter": false,
		"ctrl+A": false, "Ctrl-A": false, "Ctrl+A+B": false, "\x7f": false, "é": false,
	} {
		if ValidKey(k) != ok {
			t.Errorf("ValidKey(%q) = %v, want %v", k, !ok, ok)
		}
	}
}
