package a2ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The A2UI forms that B36 takes (docs/plans/base-catalog-and-themes.md):
// a TextField's placeholder, @accessibility, @metadata and an event's
// userMessage.

const b36Field = `{"id":"f","component":"TextField","label":"Name","value":{"@path":"/v"},"placeholder":"Ada",` +
	`"@accessibility":{"label":{"@path":"/l"},"description":"Your name","live":"polite","hidden":{"@path":"/h"}},` +
	`"@metadata":{"extensions":{"vendor_x":{"a":1}}}}`

const b36Button = `{"id":"b","component":"Button","child":"bl","action":{"event":{"name":"go","userMessage":{"@path":"/m"},"context":{"v":{"@path":"/v"}}}}}`

// B36: each form reads from a socket line, crosses the wire and reads
// back as the same surface.
func TestThePlaceholderAccessibilityAndUserMessageCrossTheWire(t *testing.T) {
	s := surfaceOf(t, 1, create(column("root", "f", "b"), b36Field, b36Button, text("bl")))
	f := s.Components["f"]
	pd, _ := f.Def().Prop("placeholder")
	if p, ok := f.Prop(pd.Index); !ok || p.Dyn.Lit.S != "Ada" {
		t.Fatalf("the placeholder is %+v, want Ada", p)
	}
	acc, ok := f.Prop(AccessIndex)
	if !ok || acc.Access == nil || acc.Access.Live != "polite" || acc.Access.Label == nil || !acc.Access.Label.Bound ||
		acc.Access.Description == nil || acc.Access.Description.Lit.S != "Your name" || acc.Access.Hidden == nil {
		t.Fatalf("@accessibility is %+v", acc)
	}
	ap, _ := s.Components["b"].Def().Prop("action")
	act, _ := s.Components["b"].Prop(ap.Index)
	if act.Action.UserMessage == nil || act.Action.UserMessage.Path != "/m" {
		t.Fatalf("the userMessage is %+v", act.Action.UserMessage)
	}
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
}

// B36: @metadata is checked and dropped. A surface with it is the
// surface without it.
func TestAComponentsMetadataIsTakenAndDropped(t *testing.T) {
	with := surfaceOf(t, 1, create(`{"id":"root","component":"Text","text":"x","@metadata":{"extensions":{"vendor_x":[1,{"b":null}]}}}`))
	without := surfaceOf(t, 1, create(text("root")))
	if !with.Equal(without) {
		t.Fatal("@metadata changed the surface")
	}
}

