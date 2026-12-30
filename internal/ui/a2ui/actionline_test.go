package a2ui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/uisock"
)

// outLines is the lines that proto writes to an owner, made by the very
// functions that proto calls: action lines (ui.md §5.4) with and without
// the data model, and an error line of each code with a surface and
// without (ui.md §5.3). testdata/schema/out.jsonl holds them, then a
// negative control, so check.py can record A2UI's verdicts on them.
func ptr[T any](v T) *T { return &v }

func outLines(t *testing.T) [][]byte {
	t.Helper()
	at := time.Date(2026, 12, 12, 10, 20, 30, 456_789_000, time.FixedZone("x", 3600))
	data := ObjectOf(M("rows", ArrayOf(ObjectOf(M("id", StringValue("a")), M("n", NumberValue(1))))), M("sel", NullValue()))
	lines := [][]byte{
		AppendActionLine(nil, "hosts", ActionEvent{Seq: 3, Name: "open", Source: "row", Context: ObjectOf(M("plan", StringValue("p1")))}, at, nil),
		AppendActionLine(nil, "s", ActionEvent{Seq: 1, Name: "ok", Source: "root", Context: ObjectOf()}, at, &data),
		AppendActionLine(nil, "s_2", ActionEvent{Seq: 9, Name: "pick", Source: "b",
			Context: ObjectOf(M("q", StringValue(`say "é" \ ok`)), M("deep", ArrayOf(ObjectOf(M("x", BoolValue(true))), NumberValue(0.5))))}, at, &data),
		// The OK of an obscured TextField, marked, with the value in its
		// context, and with its edit in the data model (ui.md §5.6).
		AppendActionLine(nil, "pass", ActionEvent{Seq: 2, Name: "ok", Source: "ok", Secret: true, Context: ObjectOf(M("pass", StringValue("pw \"é\"\n")))}, at, nil),
		AppendActionLine(nil, "pass", ActionEvent{Seq: 3, Name: "ok", Source: "ok", Secret: true, Context: ObjectOf(M("pass", StringValue("")))}, at,
			ptr(ActionEvent{Edits: []Edit{{Path: "/sel", Value: StringValue("pw")}}}.DataModel(&Surface{Data: data}))),
		// An event with A2UI's userMessage (B36).
		AppendActionLine(nil, "s", ActionEvent{Seq: 4, Name: "sent", Source: "b", UserMessage: `Sent "é"`, HasUserMessage: true, Context: ObjectOf()}, at, nil),
	}
	for _, code := range []uisock.Code{uisock.CodeInvalid, uisock.CodeUnsupported, uisock.CodeTooLarge, uisock.CodeLimit, uisock.CodeNotAllowed, uisock.CodeInvalidCall} {
		for _, id := range []string{"", "s"} {
			b, err := uisock.MarshalError(code, id, "a message")
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, b)
		}
	}
	return lines
}

// outControl is the last line of out.jsonl: an action line whose
// timestamp has no time zone, so it is not an RFC 3339 date-time. The
// schema without its format check takes it, so its verdict "invalid"
// shows that check.py ran the schema and the format check both.
const outControl = `{"version":"1.0","action":{"name":"open","surfaceId":"hosts","sourceComponentId":"row","timestamp":"2026-12-12T09:20:30.456","context":{}}}`

// ui.md §5.4: a test checks each A2UI line that proto writes, action and
// error, against A2UI's schemas. The lines that AppendActionLine and
// uisock.MarshalError write are the lines of out.jsonl, and check.py
// recorded that renderer_to_agent.json takes each of them and refuses the
// negative control. A line that changed without a new verdict fails here.
func TestEveryActionAndErrorLineIsValidA2UI(t *testing.T) {
	verdicts := map[string]string{}
	f, err := os.Open("testdata/schema/verdicts.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fields := strings.Fields(sc.Text()); len(fields) == 3 && strings.HasPrefix(fields[0], "out.jsonl:") {
			verdicts[fields[0]] = fields[1] + " " + fields[2]
		}
	}
	file := readLines(t, "testdata/schema/out.jsonl")
	want := append(outLines(t), []byte(outControl+"\n"))
	if len(file) != len(want) {
		t.Fatalf("out.jsonl has %d lines; the writers make %d and the control", len(file), len(want)-1)
	}
	if len(verdicts) != len(want) {
		t.Errorf("verdicts.txt has %d verdicts for out.jsonl's %d lines: run testdata/schema/check.py again", len(verdicts), len(want))
	}
	for i, line := range file {
		where := fmt.Sprintf("out.jsonl:%d", i+1)
		if !bytes.Equal(lf(line), want[i]) {
			t.Errorf("%s is %s; the writer makes %s", where, line, want[i])
		}
		verdict := "valid"
		if i == len(file)-1 {
			verdict = "invalid"
		}
		sum := sha256.Sum256(line)
		if got, rec := verdicts[where], hex.EncodeToString(sum[:8])+" "+verdict; got != rec {
			t.Errorf("%s: the recorded verdict is %q, want %q: run testdata/schema/check.py again", where, got, rec)
		}
	}
}

