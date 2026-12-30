package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// B36: an id is any valid UTF-8 of 1 to MaxID bytes with no control
// character: no C0, no DEL and no C1.
func TestAnIDIsAnyTextWithoutAControlCharacter(t *testing.T) {
	for _, id := range []string{"a", "1st", "a b", "a-b.c", "é 名前", `a/b "q"`, "\u202ertl", "\u200b", "x.eye", strings.Repeat("x", MaxID), "#L"} {
		if !validID(id) {
			t.Errorf("%q is refused", id)
		}
	}
	for _, id := range []string{"", "a\x00", "a\tb", "a\nb", "a\x7fb", "a\u0080b", "a\u009fb", "\xff", strings.Repeat("x", MaxID+1)} {
		if validID(id) {
			t.Errorf("%q is taken", id)
		}
	}
}

// B36: LogID leaves a plain id as it is, so a log line stays as it was,
// and quotes every other one with each byte outside printable ASCII
// escaped, so that no id adds a line or a field, or turns the text.
func TestLogIDEscapesEveryIDThatIsNotPlain(t *testing.T) {
	for in, want := range map[string]string{
		"root":           "root",
		"a-b.c_d":        "a-b.c_d",
		"a b":            `"a b"`,
		"x=1 source=y":   `"x=1 source=y"`,
		"a\"b":           `"a\"b"`,
		"\u202ertl":      `"\u202ertl"`,
		"é":              `"\u00e9"`,
		"two\nlines":     `"two\nlines"`,
		"":               `""`,
		"`code` *b* [l]": "\"`code` *b* [l]\"",
	} {
		if got := LogID(in); got != want {
			t.Errorf("LogID(%q) = %s, want %s", in, got, want)
		}
	}
}

// B36: an extension key is a UAX #31 identifier, as A2UI asks, not only
// its ASCII part.
func TestAnExtensionKeyIsAUnicodeIdentifier(t *testing.T) {
	for _, k := range []string{"mosey_group", "_x", "données", "名前", "a1", "e\u0301"} {
		if !validExtensionKey(k) {
			t.Errorf("%q is refused", k)
		}
	}
	for _, k := range []string{"", "1a", "a b", "a-b", "a.b", "\u0301a", "\u202ex"} {
		if validExtensionKey(k) {
			t.Errorf("%q is taken", k)
		}
	}
}

// B36: a component id with a space, a dot or a dash, or one that is not
// ASCII, reads from a line, crosses the wire, and is named so in the
// owner's action line.
func TestAnIDOfAnyTextCrossesTheWireAndReachesTheOwner(t *testing.T) {
	s := surfaceOf(t, 1, `{"version":"1.0","createSurface":{"surfaceId":"form-1.main",`+catalog+`,"components":[`+
		`{"id":"root","component":"Column","children":["send.form-1"]},`+
		`{"id":"send.form-1","component":"Button","child":"é 名前","action":{"event":{"name":"send it"}}},`+
		`{"id":"é 名前","component":"Text","text":"Go"}]}}`)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	line := AppendActionLine(nil, "form-1.main", ActionEvent{Seq: 1, Name: "send it", Source: "send.form-1", Context: ObjectOf()}, time.Unix(0, 0), nil)
	var v struct {
		Action struct {
			Name      string `json:"name"`
			SurfaceID string `json:"surfaceId"`
			Source    string `json:"sourceComponentId"`
		} `json:"action"`
	}
	if err := json.Unmarshal(line, &v); err != nil || v.Action.Name != "send it" || v.Action.SurfaceID != "form-1.main" || v.Action.Source != "send.form-1" {
		t.Fatalf("%s: %+v, %v", line, v, err)
	}
}

// B36: an error about a component names its id as LogID gives it, so an
// id cannot add a line to a log or to the white bar.
func TestAnErrorNamesAnIDOnlyEscaped(t *testing.T) {
	_, err := CheckJSONLine(lf([]byte(create(`{"id":"a\u202e b","component":"Text","text":"x","bogus":1}`))), Remote)
	if err == nil || strings.Contains(err.Error(), "\u202e") || !strings.Contains(err.Error(), `\u202e`) {
		t.Fatalf("the error is %v", err)
	}
}

