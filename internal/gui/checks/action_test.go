package checks

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// actionOf is the call of a Button's action in the functionCall form,
// read by a2ui, with data as the data model.
func actionOf(t testing.TB, call, data string) (*a2ui.Call, a2ui.Value) {
	t.Helper()
	s := surface(t, `{"id":"root","component":"Button","child":"l","action":{"functionCall":`+call+`}},`+
		`{"id":"l","component":"Text","text":"Go"}`, data)
	for _, p := range s.Components["root"].Props {
		if p.Action.Call != nil {
			return p.Action.Call, s.Data
		}
	}
	t.Fatalf("no action call in %s", call)
	return nil, a2ui.Value{}
}

// Act gives exactly the URL that openUrl's url resolves to: a literal, a
// binding, or what a call makes, in the press's scope.
func TestActGivesTheURLThatTheArgumentResolvesTo(t *testing.T) {
	data := `{"u":"https://example.com/a?b=c#d","id":"p 1","rows":[{"u":"https://row.example/"}]}`
	for call, want := range map[string]string{
		`{"@call":"openUrl","args":{"url":"https://example.com/docs"}}`:                                                   "https://example.com/docs",
		`{"@call":"openUrl","args":{"url":{"@path":"/u"}}}`:                                                               "https://example.com/a?b=c#d",
		`{"@call":"openUrl","args":{"url":{"@call":"formatString","args":{"value":"https://example.com/plans/${/id}"}}}}`: "https://example.com/plans/p 1",
		// The link policy, not the evaluator, judges the URL.
		`{"@call":"openUrl","args":{"url":"mailto:a@b.example"}}`: "mailto:a@b.example",
	} {
		c, d := actionOf(t, call, data)
		got, err := NewEnv(d, nil, userenv.Locale{}).Act(c, Root)
		if err != nil || got != want {
			t.Errorf("%s: Act = %q, %v, want %q", call, got, err, want)
		}
	}
	c, d := actionOf(t, `{"@call":"openUrl","args":{"url":{"@path":"u"}}}`, data)
	row, _ := a2ui.ParsePointer("/rows/0")
	if got, err := NewEnv(d, nil, userenv.Locale{}).Act(c, Scope{Row: row, Index: 0}); err != nil || got != "https://row.example/" {
		t.Errorf("a row's url: Act = %q, %v", got, err)
	}
}

// A url that does not resolve to a string opens nothing: the press fails,
// and the data is as it was.
func TestAURLThatIsNotAStringOpensNothing(t *testing.T) {
	data := `{"n":7,"o":{"u":"https://example.com/"}}`
	for _, path := range []string{"/n", "/o", "/missing"} {
		c, d := actionOf(t, `{"@call":"openUrl","args":{"url":{"@path":"`+path+`"}}}`, data)
		before := a2ui.AppendValueJSON(nil, d)
		got, err := NewEnv(d, nil, userenv.Locale{}).Act(c, Root)
		if err == nil || got != "" {
			t.Errorf("%s: Act = %q, %v, want a failure", path, got, err)
		}
		if after := a2ui.AppendValueJSON(nil, d); string(after) != string(before) {
			t.Errorf("%s: the data changed from %s to %s", path, before, after)
		}
	}
}

// An action may call a function that gives a value [A2UI: an Action's
// functionCall is any FunctionCall]: it opens nothing.
func TestAnActionCallThatGivesAValueOpensNothing(t *testing.T) {
	c, d := actionOf(t, `{"@call":"formatString","args":{"value":"https://example.com/"}}`, `{}`)
	if got, err := NewEnv(d, nil, userenv.Locale{}).Act(c, Root); err != nil || got != "" {
		t.Errorf("Act = %q, %v, want nothing to open", got, err)
	}
}

// openUrl runs only as an action's own call at a press: as a value, or
// inside another call's argument at a press, it is blocked [A2UI
// requiresUserActivation]. a2ui refuses such lines; the evaluator holds
// the rule again.
func TestOpenUrlOutsideAnActionsPressIsBlocked(t *testing.T) {
	open, _ := a2ui.LookupFunction("openUrl")
	not, _ := a2ui.LookupFunction("not")
	c := &a2ui.Call{Fn: open.Code, Args: []a2ui.Arg{{Index: 1, Value: a2ui.Dyn{Lit: a2ui.StringValue("https://example.com/")}}}}
	if _, err := NewEnv(a2ui.Value{}, nil, userenv.Locale{}).Call(c, Root); !errors.Is(err, ErrActivation) {
		t.Errorf("openUrl as a value: %v, want ErrActivation", err)
	}
	nested := &a2ui.Call{Fn: not.Code, Args: []a2ui.Arg{{Index: 1, Value: a2ui.Dyn{Call: c}}}}
	if _, err := NewEnv(a2ui.Value{}, nil, userenv.Locale{}).Act(nested, Root); !errors.Is(err, ErrActivation) {
		t.Errorf("openUrl inside an action's call: %v, want ErrActivation", err)
	}
	e := NewEnv(a2ui.Value{}, nil, userenv.Locale{})
	if _, err := e.Act(c, Root); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call(c, Root); !errors.Is(err, ErrActivation) {
		t.Errorf("openUrl as a value after a press: %v, want ErrActivation", err)
	}
}
