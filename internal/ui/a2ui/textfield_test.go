package a2ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// markedPress is the OK of a login surface with an obscured TextField
// (ui.md §5.6): its context binds the field's path, and with
// sendDataModel its edits carry the field's text too.
func markedPress(secret string) ActionEvent {
	return ActionEvent{Seq: 3, Name: "ok", Source: "ok", Secret: true,
		Context: ObjectOf(M("pass", StringValue(secret)), M("user", StringValue("dan"))),
		Edits:   []Edit{{Path: "/pass", Value: StringValue(secret)}}}
}

// ui.md §6: the mark and the edits go to the server and come back as they
// were, an empty value too.
func TestTheMarkAndTheEditsGoInTheEventAndComeBack(t *testing.T) {
	for _, a := range []ActionEvent{
		markedPress("pw é"), markedPress(""),
		{Name: "ok", Source: "b", Context: ObjectOf(), Secret: true},
		{Name: "ok", Source: "b", Context: ObjectOf(), Edits: []Edit{{Path: "/a~1b/0", Value: StringValue("x")}, {Path: "/n", Value: NumberValue(2)}}},
	} {
		client, server := NewEvents(), NewEvents()
		if err := client.Act(a); err != nil {
			t.Fatal(err)
		}
		if err := server.Apply(client.Diff(NewEvents())); err != nil {
			t.Fatal(err)
		}
		if got, want := fmt.Sprintf("%v", server.Since(0)[0].Action.Detach()), fmt.Sprint(a.Detach()); got != want {
			t.Errorf("the server read %s, want %s", got, want)
		}
		got := server.Since(0)[0].Action
		if got.Secret != a.Secret || len(got.Edits) != len(a.Edits) || !got.Context.Equal(a.Context) {
			t.Errorf("the server read %+v", got.Detach())
		}
	}
}

// ui.md §6: an event with no mark and no edits ends after its context, so
// its body is the one that a client from before the mark sends.
func TestAnEventWithNeitherMarkNorEditsEndsAfterItsContext(t *testing.T) {
	a := ActionEvent{Seq: 1, Name: "ok", Source: "b", Context: ObjectOf(M("k", StringValue("v")))}
	want := tlv.AppendValue(tlv.AppendStr(tlv.AppendStr(tlv.AppendUvarint(nil, 1), "ok"), "b"), a.Context)
	if got := appendActionEvent(nil, a); !bytes.Equal(got, want) {
		t.Errorf("body %x, want %x", got, want)
	}
}

func markDiff(field []byte) []byte {
	body := tlv.AppendUvarint(nil, 1)
	body = tlv.AppendStr(body, "ok")
	body = tlv.AppendStr(body, "field")
	body = tlv.AppendValue(body, ObjectOf())
	body = append(body, field...)
	return eventDiff(0, event(kindAction, body))
}

func editField(path string, v []byte) []byte {
	return append(tlv.AppendStr(append([]byte{0}, 1), path), v...)
}

// ui.md §6: a mark other than 0 or 1, an edit whose path is not a pointer
// to a member, or whose value breaks the value rules, refuses the diff,
// and the stream is as it was.
func TestABadMarkOrEditRefusesTheDiff(t *testing.T) {
	str := tlv.AppendValue(nil, StringValue("x"))
	for name, field := range map[string][]byte{
		"mark 2":           {2},
		"whole model":      editField("", str),
		"root pointer":     editField("/", str),
		"relative":         editField("a", str),
		"bad escape":       editField("/a~2", str),
		"over MaxPath":     editField("/"+strings.Repeat("a", MaxPath), str),
		"control in value": editField("/a", tlv.AppendStr([]byte{tlv.AppendValue(nil, StringValue(""))[0]}, "\x01")),
		"no value":         editField("/a", nil),
		"count past end":   {0, 3},
	} {
		e := NewEvents()
		if err := e.Apply(markDiff(field)); err == nil || e.Len() != 0 {
			t.Errorf("%s: %v, %d events", name, err, e.Len())
		}
	}
	e := NewEvents()
	if err := e.Apply(markDiff(append(editField("/a", str), 0, 7, 7))); err != nil {
		t.Errorf("an edit and a tail: %v", err)
	}
}

// ui.md §5.6: WipeSecrets zeroes the marked bodies before n in the stream
// and in every clone, the older SSP states, and so the strings that share
// them; it leaves the rest.
func TestWipeSecretsZeroesEveryOldStateAndLeavesTheRest(t *testing.T) {
	e := NewEvents()
	if err := e.Act(markedPress("first secret")); err != nil {
		t.Fatal(err)
	}
	old := e.Clone()
	if err := e.Act(ActionEvent{Name: "plain", Source: "b", Context: ObjectOf(M("k", StringValue("plain text")))}); err != nil {
		t.Fatal(err)
	}
	if err := e.Act(markedPress("second secret")); err != nil {
		t.Fatal(err)
	}
	e.WipeSecrets(2)
	for _, s := range []*Events{e, old} {
		diff := s.Diff(NewEvents())
		// The key is zeroed too, so the member is found by its place:
		// "pass" sorts before "user".
		ctx := s.Since(0)[0].Action.Context.O[0].V
		if bytes.Contains(diff, []byte("first secret")) || ctx.S != string(make([]byte, len("first secret"))) {
			t.Errorf("a state keeps the first secret: %q", diff)
		}
	}
	if got, _ := get(e.Since(2)[0].Action.Context, "pass"); got.S != "second secret" {
		t.Errorf("the unacknowledged secret is %q", got.S)
	}
	if !bytes.Contains(e.Diff(old.Clone()), []byte("second secret")) {
		t.Error("the diff past the ack lost the second secret")
	}
	if got, _ := get(e.Since(1)[0].Action.Context, "k"); got.S != "plain text" {
		t.Errorf("an event with no mark changed: %q", got.S)
	}
}

