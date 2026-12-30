package a2ui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// readLines is the lines of a testdata file, without their LF.
func readLines(t testing.TB, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Split(bytes.TrimSuffix(b, []byte{'\n'}), []byte{'\n'})
}

// lf is line with its LF, as uisock.LineReader gives it.
func lf(line []byte) []byte { return append(bytes.Clone(line), '\n') }

// check checks line, which the tests write without its LF.
func check(t *testing.T, line string, scope Scope) (*Message, error) {
	t.Helper()
	return CheckJSONLine(lf([]byte(line)), scope)
}

func mustCheck(t *testing.T, line string, scope Scope) *Message {
	t.Helper()
	m, err := check(t, line, scope)
	if err != nil {
		t.Fatalf("CheckJSONLine(%s): %v", line, err)
	}
	return m
}

// TestTheCheckerAgreesWithA2UIsSchemas holds CheckJSONLine to what A2UI
// v1.0's own schemas say of each test line, with catalog.json as the
// catalog (ui.md §16): it takes every line of accept.jsonl, which the
// schemas take; it refuses every line of refuse.jsonl, which the schemas
// refuse, the negative control included (S13 §3.3); and it refuses every
// line of stricter.jsonl, which the schemas take but mosey does not. So
// the checker never takes a line that A2UI refuses. testdata/schema/
// check.py recorded the schemas' verdicts in verdicts.txt, with a digest
// of each line and of the catalog, so a line or a catalog that changed
// without new verdicts fails here.
func TestTheCheckerAgreesWithA2UIsSchemas(t *testing.T) {
	verdicts := map[string]string{}
	f, err := os.Open("testdata/schema/verdicts.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) > 0 && (strings.HasPrefix(fields[0], "out.jsonl:") || strings.HasPrefix(fields[0], "caps.jsonl:")) {
			// The lines that proto writes: TestEveryActionAndErrorLineIsValidA2UI
			// and TestTheCapabilitiesLineIsValidA2UI.
			continue
		}
		switch len(fields) {
		case 2:
			verdicts[fields[0]] = fields[1]
		case 3:
			verdicts[fields[0]] = fields[1] + " " + fields[2]
		default:
			t.Fatalf("verdicts.txt: a line %q", sc.Text())
		}
	}
	// A verdict depends on the catalog too, so the catalog's verdict
	// carries its digest: a catalog.json rewritten from the Go table
	// without new verdicts fails here.
	cat, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	catSum := sha256.Sum256(cat)
	if got, rec := verdicts["catalog.json"], hex.EncodeToString(catSum[:8])+" valid"; got != rec {
		t.Errorf("catalog.json: the recorded verdict is %q, want %q: run testdata/schema/check.py again", got, rec)
	}
	want := map[string]struct {
		schema string
		takes  bool
	}{"accept": {"valid", true}, "refuse": {"invalid", false}, "stricter": {"valid", false}}
	lines := 0
	for name, w := range want {
		for i, line := range readLines(t, filepath.Join("testdata/schema", name+".jsonl")) {
			lines++
			where := fmt.Sprintf("%s.jsonl:%d", name, i+1)
			sum := sha256.Sum256(line)
			if got, rec := verdicts[where], hex.EncodeToString(sum[:8])+" "+w.schema; got != rec {
				t.Errorf("%s: the recorded verdict is %q, want %q: run testdata/schema/check.py again", where, got, rec)
			}
			if _, err := CheckJSONLine(lf(line), Remote); (err == nil) != w.takes {
				t.Errorf("%s: CheckJSONLine = %v, want taken %v: %s", where, err, w.takes, line)
			}
		}
	}
	if lines+1 != len(verdicts) {
		t.Errorf("verdicts.txt has %d verdicts for %d lines and the catalog", len(verdicts), lines)
	}
}