// B36: @accessibility, @metadata and userMessage keep A2UI's shapes:
// anything else is refused.
func TestABadAccessibilityMetadataOrUserMessageIsRefused(t *testing.T) {
	for name, c := range map[string]string{
		"an unknown accessibility member":        `{"id":"root","component":"Text","text":"x","@accessibility":{"role":"button"}}`,
		"an unknown live":                        `{"id":"root","component":"Text","text":"x","@accessibility":{"live":"loud"}}`,
		"a hidden that is a string":              `{"id":"root","component":"Text","text":"x","@accessibility":{"hidden":"yes"}}`,
		"a label that is a number":               `{"id":"root","component":"Text","text":"x","@accessibility":{"label":1}}`,
		"accessibility that is a list":           `{"id":"root","component":"Text","text":"x","@accessibility":[]}`,
		"metadata with another member":           `{"id":"root","component":"Text","text":"x","@metadata":{"other":1}}`,
		"extensions that are a list":             `{"id":"root","component":"Text","text":"x","@metadata":{"extensions":[]}}`,
		"an extension key that is no identifier": `{"id":"root","component":"Text","text":"x","@metadata":{"extensions":{"a b":1}}}`,
		"a userMessage that is a number":         `{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","userMessage":1}}}`,
		"a placeholder that is a boolean":        `{"id":"root","component":"TextField","label":"N","value":"","placeholder":true}`,
	} {
		if _, err := CheckJSONLine(lf([]byte(create(c))), Remote); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// B36: on the wire, an @accessibility member of a later release, or a
// live that this build does not know, is skipped, as an optional prop is.
// A member twice is malformed.
func TestAnUnknownAccessibilityMemberIsSkipped(t *testing.T) {
	label := StringValue("L")
	body := wireAccess(nil, &Access{Label: &Dyn{Lit: label}})
	for name, extra := range map[string][]byte{
		"member 9":   append(tlv.AppendUvarint(nil, 9), tlv.AppendBytes(nil, []byte{1, 2})...),
		"live place": append(tlv.AppendUvarint(nil, accessLive), tlv.AppendBytes(nil, tlv.AppendUvarint(nil, 7))...),
	} {
		var d decoder
		got, err := d.readAccess(tlv.NewReader(append(append([]byte(nil), body...), extra...)))
		if err != nil || got.Label == nil || got.Label.Lit.S != "L" || got.Live != "" || !d.lossy {
			t.Errorf("%s: %+v, %v, lossy %v", name, got, err, d.lossy)
		}
	}
	var d decoder
	if _, err := d.readAccess(tlv.NewReader(append(append([]byte(nil), body...), body...))); err == nil {
		t.Error("a member twice is taken")
	}
}

// B36: the userMessage goes to the owner in A2UI's member, after the
// source component's id, as text that any JSON reader reads back.
func TestAnEventsUserMessageReachesTheOwnersLine(t *testing.T) {
	at := time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC)
	msg := "Sent \"3\" files\nto é"
	e := NewEvents()
	if err := e.Act(ActionEvent{Seq: 1, Name: "go", Source: "b", Context: ObjectOf(), UserMessage: msg, HasUserMessage: true}); err != nil {
		t.Fatal(err)
	}
	got := e.Since(0)[0].Action
	if !got.HasUserMessage || got.UserMessage != msg {
		t.Fatalf("the event read back with %q, %v", got.UserMessage, got.HasUserMessage)
	}
	line := AppendActionLine(nil, "s", got, at, nil)
	var v struct {
		Action struct {
			UserMessage *string `json:"userMessage"`
		} `json:"action"`
	}
	if err := json.Unmarshal(line, &v); err != nil || v.Action.UserMessage == nil || *v.Action.UserMessage != msg {
		t.Fatalf("the line %s gives %v, %v", line, v.Action.UserMessage, err)
	}
	if plain := AppendActionLine(nil, "s", press(1, "go", "b"), at, nil); strings.Contains(string(plain), "userMessage") {
		t.Fatalf("an event without a userMessage has one: %s", plain)
	}
}

// B36, ui.md §5.6: no log shows the userMessage of a marked event, and
// a log of another one quotes it, so it adds no line.
func TestAUserMessageNeverShowsInALogOfAMarkedEvent(t *testing.T) {
	a := ActionEvent{Name: "ok", Source: "ok", Context: ObjectOf(), UserMessage: "the secret", HasUserMessage: true, Secret: true}
	if s := fmt.Sprint(a); strings.Contains(s, "the secret") {
		t.Fatalf("a marked event logs its userMessage: %s", s)
	}
	a.Secret, a.UserMessage = false, "two\nlines"
	if s := fmt.Sprint(a); strings.Contains(s, "\n") {
		t.Fatalf("a userMessage adds a line to a log: %s", s)
	}
}

// B36: a userMessage longer than tlv.MaxString is no event: the renderer
// sends nothing, and the stream is as it was.
func TestAUserMessageOverMaxStringIsNotSent(t *testing.T) {
	e := NewEvents()
	err := e.Act(ActionEvent{Name: "go", Source: "b", Context: ObjectOf(), UserMessage: strings.Repeat("x", tlv.MaxString+1), HasUserMessage: true})
	if err == nil || e.Len() != 0 {
		t.Fatalf("%v, %d events", err, e.Len())
	}
}
