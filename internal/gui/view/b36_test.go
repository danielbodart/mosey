package view

import (
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// B36: a TextField's placeholder and a component's @accessibility
// resolve against the data model, as its other properties do.
func TestAPlaceholderAndAccessibilityResolveFromTheDataModel(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"TextField","label":"Name","value":{"@path":"/v"},"placeholder":{"@path":"/hint"},`+
		`"@accessibility":{"label":{"@path":"/l"},"description":"Your name","live":"assertive","hidden":{"@path":"/h"}}}`,
		`{"hint":"Ada","l":"Full name","h":true}`)
	root, _ := Build(s, false)
	if root.Placeholder != "Ada" {
		t.Errorf("the placeholder is %q", root.Placeholder)
	}
	want := Access{Label: "Full name", Description: "Your name", Live: "assertive", Hidden: true}
	if root.Access == nil || *root.Access != want {
		t.Errorf("the accessibility is %+v, want %+v", root.Access, want)
	}
	plain, _ := Build(surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Text","text":"x"}`, ""), false)
	if plain.Access != nil || plain.Placeholder != "" {
		t.Errorf("a component without them has %+v, %q", plain.Access, plain.Placeholder)
	}
}

// B36: an event's userMessage resolves at the press, from the data that
// the user sees, a binding and a call alike. A call that fails stops the
// press, as one in the context does.
func TestAUserMessageResolvesAtThePress(t *testing.T) {
	for name, c := range map[string]struct {
		msg, want string
		fails     bool
	}{
		"a literal": {`"Sent"`, "Sent", false},
		"a binding": {`{"@path":"/n"}`, "3", false},
		"a call":    {`{"@call":"formatString","args":{"value":"Sent ${/n} files"}}`, "Sent 3 files", false},
		"a failure": {`{"@call":"formatNumber","args":{"value":{"@call":"@index"}}}`, "", true},
	} {
		comps := `{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","userMessage":` + c.msg + `}}},` +
			`{"id":"l","component":"Text","text":"Go"}`
		m, err := a2ui.CheckJSONLine([]byte(createLine(comps, `{"n":3}`)), a2ui.Remote)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s, err := a2ui.NewSurface(7, m)
		if err != nil {
			t.Fatal(err)
		}
		root, _ := Build(s, false)
		if c.fails {
			if root.ActionErr == nil {
				t.Errorf("%s: the press goes", name)
			}
			continue
		}
		if root.ActionErr != nil || !root.Action.HasUserMessage || root.Action.UserMessage != c.want {
			t.Errorf("%s: %q, %v, %v", name, root.Action.UserMessage, root.Action.HasUserMessage, root.ActionErr)
		}
	}
	plain, _ := Build(surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go"}}},{"id":"l","component":"Text","text":"Go"}`, ""), false)
	if plain.Action.HasUserMessage {
		t.Error("an event without a userMessage has one")
	}
}