// Each test line that the checker takes reads back from its own JSON as
// an equal message, and its JSON is then the same bytes.
func TestAnAcceptedLineRoundTripsThroughItsJSON(t *testing.T) {
	for i, line := range readLines(t, "testdata/schema/accept.jsonl") {
		m, err := CheckJSONLine(lf(line), Remote)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		b := m.AppendJSON(nil)
		m2, err := CheckJSONLine(b, Remote)
		if err != nil {
			t.Fatalf("line %d: its JSON %s is refused: %v", i+1, b, err)
		}
		if !m.Equal(m2) {
			t.Errorf("line %d: %s reads back as another message", i+1, b)
		}
		if b2 := m2.AppendJSON(nil); !bytes.Equal(b, b2) {
			t.Errorf("line %d: the JSON changed:\n%s\n%s", i+1, b, b2)
		}
	}
}

const catalog = `"catalogId":"https://github.com/danielbodart/mosey/catalog/v1"`

func TestALocalLayoutMayHoldTerminalAndSurfaces(t *testing.T) {
	line := `{"version":"1.0","createSurface":{"surfaceId":"layout",` + catalog + `,"components":[` +
		`{"id":"root","component":"Row","children":["term","side"]},` +
		`{"id":"term","component":"Terminal","weight":3},` +
		`{"id":"side","component":"Surfaces","group":"","frame":"line","weight":1}]}}`
	m := mustCheck(t, line, Local)
	if _, err := NewSurface(1, m); err != nil {
		t.Fatalf("the layout's surface: %v", err)
	}
}

func TestATerminalOrSurfacesFromTheSocketIsRefused(t *testing.T) {
	for _, c := range []string{`{"id":"root","component":"Terminal"}`, `{"id":"root","component":"Surfaces","group":"sessions"}`} {
		line := `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[` + c + `]}}`
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s from the socket: %v, want uisock.ErrInvalid", c, err)
		}
		if _, err := check(t, line, Local); err != nil {
			t.Errorf("%s in the local layout: %v", c, err)
		}
	}
}

// A line that is not one line of UTF-8 JSON is a framing error, after
// which proto closes the connection; a line that is JSON but breaks a
// grammar is not (ui.md §5.3). The framing is uisock's, so a line without
// its LF, which uisock.LineReader never gives, is one too.
func TestOnlyALineThatIsNotUTF8OrNotJSONIsAFramingError(t *testing.T) {
	for _, line := range []string{"\n", "{\n", `{"version":"1.0"}{}` + "\n", "{\"version\":\"1.0\",\"deleteSurface\":{\"surfaceId\":\"\xff\"}}\n",
		`{"version":"1.0",` + "\n" + `"deleteSurface":{"surfaceId":"s"}}` + "\n", `{"version":"1.0","deleteSurface":{"surfaceId":"s"}}`} {
		if _, err := CheckJSONLine([]byte(line), Remote); !errors.Is(err, uisock.ErrNotJSON) {
			t.Errorf("%q: %v, want uisock.ErrNotJSON", line, err)
		}
	}
	for _, line := range []string{"[]", `"x"`, `{"version":"1.0"}`, `{"version":"1.0","deleteSurface":{"surfaceId":"s","surfaceId":"t"}}`} {
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) || errors.Is(err, uisock.ErrNotJSON) {
			t.Errorf("%q: %v, want uisock.ErrInvalid and no framing error", line, err)
		}
	}
	if _, err := CheckJSONLine([]byte(`{"version":"1.0","deleteSurface":{"surfaceId":"s"}}`+"\n"), Remote); err != nil {
		t.Errorf("a line with its LF: %v", err)
	}
}