// ui.md §5.4: an action line carries the event as the client resolved it,
// the owner's surfaceId, the time in RFC 3339 with milliseconds, and the
// data model only for a surface created with sendDataModel true. An owner
// reads it back with any JSON reader.
func TestAnActionLineCarriesTheResolvedEvent(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 6_000_000, time.UTC)
	ctx := ObjectOf(M("plan", StringValue("p1")), M("n", NumberValue(-2.5)))
	data := ObjectOf(M("id", StringValue("x")))
	for _, d := range []*Value{nil, &data} {
		b := AppendActionLine(nil, "mine", ActionEvent{Seq: 7, Name: "go", Source: "btn", Context: ctx}, at, d)
		if bytes.IndexByte(b, '\n') != len(b)-1 {
			t.Fatalf("%q is not one line", b)
		}
		var line struct {
			Version string `json:"version"`
			Action  struct {
				Name      string          `json:"name"`
				SurfaceID string          `json:"surfaceId"`
				Source    string          `json:"sourceComponentId"`
				Timestamp string          `json:"timestamp"`
				Context   json.RawMessage `json:"context"`
				Metadata  *struct {
					Extensions map[string]json.RawMessage `json:"extensions"`
				} `json:"metadata"`
			} `json:"action"`
		}
		if err := json.Unmarshal(b, &line); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		a := line.Action
		if line.Version != "1.0" || a.Name != "go" || a.SurfaceID != "mine" || a.Source != "btn" || a.Timestamp != "2026-01-02T03:04:05.006Z" {
			t.Errorf("%s: the members are wrong", b)
		}
		if got, err := parseValue(a.Context, true, ""); err != nil || !got.Equal(ctx) {
			t.Errorf("%s: the context reads back as %v, %v", b, got, err)
		}
		switch {
		case d == nil && a.Metadata != nil:
			t.Errorf("%s: metadata without sendDataModel", b)
		case d != nil && (a.Metadata == nil || len(a.Metadata.Extensions) != 1):
			t.Errorf("%s: no data model with sendDataModel", b)
		case d != nil:
			if got, err := parseValue(a.Metadata.Extensions[ExtDataModel], true, ""); err != nil || !got.Equal(data) {
				t.Errorf("%s: the data model reads back as %v, %v", b, got, err)
			}
		}
	}
}

// capsControl is the last line of caps.jsonl: a capabilities line whose
// ids are a string, not an array. Its verdict "invalid" shows that
// check.py ran the schema.
const capsControl = `{"a2uiRendererCapabilities":{"1.0":{"supportedCatalogIds":"x"}}}`

// ui.md §5.4: the capabilities line, made from the catalog table, is the
// line of caps.jsonl. check.py recorded that renderer_capabilities.json
// takes the line's one object, and refuses the negative control. A line that changed without a new verdict fails here.
func TestTheCapabilitiesLineIsValidA2UI(t *testing.T) {
	verdicts := map[string]string{}
	f, err := os.Open("testdata/schema/verdicts.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fields := strings.Fields(sc.Text()); len(fields) == 3 && strings.HasPrefix(fields[0], "caps.jsonl:") {
			verdicts[fields[0]] = fields[1] + " " + fields[2]
		}
	}
	caps, err := uisock.MarshalCapabilities(SupportedCatalogIDs)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]byte{caps, []byte(capsControl + "\n")}
	file := readLines(t, "testdata/schema/caps.jsonl")
	if len(file) != len(want) || len(verdicts) != len(want) {
		t.Fatalf("caps.jsonl has %d lines and %d verdicts; want %d: run testdata/schema/check.py again", len(file), len(verdicts), len(want))
	}
	for i, line := range file {
		where := fmt.Sprintf("caps.jsonl:%d", i+1)
		if !bytes.Equal(lf(line), want[i]) {
			t.Errorf("%s is %s; the writer makes %s", where, line, want[i])
		}
		verdict := "valid"
		if i == len(file)-1 {
			verdict = "invalid"
		}
		sum := sha256.Sum256(line)
		if got, rec := verdicts[where], hex.EncodeToString(sum[:8])+" "+verdict; got != rec {
			t.Errorf("%s: the recorded verdict is %q, want %q: run testdata/schema/check.py again", where, got, rec)
		}
	}
}
