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

func secretPress(secret string) ActionEvent {
	return ActionEvent{Seq: 3, Name: "ok", Source: "field", Context: ObjectOf(M("user", StringValue("dan"))), Secret: Secret(secret)}
}

// ui.md §5.6, §6: a SecretField's action carries its secret to the server,
// an empty one too; any other action has none.
func TestASecretGoesInItsActionEventAndComesBack(t *testing.T) {
	for _, secret := range []string{"pw é", ""} {
		client, server := NewEvents(), NewEvents()
		if err := client.Act(secretPress(secret)); err != nil {
			t.Fatal(err)
		}
		if err := server.Apply(client.Diff(NewEvents())); err != nil {
			t.Fatal(err)
		}
		got := server.Since(0)[0].Action.Secret
		if got == nil || string(got) != secret {
			t.Errorf("%q: the server read %q", secret, []byte(got))
		}
	}
	plain := NewEvents()
	if err := plain.Act(ActionEvent{Name: "ok", Source: "b", Context: ObjectOf()}); err != nil || plain.Since(0)[0].Action.Secret != nil {
		t.Errorf("an action with no secret came back with one: %v", err)
	}
}

func secretDiff(field []byte) []byte {
	body := tlv.AppendUvarint(nil, 1)
	body = tlv.AppendStr(body, "ok")
	body = tlv.AppendStr(body, "field")
	body = tlv.AppendValue(body, ObjectOf())
	body = append(body, field...)
	return eventDiff(0, event(kindAction, body))
}

// ui.md §6: a secret that is not UTF-8, is over MaxSecret, or has a
// marker other than 0 or 1 refuses the diff, and the stream is as it was.
func TestABadSecretRefusesTheDiff(t *testing.T) {
	for name, field := range map[string][]byte{
		"not UTF-8":      append([]byte{1}, tlv.AppendBytes(nil, []byte{0xff})...),
		"over MaxSecret": append([]byte{1}, tlv.AppendBytes(nil, bytes.Repeat([]byte("x"), MaxSecret+1))...),
		"marker 2":       {2, 0},
		"no length":      {1},
	} {
		e := NewEvents()
		if err := e.Apply(secretDiff(field)); err == nil || e.Len() != 0 {
			t.Errorf("%s: %v, %d events", name, err, e.Len())
		}
	}
	e := NewEvents()
	if err := e.Apply(secretDiff(append([]byte{1}, tlv.AppendBytes(nil, bytes.Repeat([]byte("x"), MaxSecret))...))); err != nil {
		t.Errorf("a secret of MaxSecret bytes: %v", err)
	}
	if err := (ActionEvent{Name: "ok", Source: "f", Context: ObjectOf(), Secret: Secret(bytes.Repeat([]byte("x"), MaxSecret+1))}).Check(); err == nil {
		t.Error("Act takes a secret over MaxSecret")
	}
}

// ui.md §5.6 rules 2 and 3: WipeSecrets zeroes the bodies before n in the
// stream and in every clone, the older SSP states, and leaves the rest.
func TestWipeSecretsZeroesEveryOldStateAndLeavesTheRest(t *testing.T) {
	e := NewEvents()
	if err := e.Act(secretPress("first secret")); err != nil {
		t.Fatal(err)
	}
	old := e.Clone()
	if err := e.Act(ActionEvent{Name: "plain", Source: "b", Context: ObjectOf()}); err != nil {
		t.Fatal(err)
	}
	if err := e.Act(secretPress("second secret")); err != nil {
		t.Fatal(err)
	}
	e.WipeSecrets(2)
	for _, s := range []*Events{e, old} {
		if diff := s.Diff(NewEvents()); bytes.Contains(diff, []byte("first secret")) || !bytes.Equal(s.Since(0)[0].Action.Secret, make([]byte, len("first secret"))) {
			t.Errorf("a state keeps the first secret: %q", diff)
		}
	}
	if got := e.Since(2)[0].Action.Secret; string(got) != "second secret" {
		t.Errorf("the unacknowledged secret is %q", []byte(got))
	}
	if !bytes.Contains(e.Diff(old.Clone()), []byte("second secret")) {
		t.Error("the diff past the ack lost the second secret")
	}
	if got := e.Since(1)[0].Action.Name; got != "plain" {
		t.Errorf("an event with no secret changed: %q", got)
	}
}

// ui.md §5.6 rule 3: no form of fmt, and no log, shows a secret or its
// length.
func TestASecretPrintsAsSecret(t *testing.T) {
	a := secretPress("hunter2")
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "secret", a.Secret, "action", a)
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "secret", a.Secret, "action", a)
	j, _ := json.Marshal(a)
	out := fmt.Sprintf("%v %+v %#v %s %q %x %d", a, a, a, a.Secret, a.Secret, a.Secret, a.Secret) + buf.String() + string(j)
	if strings.Contains(out, "hunter2") || strings.Contains(out, "68756e74657232") || strings.Contains(out, "104") {
		t.Errorf("a secret showed: %s", out)
	}
	if !strings.Contains(out, "[secret]") {
		t.Errorf("no [secret] in %s", out)
	}
}

// ui.md §5.4, §5.6 rule 1: the action line carries the secret in
// mosey_secret, escaped from the bytes, and the data model does not hold
// it.
func TestTheActionLineCarriesTheSecretBesideTheDataModel(t *testing.T) {
	data := ObjectOf(M("user", StringValue("dan")))
	line := AppendActionLine(nil, "pass", secretPress("a \"b\"\n\x01"), time.Unix(0, 0), &data)
	var got struct {
		Action struct {
			Metadata struct {
				Extensions map[string]json.RawMessage `json:"extensions"`
			} `json:"metadata"`
		} `json:"action"`
	}
	if err := json.Unmarshal(line, &got); err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	var secret string
	if err := json.Unmarshal(got.Action.Metadata.Extensions[ExtSecret], &secret); err != nil || secret != "a \"b\"\n\x01" {
		t.Errorf("mosey_secret %q, %v", secret, err)
	}
	if m := string(got.Action.Metadata.Extensions[ExtDataModel]); m != `{"user":"dan"}` {
		t.Errorf("the data model is %s", m)
	}
}