// Each refusal of CheckJSONLine is one of uisock's, so proto's error line
// has the code that ui.md §5.3 gives it, as for a hand-up line.
func TestARefusedLineHasTheErrorCodeOfUISock(t *testing.T) {
	for line, want := range map[string]uisock.Code{
		`{"version":"1.0","callAgentFunction":{}}`:                                        uisock.CodeUnsupported,
		`{"version":"1.0","deleteSurface":{"surfaceId":"s","x":1}}`:                       uisock.CodeInvalid,
		`{"version":"1.0","deleteSurface":{"surfaceId":"s"},"x":1}`:                       uisock.CodeInvalid,
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":1e400}}`: uisock.CodeInvalid,
	} {
		_, err := check(t, line, Remote)
		if code, _ := uisock.ErrorFor(err); !uisock.Refused(err) || code != want {
			t.Errorf("%s: %v has the code %q, want %q", line, err, code, want)
		}
	}
	if _, err := CheckJSONLine(append(bytes.Repeat([]byte{' '}, uisock.MaxUILine), '\n'), Remote); !errors.Is(err, uisock.ErrTooLong) {
		t.Errorf("a line over MaxUILine: %v, want uisock.ErrTooLong", err)
	}
	_, err := newSurface(t, create(column("root", "gone")))
	if code, _ := uisock.ErrorFor(err); !uisock.Refused(err) || code != uisock.CodeInvalid {
		t.Errorf("a surface outside the catalog's rules: %v has the code %q, want %q", err, code, uisock.CodeInvalid)
	}
}

func TestADuplicateMemberAtAnyDepthIsRefused(t *testing.T) {
	for _, line := range []string{
		`{"version":"1.0","version":"1.0","deleteSurface":{"surfaceId":"s"}}`,
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","value":{"a":{"b":1,"b":2}}}}`,
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","value":[{"x":[{"k":1,"k":1}]}]}}`,
	} {
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want uisock.ErrInvalid", line, err)
		}
	}
}

// mosey_handup and mosey_origin go to proto's own readers before
// CheckJSONLine; any type that is not a surface message is unsupported
// (ui.md §5.2) [G20 (5)].
func TestAMessageThatIsNotAboutASurfaceIsUnsupported(t *testing.T) {
	for _, typ := range []string{"callAgentFunction", "callRendererFunction", "mosey_handup", "mosey_origin", "action", "error", "x"} {
		line := `{"version":"1.0","` + typ + `":{"surfaceId":"s"}}`
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrUnsupported) {
			t.Errorf("%s: %v, want uisock.ErrUnsupported", typ, err)
		}
	}
	// A bad envelope is invalid first.
	if _, err := check(t, `{"version":"2.0","callAgentFunction":{}}`, Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("version 2.0: %v, want uisock.ErrInvalid", err)
	}
	// The envelope is step 1 and the value rules are step 2 (ui.md §5.3),
	// so a body that breaks a value rule is still unsupported; a duplicate
	// member is step 1, so it is invalid.
	for line, want := range map[string]error{
		`{"version":"1.0","callAgentFunction":{"x":"\u0007"}}`:                                       uisock.ErrUnsupported,
		`{"version":"1.0","callAgentFunction":{"x":1e400}}`:                                          uisock.ErrUnsupported,
		`{"version":"1.0","callAgentFunction":{"x":"` + strings.Repeat("a", tlv.MaxString+1) + `"}}`: uisock.ErrUnsupported,
		`{"version":"1.0","callAgentFunction":{"x":1,"x":1}}`:                                        uisock.ErrInvalid,
		`{"version":"1.0","deleteSurface":{"surfaceId":"s","x":"\u0007"}}`:                           uisock.ErrInvalid,
	} {
		if _, err := check(t, line, Remote); !errors.Is(err, want) {
			t.Errorf("%.80s: %v, want %v", line, err, want)
		}
	}
}

