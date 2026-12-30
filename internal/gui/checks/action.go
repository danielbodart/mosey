package checks

import (
	"errors"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// ErrActivation is openUrl anywhere but as the call of an action at a
// press [A2UI a2ui_protocol.md: a function with requiresUserActivation
// "MUST only execute when triggered by an active user gesture"; in a
// passive binding or a check "the renderer MUST block execution"]. a2ui
// refuses such a line already (a void call fits no value's place); this
// is the evaluator's own guard, as it trusts no input.
var ErrActivation = errors.New("openUrl runs only as an action, at a press")

// Act runs c, the call of an action in A2UI's functionCall form, at a
// press, in the scope s [A2UI a2ui_protocol.md, "Local actions"]. It is
// pure, as every call here is: for openUrl it gives the URL to open, and
// the renderer opens it by its link policy (internal/gui/links), as a
// click on a terminal link. A call to another function runs, and its
// value goes nowhere, so open is "" [A2UI: an Action's functionCall is
// any FunctionCall]. A call that fails gives its error, and the press
// then does nothing.
//
// The url is a string: a literal, a binding or a call that gives one
// [A2UI basic catalog, openUrl: "type": "string", "format": "uri"]. It
// is at most MaxString bytes, as every string of the data model and
// every call's result is; the link policy bounds it further.
func (e *Env) Act(c *a2ui.Call, s Scope) (open string, err error) {
	e.press = true
	defer func() { e.press = false }()
	v, err := e.call(c, s, 1)
	if err != nil {
		return "", err
	}
	if def, _ := a2ui.LookupFunctionCode(c.Fn); def.Name != "openUrl" {
		return "", nil
	}
	return v.S, nil
}

// openURL is openUrl's body in the evaluator: the url, as a string
// value, when the call is an action's own call at a press (Act), and
// ErrActivation anywhere else, such as inside another call's argument.
func (e *Env) openURL(url a2ui.Value, depth int) (a2ui.Value, error) {
	if !e.press || depth != 1 {
		return a2ui.Value{}, ErrActivation
	}
	if url.Kind != a2ui.String {
		return a2ui.Value{}, errors.New("a url that is not a string")
	}
	return url, nil
}
