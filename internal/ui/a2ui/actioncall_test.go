package a2ui

import (
	"errors"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The functionCall form of an action [A2UI common_types.json, Action;
// a2ui_protocol.md, "Local actions"] (§8.4 step 18 of
// docs/plans/base-catalog-and-themes.md).

// callButton is a Button whose action is the functionCall call.
func callButton(id, label, call string) string {
	return `{"id":"` + id + `","component":"Button","child":"` + label + `","action":{"functionCall":` + call + `}}`
}

var (
	openLiteral = callJSON("openUrl", `"url":"https://example.com/docs"`)
	openBound   = callJSON("openUrl", `"url":{"@path":"/url"}`)
	openMade    = callJSON("openUrl", `"url":`+callJSON("formatString", `"value":"https://example.com/plans/${/id}"`))
)

// An openUrl action, with a literal url, a bound one and one that a call
// makes, on Buttons and in mosey_keys, reads from JSON as a call with no
// event, crosses the wire and reads back from both as the same surface.
func TestAnOpenUrlActionCrossesTheJSONAndTheWire(t *testing.T) {
	line := `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"components":[` +
		column("root", "a", "b", "c") + `,` + callButton("a", "al", openLiteral) + `,` + text("al") + `,` +
		callButton("b", "bl", openBound) + `,` + text("bl") + `,` + callButton("c", "cl", openMade) + `,` + text("cl") +
		`],"dataModel":{"url":"https://example.com/a","id":"p1"},` +
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+O":{"functionCall":` + openBound + `}}}}}}`
	s := surfaceOf(t, 1, line)
	open, _ := LookupFunction("openUrl")
	for _, id := range []string{"a", "b", "c"} {
		c := s.Components[id]
		pd, _ := c.Def().Prop("action")
		var a Action
		for _, p := range c.Props {
			if p.Index == pd.Index {
				a = p.Action
			}
		}
		if a.Call == nil || a.Call.Fn != open.Code || a.Name != "" || a.Context != nil {
			t.Errorf("%s: the action reads as %+v, not a call to openUrl with no event", id, a)
		}
	}
	if len(s.Keys) != 1 || s.Keys[0].Action.Call == nil || s.Keys[0].Action.Call.Fn != open.Code {
		t.Errorf("the key reads as %+v, not a call to openUrl", s.Keys)
	}
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
}

// A2UI's Action is any FunctionCall, so an action may call a function
// that gives a value; the value goes nowhere.
func TestAnActionMayCallAFunctionThatGivesAValue(t *testing.T) {
	for _, call := range []string{required, format, `{"@call":"@index"}`} {
		s := surfaceOf(t, 1, create(callButton("root", "l", call), text("l")))
		roundTrip(t, NewSurfaces(), surfacesOf(t, s))
		agreeWithJSON(t, s)
	}
}

// Each rule of an action's call refuses the line that breaks it, and
// openUrl, which gives nothing, goes only in an action's functionCall
// [A2UI requiresUserActivation: never in a passive value or a check].
func TestAnActionCallThatBreaksARuleIsRefused(t *testing.T) {
	for name, action := range map[string]string{
		"an event and a call":     `{"event":{"name":"go"},"functionCall":` + openLiteral + `}`,
		"a member beside a call":  `{"functionCall":` + openLiteral + `,"userMessage":"x"}`,
		"a call that is a string": `{"functionCall":"openUrl"}`,
		"a call with no @call":    `{"functionCall":{"args":{"url":"https://example.com/"}}}`,
		"an unknown function":     `{"functionCall":` + callJSON("open", `"url":"https://example.com/"`) + `}`,
		"no url":                  `{"functionCall":` + callJSON("openUrl", ``) + `}`,
		"a number for the url":    `{"functionCall":` + callJSON("openUrl", `"url":7`) + `}`,
		"a list for the url":      `{"functionCall":` + callJSON("openUrl", `"url":["https://example.com/"]`) + `}`,
		"an unknown argument":     `{"functionCall":` + callJSON("openUrl", `"url":"https://example.com/","target":"_blank"`) + `}`,
		"openUrl in the url":      `{"functionCall":` + callJSON("openUrl", `"url":`+openLiteral) + `}`,
		"openUrl in a context":    `{"event":{"name":"go","context":{"u":` + openLiteral + `}}}`,
		"an unknown catalog":      `{"functionCall":{"@call":"openUrl","catalogId":"c","args":{"url":"https://example.com/"}}}`,
	} {
		line := create(`{"id":"root","component":"Button","child":"l","action":`+action+`}`, text("l"))
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for name, members := range map[string]string{
		"openUrl as a label":    `"label":` + openLiteral,
		"openUrl as a check":    checksOf(openLiteral),
		"openUrl in a call":     `"label":` + callJSON("formatString", `"value":`+openLiteral),
		"openUrl in mosey_keys": "",
	} {
		line := probeLine(members)
		if members == "" {
			line = `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"components":[` + text("root") +
				`],"metadata":{"extensions":{"mosey_keys":{"Enter":{"event":{"name":"k","context":{"u":` + openLiteral + `}}}}}}}}`
		}
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// wireOpen is the wire form of an action that calls openUrl with the
// url arg as its argument, after the name of 0 bytes (wireAction).
func wireOpen(arg Dyn) []byte {
	b := tlv.AppendStr(nil, "")
	b = tlv.AppendUvarint(b, 14)
	b = tlv.AppendUvarint(b, 1)
	b = tlv.AppendUvarint(b, 1)
	return wireDyn(b, arg)
}

// The wire takes no action call that a socket line could not give: a
// call that breaks a rule is malformed, and a function that this build
// does not know is a later release's.
func TestAnActionCallOnTheWireKeepsTheRulesOfTheJSON(t *testing.T) {
	a, err := readAction(tlv.NewReader(wireOpen(Dyn{Lit: StringValue("https://example.com/")})), false)
	if err != nil || a.Call == nil || a.Name != "" {
		t.Fatalf("the wire's openUrl action reads as %+v, %v", a, err)
	}
	for name, b := range map[string][]byte{
		"a number for the url": wireOpen(Dyn{Lit: NumberValue(7)}),
		"openUrl in the url":   wireOpen(Dyn{Call: &Call{Fn: 14, Args: []Arg{{Index: 1, Value: Dyn{Lit: StringValue("https://example.com/")}}}}}),
		"no url":               tlv.AppendUvarint(tlv.AppendUvarint(tlv.AppendStr(nil, ""), 14), 0),
	} {
		if _, err := readAction(tlv.NewReader(b), false); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s: %v, want malformed", name, err)
		}
	}
	unknown := tlv.AppendUvarint(tlv.AppendUvarint(tlv.AppendStr(nil, ""), 200), 0)
	if _, err := readAction(tlv.NewReader(unknown), false); !errors.Is(err, tlv.ErrUnknown) {
		t.Errorf("an unknown function: %v, want unknown", err)
	}
}

// An action's call counts in MaxCalls, as every call of a surface does.
func TestAnActionsCallCountsInMaxCalls(t *testing.T) {
	c := &Call{Fn: 14, Args: []Arg{{Index: 1, Value: Dyn{Call: &Call{Fn: 9, Args: []Arg{{Index: 1, Value: Dyn{Lit: StringValue("x")}}}}}}}}
	if n := (Action{Call: c}).calls(); n != 2 {
		t.Errorf("an action calling openUrl with a formatString counts %d calls, not 2", n)
	}
}

// A key whose action calls a function of a later release drops its
// binding alone, as a key name of a later release does (versioning.md
// §8.2 rule 5): the keys after it still read, and the decoder marks the
// read lossy.
func TestAKeyThatCallsAnUnknownFunctionDropsItsBindingAlone(t *testing.T) {
	later := tlv.AppendUvarint(tlv.AppendUvarint(tlv.AppendStr(nil, ""), 200), 0)
	inContext := tlv.AppendUvarint(tlv.AppendStr(nil, "k"), 1)
	inContext = tlv.AppendStr(inContext, "u")
	inContext = append(inContext, dynCall)
	inContext = tlv.AppendUvarint(tlv.AppendUvarint(inContext, 200), 0)
	b := tlv.AppendUvarint(nil, 3)
	b = tlv.AppendRecord(b, append(tlv.AppendStr(nil, "Ctrl+A"), later...))
	b = tlv.AppendRecord(b, append(tlv.AppendStr(nil, "Ctrl+B"), inContext...))
	b = tlv.AppendRecord(b, append(tlv.AppendStr(nil, "Ctrl+O"), wireOpen(Dyn{Lit: StringValue("https://example.com/")})...))
	var d decoder
	ks, err := d.readKeys(tlv.NewReader(b))
	if err != nil || len(ks) != 1 || ks[0].Key != "Ctrl+O" || ks[0].Action.Call == nil || !d.lossy {
		t.Fatalf("readKeys = %+v, %v, lossy %v; want Ctrl+O alone", ks, err, d.lossy)
	}
}