// A literal in an action's context is a member of the context object
// that the event carries, and a2ui.Events holds that object to tlv.MaxDepth
// (ui.md §6). So a literal has at most tlv.MaxDepth-1 levels: one more would
// make a button whose every press is refused.
func TestAnActionsContextLiteralLeavesRoomForTheContextObject(t *testing.T) {
	line := func(levels int) string {
		lit := strings.Repeat("[", levels) + "1" + strings.Repeat("]", levels)
		return `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + CatalogID +
			`","components":[{"id":"root","component":"Button","child":"t","action":{"event":{"name":"go","context":{"x":` + lit +
			`}}}},{"id":"t","component":"Text","text":"Go"}],"dataModel":{}}}`
	}
	m := mustCheck(t, line(tlv.MaxDepth-1), Remote)
	for _, p := range m.Components[0].Props {
		for _, e := range p.Action.Context {
			if err := ObjectOf(M(e.Key, e.Value.Lit)).Check(); err != nil {
				t.Errorf("the context object of the accepted literal: %v", err)
			}
		}
	}
	if _, err := check(t, line(tlv.MaxDepth), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a literal of %d levels: %v, want uisock.ErrInvalid", tlv.MaxDepth, err)
	}
}

// The error line names the surface that the message named, and "" when
// the id is not in the grammar: proto never echoes a string that the
// grammar refused (ui.md §5.3).
func TestARefusedLineNamesItsSurfaceOnlyWhenTheIDIsValid(t *testing.T) {
	for line, id := range map[string]string{
		`{"version":"1.0","updateComponents":{"surfaceId":"hosts","components":[]}}`:         "hosts",
		`{"version":"1.0","createSurface":{"surfaceId":"hosts","dataModel":{"x":"\u0001"}}}`: "hosts",
		`{"version":"1.0","createSurface":{"surfaceId":"hosts","dataModel":{"x":1e999}}}`:    "hosts",
		`{"version":"1.0","createSurface":{"surfaceId":"a\u0001b","dataModel":{"x":1e999}}}`: "",
		`{"version":"1.0","updateComponents":{"surfaceId":"a\u0085b","components":[]}}`:      "",
		`{"version":"1.0","updateComponents":{"surfaceId":"a b.c-d","components":[]}}`:       "a b.c-d",
		`{"version":"1.0","updateComponents":{"surfaceId":7,"components":[]}}`:               "",
		`{"version":"1.0","updateComponents":{"components":[]}}`:                             "",
		`{"version":"1.0","unknownThing":{"surfaceId":"hosts"}}`:                             "",
		`{"version":"1.0","deleteSurface":{"surfaceId":"` + strings.Repeat("x", 65) + `"}}`:  "",
	} {
		_, err := check(t, line, Remote)
		var le *LineError
		if !errors.As(err, &le) || le.SurfaceID != id {
			t.Errorf("%s: %v names %q, want %q", line, err, le.surfaceID(), id)
		}
	}
}

func (e *LineError) surfaceID() string {
	if e == nil {
		return "<none>"
	}
	return e.SurfaceID
}

// A JSON number reads as a float64, as A2UI's JavaScript renderers hold
// it, and writes back as an integer when it is a whole number within
// ±2^53, also when the line wrote it with a fraction or an exponent: the
// TLV writes such a number as an int (ui.md §4.2). -0 reads as 0.
func TestAJSONNumberIsAFloat64AndAWholeOneWithin2To53WritesAsAnInteger(t *testing.T) {
	for text, want := range map[string]string{
		"1": "1", "1.0": "1", "1e2": "100", "-0": "0", "-0.0": "0",
		"9007199254740992": "9007199254740992", "-9007199254740992": "-9007199254740992",
		"9007199254740994": "9.007199254740994e+15", "0.5": "0.5", "1e300": "1e+300",
	} {
		m := mustCheck(t, `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":`+text+`}}`, Remote)
		if m.Value.Kind != Number || m.Value.N == 0 && math.Signbit(m.Value.N) {
			t.Errorf("%s reads as %+v", text, m.Value)
		}
		if got := string(AppendValueJSON(nil, m.Value)); got != want {
			t.Errorf("%s writes back as %s, want %s", text, got, want)
		}
	}
	if _, err := check(t, `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":1e400}}`, Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("1e400: %v, want uisock.ErrInvalid", err)
	}
}

