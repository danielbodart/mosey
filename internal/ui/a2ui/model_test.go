package a2ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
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
	// A component with two parents is not a cycle.
	if _, err := newSurface(t, create(column("root", "a", "b"), column("a", "t"), column("b", "t"), text("t"))); err != nil {
		t.Errorf("a shared child: %v", err)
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
	if _, err := newSurface(t, chain(MaxDepth)); err != nil {
		t.Errorf("%d levels: %v", MaxDepth, err)
	}
	if _, err := newSurface(t, chain(MaxDepth+1)); !errors.Is(err, errModel) {
		t.Errorf("%d levels: %v, want a refusal", MaxDepth+1, err)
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
		if got := string(n.Data.AppendJSON(nil)); got != step.want {
			t.Errorf("%s = %s gives %s, want %s", step.path, step.value, got, step.want)
		}
	}
	if got := string(s.Data.AppendJSON(nil)); got != `{"rows":[1,2]}` {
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
	deep := strings.Repeat("[", MaxDepth-1) + strings.Repeat("]", MaxDepth-1)
	s, err := NewSurface(1, mustCheck(t, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"dataModel":{"a":{}}}}`, Remote))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data(t, s, "/b", deep); err != nil {
		t.Errorf("a value of %d levels at the root's member: %v", MaxDepth-1, err)
	}
	if _, err := data(t, s, "/a/b", deep); !errors.Is(err, errModel) {
		t.Errorf("a value one level deeper: %v, want a refusal", err)
	}
	items := "[" + strings.TrimSuffix(strings.Repeat("0,", MaxItems), ",") + "]"
	full, err := data(t, s, "/list", items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data(t, full, fmt.Sprintf("/list/%d", MaxItems), "0"); !errors.Is(err, errModel) {
		t.Errorf("item %d: %v, want a refusal", MaxItems+1, err)
	}
}

func TestTheKeyGrammarTakesModifiersInOrderOnce(t *testing.T) {
	for k, ok := range map[string]bool{
		"A": true, "Ctrl+Shift+N": true, "Ctrl+=": true, "Ctrl++": true, "Ctrl+-": true, "Shift+PageUp": true,
		"Ctrl+Shift+Alt+Super+F12": true, "Return": true, "+": true, "Ctrl+Tab": true,
		"a": false, "Shift+Ctrl+N": false, "Ctrl+Ctrl+N": false, "Ctrl+": false, "": false, " ": false,
		"F13": false, "Ctrl": false, "⏎": false, "Ctrl+Shift": false, "Meta+A": false,
	} {
		if ValidKey(k) != ok {
			t.Errorf("ValidKey(%q) = %v, want %v", k, !ok, ok)
		}
	}
}