// B36: a Button's action with a userMessage crosses the wire in each of
// its forms, a literal, a path and a call, with and without a context,
// and both as a new surface and as an update of one. The smoke's form
// (a path and no context) is the first path case: its userMessage is the
// 8 bytes after the context, the mark and the binding.
func TestAButtonsActionWithAUserMessageCrossesTheWire(t *testing.T) {
	for name, msg := range map[string]string{
		"literal": `"Sent"`,
		"path":    `{"@path":"/said"}`,
		"call":    `{"@call":"formatString","args":{"value":"Sent ${/n}"}}`,
	} {
		for _, ctx := range []string{``, `,"context":{"v":{"@path":"/v"}}`} {
			button := `{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36","userMessage":` + msg + ctx + `}}}`
			s := surfaceOf(t, 1, create(column("root", "go"), button, text("gol")))
			ap, _ := s.Components["go"].Def().Prop("action")
			if act, _ := s.Components["go"].Prop(ap.Index); act.Action.UserMessage == nil {
				t.Fatalf("%s%s: no userMessage", name, ctx)
			}
			roundTrip(t, NewSurfaces(), surfacesOf(t, s))
			// As an update: the Button is new in a surface that was
			// there.
			before := surfaceOf(t, 1, create(column("root", "gol"), text("gol")))
			roundTrip(t, surfacesOf(t, before), surfacesOf(t, s))
		}
	}
	// The tail of the smoke's form: the mark and a binding of "/said".
	with := wireAction(nil, Action{Name: "b36", UserMessage: &Dyn{Bound: true, Path: "/said"}}, true)
	without := wireAction(nil, Action{Name: "b36"}, true)
	if n := len(with) - len(without); n != 8 {
		t.Errorf("the userMessage is %d bytes, want 8", n)
	}
}

// B36: a component's action prop has the same bytes with a userMessage
// as without one. The userMessage is an optional record of its own at
// UserMessageIndex, after every prop, so a client from before B36 skips
// it as an unknown optional prop and keeps the Button (ui.md §4.2: "an
// older client does not refuse a newer server's diff").
func TestAUserMessageIsARecordThatAnOlderClientSkips(t *testing.T) {
	with := surfaceOf(t, 1, create(column("root", "go"),
		`{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36","userMessage":{"@path":"/said"}}}}`, text("gol")))
	without := surfaceOf(t, 1, create(column("root", "go"),
		`{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36"}}}`, text("gol")))
	w, wo := appendComponent(nil, with.Components["go"]), appendComponent(nil, without.Components["go"])
	tail := tlv.AppendBytes(tlv.AppendUvarint(nil, UserMessageIndex), wireDyn(nil, Dyn{Bound: true, Path: "/said"}))
	if !bytes.Equal(w, append(slices.Clip(wo), tail...)) {
		t.Fatalf("with a userMessage %x, without %x: want the second, then %x", w, wo, tail)
	}
}

// B36: a userMessage record is refused when it is not a string's dynamic
// value that fills its record, or when its component has no event.
func TestABadUserMessageRecordIsMalformed(t *testing.T) {
	button := surfaceOf(t, 1, create(column("root", "go"),
		`{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36"}}}`, text("gol"))).Components["go"]
	call := surfaceOf(t, 1, create(column("root", "go"),
		`{"id":"go","component":"Button","child":"gol","action":{"functionCall":{"@call":"openUrl","args":{"url":"https://example.com/"}}}}`, text("gol"))).Components["go"]
	text := surfaceOf(t, 1, create(text("root"))).Components["root"]
	rec := func(v []byte) []byte { return tlv.AppendBytes(tlv.AppendUvarint(nil, UserMessageIndex), v) }
	str := wireDyn(nil, Dyn{Lit: StringValue("x")})
	for name, b := range map[string][]byte{
		"a number":        append(appendComponent(nil, button), rec(wireDyn(nil, Dyn{Lit: NumberValue(7)}))...),
		"a byte after it": append(appendComponent(nil, button), rec(append(slices.Clip(str), 0))...),
		"a functionCall":  append(appendComponent(nil, call), rec(str)...),
		"a Text":          append(appendComponent(nil, text), rec(str)...),
		"twice":           append(append(appendComponent(nil, button), rec(str)...), rec(str)...),
	} {
		var d decoder
		if _, err := d.readComponent(tlv.NewReader(b)); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s: %v, want malformed", name, err)
		}
	}
}

// B36: the form of commit 3dbe647, with the userMessage in the action
// prop after the context, is malformed: the action prop ends after its
// context, as it did before B36.
func TestAUserMessageInsideTheActionPropIsMalformed(t *testing.T) {
	d := fromHex(t, "010148010101050100016100000000000700031a1902676f04010403676f6c020d03623336000101052f736169640c0b03676f6c030104000501780e0d04726f6f74010105000102676f00")
	s := NewSurfaces()
	if err := s.Apply(d); !errors.Is(err, tlv.ErrMalformed) {
		t.Fatalf("%v, want malformed", err)
	}
}