func TestAStringWithAC0ControlOtherThanTabAndLFIsRefused(t *testing.T) {
	ok := mustCheck(t, `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/t","value":"a\tb\nc"}}`, Remote)
	if ok.Value.S != "a\tb\nc" {
		t.Errorf("the string reads as %q", ok.Value.S)
	}
	for _, s := range []string{`"\u0000"`, `"\r"`, `"\u001b[31m"`, `{"\u0007":1}`} {
		line := `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/t","value":` + s + `}}`
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want uisock.ErrInvalid", s, err)
		}
	}
}

// mosey owns the prefix mosey_: an unknown member with it is refused, and
// another extension is ignored, as A2UI permits (ui.md §5.2).
func TestAnUnknownMoseyExtensionIsRefusedAndAnotherIsIgnored(t *testing.T) {
	create := func(ext string) string {
		return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"metadata":{"extensions":{` + ext + `}}}}`
	}
	m := mustCheck(t, create(`"vendor_x":{"deep":[1,2]},"mosey_group":"approvals","mosey_label":"plan","mosey_frame":"off"`), Remote)
	if m.Group != "approvals" || m.Label != "plan" || !m.FrameOff {
		t.Errorf("the extensions read as %q %q %v", m.Group, m.Label, m.FrameOff)
	}
	for _, ext := range []string{`"mosey_slot":"side"`, `"mosey_label":""`, `"mosey_group":""`, `"mosey_group":"` + strings.Repeat("a", MaxGroup+1) + `"`} {
		if _, err := check(t, create(ext), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want uisock.ErrInvalid", ext, err)
		}
	}
}

// mosey_mode is the local layout's (ui.md §11): a program on the socket
// may not send it, and the layout names one of the two modes.
func TestMoseyModeIsOnlyForTheLocalLayout(t *testing.T) {
	create := func(ext string) string {
		return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"metadata":{"extensions":{` + ext + `}}}}`
	}
	for _, mode := range []string{ModeSeparate, ModeCombined} {
		line := create(`"mosey_mode":"` + mode + `"`)
		if m := mustCheck(t, line, Local); m.Mode != mode {
			t.Errorf("%s reads as %q", mode, m.Mode)
		}
		if _, err := check(t, line, Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s from the socket: %v, want uisock.ErrInvalid", mode, err)
		}
	}
	for _, ext := range []string{`"mosey_mode":"tabs"`, `"mosey_mode":""`, `"mosey_mode":1`} {
		if _, err := check(t, create(ext), Local); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want uisock.ErrInvalid", ext, err)
		}
	}
}

