package view

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/checks"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// A TextField with a required and a regex check is invalid while its
// text breaks one, and has the message of each check that fails, in
// order; it is valid once its text passes both (B9, A2UI CheckRule).
func TestATextFieldsFailedChecksGiveItsMessages(t *testing.T) {
	field := `{"id":"root","component":"TextField","label":"Code","value":{"@path":"/code"},"@checks":[` +
		`{"condition":{"@call":"required","args":{"value":{"@path":"/code"}}},"message":"Enter a code"},` +
		`{"condition":{"@call":"regex","args":{"value":{"@path":"/code"},"pattern":"^[A-Z]{3}$"}},"message":"Three capitals"}]}`
	for data, want := range map[string][]string{
		`{"code":""}`:    {"Enter a code", "Three capitals"},
		`{"code":"ab"}`:  {"Three capitals"},
		`{"code":"ABC"}`: nil,
	} {
		root, _ := Build(surfaceOf(t, a2ui.Remote, field, data), false)
		var got []string
		for _, m := range root.Messages {
			got = append(got, m.Text)
		}
		if !slices.Equal(got, want) || root.Invalid != (want != nil) {
			t.Errorf("%s: invalid %v, messages %q, want %q", data, root.Invalid, got, want)
		}
	}
}

// A Button whose check fails is Invalid, which disables it [A2UI
// web_core Button].
func TestAButtonWithAFailedCheckIsInvalid(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go"}},`+
		`"@checks":[{"condition":{"@path":"/ready"}}]},{"id":"l","component":"Text","text":"Go"}`, `{"ready":false}`)
	root, _ := Build(s, false)
	if !root.Invalid || len(root.Messages) != 1 || root.Messages[0].Text != checks.DefaultMessage {
		t.Errorf("%+v", root)
	}
}

// @index gives each row of a List template its place, from 0, and a
// call in a Text gives its result [A2UI conformance core/
// index_function.yaml, test_index_function_in_collection_loop and
// test_index_function_with_offset].
func TestIndexGivesEachTemplateRowItsPlace(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":{"path":"/tasks","componentId":"row"}},`+
		`{"id":"row","component":"Row","children":["i","n","t"]},`+
		`{"id":"i","component":"Text","text":{"@call":"@index","args":{}}},`+
		`{"id":"n","component":"Text","text":{"@call":"@index","args":{"offset":1}}},`+
		`{"id":"t","component":"Text","text":{"@call":"formatString","args":{"value":"${@index(offset: 1)}. ${/title}: ${}"}}}`,
		`{"title":"Tasks","tasks":["Buy Milk","Clean Kitchen","Pay Bills"]}`)
	root, _ := Build(s, false)
	want := [][3]string{{"0", "1", "1. Tasks: "}, {"1", "2", "2. Tasks: "}, {"2", "3", "3. Tasks: "}}
	if len(root.Children) != len(want) {
		t.Fatalf("%d rows", len(root.Children))
	}
	for i, row := range root.Children {
		k := row.Children
		if got := [3]string{k[0].Text, k[1].Text, k[2].Text}; got != want[i] {
			t.Errorf("row %d: %q, want %q", i, got, want[i])
		}
	}
}

// @index outside a template fails, so its Text is empty [A2UI: "This
// function MUST ONLY be available when evaluating template items within
// a list context"].
func TestIndexOutsideATemplateGivesNothing(t *testing.T) {
	root, _ := Build(surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Text","text":{"@call":"@index"}}`, ``), false)
	if root.Text != "" {
		t.Errorf("%q", root.Text)
	}
}

// A tree whose calls need more than an Env's bounds says so, and its
// calls past the bounds give nothing.
func TestATreePastItsBoundsSaysSo(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":{"path":"/rows","componentId":"r"}},`+
		`{"id":"r","component":"Text","text":{"@call":"regex","args":{"value":{"@path":"v"},"pattern":"(?:a|b){300}c"}}}`,
		`{"rows":[`+rows(64)+`]}`)
	root, _, spent := BuildCached(s, false, nil, userenv.Locale{})
	if !spent || root.Children[len(root.Children)-1].Text != "" {
		t.Errorf("spent %v, the last row %q", spent, root.Children[len(root.Children)-1].Text)
	}
}

func rows(n int) string {
	long := `{"v":"` + string(slices.Repeat([]byte("a"), 4000)) + `"}`
	out := long
	for range n - 1 {
		out += "," + long
	}
	return out
}

// A call in an action's context gives its value at the press (B24), as
// A2UI's own case does: formatString with a binding in the row, and
// @index with an offset [A2UI conformance actions.yaml].
func TestACallInAContextGivesItsValueAtThePress(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":{"componentId":"b","path":"/items"}},`+
		`{"id":"b","component":"Button","child":"l","action":{"event":{"name":"pick","context":{`+
		`"label":{"@call":"formatString","args":{"value":"Selected: ${title}"}},`+
		`"itemIndex":{"@call":"@index"},"oneBasedIndex":{"@call":"@index","args":{"offset":1}}}}}},`+
		`{"id":"l","component":"Text","text":{"@path":"title"}}`,
		`{"items":[{"title":"One"},{"title":"Two"}]}`)
	root, _ := Build(s, false)
	b := root.Children[1]
	if b.ActionErr != nil {
		t.Fatal(b.ActionErr)
	}
	if got := string(a2ui.AppendValueJSON(nil, b.Action.Context)); got != `{"itemIndex":1,"label":"Selected: Two","oneBasedIndex":2}` {
		t.Errorf("the context is %s", got)
	}
}

// A call of a context that fails stops the press: the Button and the
// key have the error, and no context (B24).
func TestACallInAContextThatFailsStopsThePress(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","context":{`+
		`"i":{"@call":"@index"}}}}},{"id":"l","component":"Text","text":"Go"}`, `{}`)
	root, _ := Build(s, false)
	if root.ActionErr == nil || root.Action.Context.Kind == a2ui.Object {
		t.Errorf("@index outside a template gave %+v, %v", root.Action, root.ActionErr)
	}
	p, _ := prop(s.Components["root"], "action")
	if ev, err := KeyAction(s, p.Action, userenv.Locale{}); err == nil || ev.Context.Kind == a2ui.Object {
		t.Errorf("a key with the same action gave %+v, %v", ev, err)
	}
}
