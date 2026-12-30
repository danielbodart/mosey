package view

import (
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// The functionCall form of an action [A2UI a2ui_protocol.md, "Local
// actions"] (§8.4 step 18 of docs/plans/base-catalog-and-themes.md).

// A Button whose action calls openUrl builds into a local press with the
// URL resolved from the data that the user sees, in its row's scope,
// and no event for the owner.
func TestAnOpenUrlButtonHoldsItsResolvedURLAndNoEvent(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["lit","list"]},`+
		`{"id":"lit","component":"Button","child":"ll","action":{"functionCall":{"@call":"openUrl","args":{"url":"https://example.com/docs"}}}},`+
		`{"id":"ll","component":"Text","text":"Docs"},`+
		`{"id":"list","component":"List","children":{"componentId":"row","path":"/rows"}},`+
		`{"id":"row","component":"Button","child":"rl","action":{"functionCall":{"@call":"openUrl","args":{"url":`+
		`{"@call":"formatString","args":{"value":"https://example.com/p/${id}"}}}}}},`+
		`{"id":"rl","component":"Text","text":{"@path":"id"}}`, `{"rows":[{"id":"a"},{"id":"b"}]}`)
	root, _ := Build(s, false)
	lit := nodeByID(t, root, "lit")
	if !lit.Local || lit.OpenURL != "https://example.com/docs" || lit.ActionErr != nil || lit.Action.Name != "" {
		t.Errorf("the literal Button is %+v", lit)
	}
	list := nodeByID(t, root, "list")
	for i, want := range []string{"https://example.com/p/a", "https://example.com/p/b"} {
		r := list.Children[i]
		if !r.Local || r.OpenURL != want || r.ActionErr != nil || r.Action.Context.Kind != a2ui.Null {
			t.Errorf("row %d is %+v, want the URL %s", i, r, want)
		}
	}
}

// A url that is not a string fails the press: the node says why, and
// holds no URL.
func TestAnOpenUrlButtonWhoseURLIsNotAStringHoldsTheFailure(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Button","child":"l","action":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"/n"}}}}},`+
		`{"id":"l","component":"Text","text":"Go"}`, `{"n":7}`)
	root, _ := Build(s, false)
	if !root.Local || root.OpenURL != "" || root.ActionErr == nil {
		t.Errorf("the Button is %+v, want a failed local press", root)
	}
}

// A FileChooser's confirm Button takes the chooser's action in either
// form, as a Button does.
func TestAFileChoosersConfirmTakesAnOpenUrlAction(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"FileChooser","directory":"/home/dan/",`+chooserEntries+`,`+
		`"action":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"/u"}}}},"value":{"@path":"/files"}}`,
		`{"u":"https://example.com/help","files":[]}`)
	root, _ := Build(s, false)
	ok := root.Children[len(root.Children)-1]
	if ok.File != FileConfirm || !ok.Local || ok.OpenURL != "https://example.com/help" || ok.Action.Name != "" {
		t.Errorf("the confirm part is %+v", ok)
	}
}

// A key whose action calls openUrl gives its URL from KeyCall, resolved
// at the root, and KeyAction gives no event for it.
func TestAKeyThatCallsOpenUrlGivesItsURLAndNoEvent(t *testing.T) {
	line := `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `",` +
		`"components":[{"id":"root","component":"Text","text":"x"}],"dataModel":{"u":"https://example.com/k"},` +
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+O":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"/u"}}}}}}}}}` + "\n"
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(7, m)
	if err != nil {
		t.Fatal(err)
	}
	k := s.Keys[0].Action
	if open, err := KeyCall(s, k, userenv.Locale{}); err != nil || open != "https://example.com/k" {
		t.Errorf("KeyCall = %q, %v", open, err)
	}
	if ev, err := KeyAction(s, k, userenv.Locale{}); err == nil || ev.Name != "" || ev.Context.Kind == a2ui.Object {
		t.Errorf("KeyAction of a call = %+v, %v, want no event", ev, err)
	}
}