func TestMoseyKeysTakesAtMostMaxKeysKeysOfItsGrammar(t *testing.T) {
	keys := func(n int) string {
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `"Ctrl+%c":{"event":{"name":"k%d"}}`, 'A'+i, i)
		}
		return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"metadata":{"extensions":{"mosey_keys":{` + b.String() + `}}}}}`
	}
	m := mustCheck(t, keys(MaxKeys), Remote)
	if len(m.Keys) != MaxKeys {
		t.Fatalf("%d keys read", len(m.Keys))
	}
	if _, err := check(t, keys(MaxKeys+1), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("%d keys: %v, want uisock.ErrInvalid", MaxKeys+1, err)
	}
}

// The data model is one JSON object (ui.md §4.1): at the root, an
// updateDataModel sets an object, or a null, which empties it.
func TestTheDataModelAtTheRootIsAnObject(t *testing.T) {
	for _, path := range []string{``, `"path":"/",`, `"path":"",`} {
		for value, ok := range map[string]bool{`{"a":1}`: true, `null`: true, `[1]`: false, `"x"`: false} {
			line := `{"version":"1.0","updateDataModel":{"surfaceId":"s",` + path + `"value":` + value + `}}`
			if _, err := check(t, line, Remote); (err == nil) != ok {
				t.Errorf("%s: %v, want taken %v", line, err, ok)
			}
		}
	}
}

// fuzzBase is the surface that FuzzCheckJSONLine applies each accepted
// message to.
func fuzzBase(t testing.TB) *Surface {
	m, err := CheckJSONLine(lf(readLines(t, "testdata/schema/accept.jsonl")[0]), Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// FuzzCheckJSONLine holds the checks of a socket line (ui.md §5.3, §16):
// a refused line changes no state; an accepted line reads back from its
// own JSON as an equal message, with the same bytes again; and applying an
// accepted message to a surface never changes that surface, and gives a
// surface that keeps the catalog's rules and a data model that ui/tlv's
// reader takes back unchanged; or an error. A reference count of parents,
// written apart from checkTree, agrees with it both ways: a surface is
// refused as no strict tree exactly when the reference finds a second
// parent. The round trip of the whole surface through the TLV joins
// when the TLV encodes a surface (step 22 (d)).
func FuzzCheckJSONLine(f *testing.F) {
	for _, name := range []string{"accept", "refuse", "stricter"} {
		for _, line := range readLines(f, filepath.Join("testdata/schema", name+".jsonl")) {
			f.Add(lf(line))
		}
	}
	// Lines that pass CheckJSONLine but break the strict tree, which
	// NewSurface and Apply refuse (ui.md §5.3 step 3).
	f.Add(lf([]byte(create(column("root", "a", "b"), column("a", "t"), column("b", "t"), text("t")))))
	f.Add(lf([]byte(create(column("root", "l", "row"), list("l", "row"), text("row")))))
	f.Add(lf([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[` + column("x", "title") + `]}}`)))
	f.Add(lf([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[` + column("x", "root") + `]}}`)))
	// A local layout's line, with mosey_mode (ui.md §11).
	f.Add(lf([]byte(`{"version":"1.0","createSurface":{"surfaceId":"layout",` + catalog + `,"components":[{"id":"root","component":"Row","children":["t","s"]},{"id":"t","component":"Terminal"},{"id":"s","component":"Surfaces","group":""}],"metadata":{"extensions":{"mosey_mode":"combined"}}}}`)))
	// TextFields (ui.md §7): obscured with a bound label, shortText, and
	// one with longText, which catalog v1 refuses.
	f.Add(lf([]byte(create(column("root", "f"), `{"id":"f","component":"TextField","label":{"@path":"/l"},"value":{"@path":"/p"},"variant":"obscured","weight":1}`))))
	f.Add(lf([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"f","component":"TextField","label":"Name","value":{"@path":"/n"}}]}}`)))
	f.Add(lf([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"f","component":"TextField","label":"Name","value":"","variant":"longText"}]}}`)))
	f.Add(lf([]byte(create(column("root", "f"), `{"id":"f","component":"TextField","label":"How many","value":{"@path":"/n"},"variant":"number"}`))))
	// Calls in an action's context and in mosey_keys (B24).
	f.Add(lf([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"metadata":{"extensions":{"mosey_keys":{"Enter":{"event":{"name":"k","context":{"i":{"@call":"@index"},"r":` + required + `}}}}}},"components":[` +
		`{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","context":{"s":` + format + `,"n":{"@call":"@index","args":{"offset":1}}}}}},` + text("l") + `]}}`)))
	// Actions in the functionCall form (stage 3 step 18), and openUrl
	// where it may not go.
	f.Add(lf([]byte(create(column("root", "a", "b"), callButton("a", "al", openMade), text("al"),
		`{"id":"b","component":"Button","child":"bl","action":{"event":{"name":"go","context":{"u":`+openBound+`}}}}`, text("bl")))))
	f.Add(lf([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"components":[` + text("root") +
		`],"metadata":{"extensions":{"mosey_keys":{"Ctrl+O":{"functionCall":` + openBound + `}}}}}}`)))
	// The kinds that only the tests' Probe has yet (export_test.go).
	for _, members := range probeSeeds {
		f.Add(lf([]byte(probeLine(members))))
	}
	// A longText field's value at MaxLongText and one byte over it, and a
	// one-line field's at MaxString+1 (ui.md §7, §15): in a createSurface,
	// and as an updateDataModel, which notesBase takes at /notes.
	for _, v := range []struct {
		path string
		n    int
	}{{"notes", tlv.MaxLongText}, {"notes", tlv.MaxLongText + 1}, {"name", tlv.MaxString + 1}} {
		f.Add(lf([]byte(notes(`{"` + v.path + `":` + longText(v.n) + `}`))))
		f.Add(lf([]byte(`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/` + v.path + `","value":` + longText(v.n) + `}}`)))
	}
	base := fuzzBase(f)
	before := surfaceJSON(base)
	notesBase := surfaceOf(f, 1, notes(`{}`))
	notesBefore := surfaceJSON(notesBase)
	f.Fuzz(func(t *testing.T, line []byte) {
		in := bytes.Clone(line)
		for _, scope := range []Scope{Remote, Local} {
			m, err := CheckJSONLine(line, scope)
			if !bytes.Equal(in, line) {
				t.Fatal("CheckJSONLine changed its line")
			}
			if err != nil {
				var le *LineError
				if !errors.As(err, &le) || !(errors.Is(err, uisock.ErrNotJSON) || errors.Is(err, uisock.ErrInvalid) || errors.Is(err, uisock.ErrUnsupported)) {
					t.Fatalf("a refusal %v that is not a LineError of the three kinds", err)
				}
				if le.SurfaceID != "" && !validID(le.SurfaceID) {
					t.Fatalf("a refusal names the surface %q, outside the grammar", le.SurfaceID)
				}
				if m != nil {
					t.Fatal("a refused line gave a message")
				}
				continue
			}
			b := m.AppendJSON(nil)
			m2, err := CheckJSONLine(b, scope)
			if err != nil {
				t.Fatalf("the JSON of an accepted line is refused: %v\n%s\n%s", err, line, b)
			}
			if !m.Equal(m2) {
				t.Fatalf("the JSON of an accepted line reads as another message\n%s\n%s", line, b)
			}
			if b2 := m2.AppendJSON(nil); !bytes.Equal(b, b2) {
				t.Fatalf("the JSON changed on a second round\n%s\n%s", b, b2)
			}
			var (
				got  *Surface
				cand map[string]*Component
			)
			switch m.Kind {
			case CreateSurface:
				got, err = NewSurface(2, m)
				cand = overlay(nil, m.Components)
			case UpdateComponents:
				got, err = base.Apply(m)
				cand = overlay(base.Components, m.Components)
			case UpdateDataModel:
				got, err = base.Apply(m)
				// The surface with a longText field takes a long value
				// at its path, and keeps the same rules.
				if n, nerr := notesBase.Apply(m); nerr == nil {
					if err := n.checkData(); err != nil {
						t.Fatalf("an applied message left a data model outside the rules: %v", err)
					}
				}
			}
			if !bytes.Equal(surfaceJSON(base), before) || !bytes.Equal(surfaceJSON(notesBase), notesBefore) {
				t.Fatal("applying a message changed the surface")
			}
			// checkTree counts the components and looks for root before
			// the parents, so the reference speaks only past those.
			if _, root := cand["root"]; root && len(cand) <= MaxComponents {
				p, child := secondParent(cand)
				if notTree := errors.Is(err, errNotTree); notTree != (p != "") {
					t.Fatalf("the strict tree: the reference finds %q a second parent of %q, but the checker says %v", p, child, err)
				}
			}
			if err == nil && got != nil {
				if err := got.checkData(); err != nil {
					t.Fatalf("an applied message left a data model outside the rules: %v", err)
				}
				r := tlv.NewReader(tlv.AppendValue(nil, got.Data))
				if v := r.LongValue(); r.Err() != nil || r.Len() != 0 || !v.Equal(got.Data) {
					t.Fatalf("the data model does not cross the wire: %v", r.Err())
				}
				if scope == Remote {
					// A local layout never goes on the wire (ui.md §7).
					crossesTheWire(t, m, got)
				}
			}
		}
	})
}