// ui.md §5.6: Detach puts every string of the context and the edits in
// one array of the event's own, and Wipe zeroes all of them, not the
// strings that it copied from.
func TestDetachCopiesEveryStringAndWipeZeroesThem(t *testing.T) {
	field := []byte("hunter2")
	a := ActionEvent{Name: "ok", Source: "b", Secret: true,
		Context: ObjectOf(M("pass", SharedString(field)), M("list", ArrayOf(StringValue("x")))),
		Edits:   []Edit{{Path: "/pass", Value: SharedString(field)}}}
	d := a.Detach()
	if !d.Context.Equal(a.Context) || d.Edits[0].Path != "/pass" || !d.Edits[0].Value.Equal(a.Edits[0].Value) {
		t.Fatalf("Detach changed the event: %v", d.Secret)
	}
	if len(d.held) != stringBytes(a.Context)+len("/pass")+len("hunter2") || cap(d.held) != len(d.held) {
		t.Errorf("held %d bytes, cap %d", len(d.held), cap(d.held))
	}
	d.Wipe()
	if string(field) != "hunter2" {
		t.Error("Wipe zeroed the field that Detach copied from")
	}
	// The keys are zeroed too: "pass" is the second member.
	if pass := d.Context.O[1]; pass.K != string(make([]byte, 4)) || pass.V.S != string(make([]byte, 7)) || d.Edits[0].Value.S != string(make([]byte, 7)) || d.Edits[0].Path != string(make([]byte, 5)) {
		t.Error("Wipe left a string")
	}
	clear(field)
	if s, _ := get(a.Context, "pass"); s.S != string(make([]byte, 7)) {
		t.Error("SharedString copied its bytes")
	}
}

// ui.md §5.6: no form of fmt, and no log, shows the context or the edits
// of a marked event, or the length of its value.
func TestAMarkedEventPrintsAsSecret(t *testing.T) {
	a := markedPress("hunter2")
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "action", a)
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "action", a)
	out := fmt.Sprintf("%v %+v %#v %s %q %x %d", a, a, a, a, a, a, a) + buf.String()
	if strings.Contains(out, "hunter2") || strings.Contains(out, "68756e74657232") || strings.Contains(out, ":7") {
		t.Errorf("a secret showed: %s", out)
	}
	if !strings.Contains(out, "[secret]") {
		t.Errorf("no [secret] in %s", out)
	}
	a.Secret = false
	if !strings.Contains(fmt.Sprint(a), "hunter2") {
		t.Error("an event with no mark hides its context")
	}
}

// ui.md §5.4: with sendDataModel, the action line carries the data model
// as the renderer holds it: proto's, with the event's edits written.
func TestTheLineCarriesTheDataModelWithTheEdits(t *testing.T) {
	data := ObjectOf(M("user", StringValue("dan")), M("pass", StringValue("")))
	a := markedPress("a \"b\"\n")
	a.Edits = append(a.Edits, Edit{Path: "/new/x", Value: StringValue("y")}, Edit{Path: "/user/0", Value: StringValue("bad")})
	m := a.DataModel(&Surface{Data: data})
	line := AppendActionLine(nil, "pass", a, time.Unix(0, 0), &m)
	var got struct {
		Action struct {
			Context  map[string]string `json:"context"`
			Metadata struct {
				Extensions map[string]json.RawMessage `json:"extensions"`
			} `json:"metadata"`
		} `json:"action"`
	}
	if err := json.Unmarshal(line, &got); err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	if got.Action.Context["pass"] != "a \"b\"\n" {
		t.Errorf("the context is %v", got.Action.Context)
	}
	if m := string(got.Action.Metadata.Extensions[ExtDataModel]); m != `{"new":{"x":"y"},"pass":"a \"b\"\n","user":"dan"}` {
		t.Errorf("the data model is %s", m)
	}
	if !data.Equal(ObjectOf(M("user", StringValue("dan")), M("pass", StringValue("")))) {
		t.Error("DataModel changed proto's data model")
	}
	if m := (ActionEvent{}).DataModel(&Surface{Data: data}); !m.Equal(data) {
		t.Error("no edits changed the data model")
	}
}

// ui.md §5.6: a marked event's line has its room first, so writing it
// never grows the array and leaves no copy behind, at the largest event
// and data model.
func TestAMarkedLineNeverGrowsItsArray(t *testing.T) {
	var members []Member
	for i := range 3 {
		members = append(members, M(fmt.Sprint("k", i), StringValue(strings.Repeat(`"`, tlv.MaxString))))
	}
	data := ObjectOf(members...)
	big := strings.Repeat(`\`, 1900)
	a := ActionEvent{Name: strings.Repeat("n", MaxID), Source: strings.Repeat("s", MaxID), Secret: true,
		Context: ObjectOf(M("p", StringValue(big))), Edits: []Edit{{Path: "/q", Value: StringValue(big)}}}
	if err := a.Check(); err != nil {
		t.Fatal(err)
	}
	m := a.DataModel(&Surface{Data: data})
	b := make([]byte, 0, maxActionLine)
	line := AppendActionLine(b, strings.Repeat("i", MaxID), a, time.Unix(0, 0), &m)
	if &line[0] != &b[:1][0] {
		t.Errorf("the line grew past %d bytes: %d", maxActionLine, len(line))
	}
}