// crossesTheWire holds an accepted message to the TLV (ui.md §4.2): the
// record that it gives on the wire reads back as the same model. A
// createSurface gives its surface's create record, with the hops that
// proto writes, when it is within MaxSurface; an updateComponents gives an
// update record, its components in id order as the encoder writes them;
// an updateDataModel gives a data record.
func crossesTheWire(t *testing.T, m *Message, got *Surface) {
	t.Helper()
	var rec []byte
	switch m.Kind {
	case CreateSurface:
		got.Hops = testHops
		if got.Size() > MaxSurface {
			return
		}
		rec = createRecord(got)
	case UpdateComponents:
		cs := make([]*Component, len(m.Components))
		for i := range m.Components {
			cs[i] = &m.Components[i]
		}
		slices.SortFunc(cs, func(a, b *Component) int { return strings.Compare(a.ID, b.ID) })
		rec = tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, got.Seq, cs))
	case UpdateDataModel:
		rec = tlv.AppendKindRecord(nil, recData, appendData(nil, got.Seq, m.Path, m.Value))
	default:
		return
	}
	var d decoder
	recs, err := d.decodeDiff(encodeRecords(rec))
	if err != nil || len(recs) != 1 || d.lossy {
		t.Fatalf("the TLV of an accepted message is refused: %v", err)
	}
	r := recs[0]
	switch m.Kind {
	case CreateSurface:
		if !r.surface.Equal(got) {
			t.Fatal("the TLV of an accepted createSurface reads as another surface")
		}
	case UpdateComponents:
		for _, c := range r.components {
			if want := got.Components[c.ID]; !c.Equal(want) {
				t.Fatalf("the TLV of component %q reads as another component", c.ID)
			}
		}
	case UpdateDataModel:
		if !slices.Equal(r.path, m.Path) || !r.value.Equal(m.Value) {
			t.Fatal("the TLV of an accepted updateDataModel reads as another change")
		}
	}
}

// overlay is the components of a surface after a message, built apart
// from NewSurface and Apply: base's, then each of cs by id.
func overlay(base map[string]*Component, cs []Component) map[string]*Component {
	o := maps.Clone(base)
	if o == nil {
		o = map[string]*Component{}
	}
	for i := range cs {
		o[cs[i].ID] = &cs[i]
	}
	return o
}

// secondParent is a reference for the strict tree of ui.md §5.3 step 3,
// written apart from checkTree: it counts how often each id is named as a
// child, a template's row included, with root counted once already as
// the top of the tree, and gives the parent that names an id once too
// often, or "".
func secondParent(components map[string]*Component) (parent, child string) {
	named := map[string]int{"root": 1}
	for id, c := range components {
		for _, p := range c.Props {
			ids := p.Children.IDs
			if p.Children.Template != nil {
				ids = []string{p.Children.Template.Component}
			}
			switch pd, _ := c.Def().PropByIndex(p.Index); pd.Kind {
			case KChild:
				ids = []string{p.Text}
			case KTabs:
				ids = nil
				for _, t := range p.Pairs {
					ids = append(ids, t.Text)
				}
			}
			for _, x := range ids {
				if named[x]++; named[x] > 1 {
					return id, x
				}
			}
		}
	}
	return "", ""
}

// surfaceJSON is the whole of s as text, to see that nothing changed it:
// its seq, then a createSurface message with its components sorted by id.
func surfaceJSON(s *Surface) []byte {
	m := &Message{Kind: CreateSurface, SurfaceID: "s", SendDataModel: s.SendDataModel, Group: s.Group,
		Label: s.Label, Keys: s.Keys, FrameOff: s.FrameOff, Data: s.Data}
	for _, id := range slices.Sorted(maps.Keys(s.Components)) {
		m.Components = append(m.Components, *s.Components[id])
	}
	return m.AppendJSON(fmt.Appendf(nil, "%d ", s.Seq))
}
