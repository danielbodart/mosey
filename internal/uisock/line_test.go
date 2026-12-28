package uisock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"
)

// The line reader takes a line of MaxUILine bytes with its LF, and
// refuses one byte more; an end inside a line is not a line.
func TestTheLineReaderBoundsALineAtMaxUILine(t *testing.T) {
	full := append(bytes.Repeat([]byte{'x'}, MaxUILine-1), '\n')
	l := NewLineReader(bytes.NewReader(append(append([]byte{}, full...), "next\n"...)))
	if b, err := l.Next(); err != nil || !bytes.Equal(b, full) {
		t.Fatalf("a line of MaxUILine: %d bytes, %v", len(b), err)
	}
	if b, err := l.Next(); err != nil || string(b) != "next\n" {
		t.Fatalf("the line after: %q, %v", b, err)
	}
	if _, err := l.Next(); err != io.EOF {
		t.Fatalf("the end: %v", err)
	}
	over := append(bytes.Repeat([]byte{'x'}, MaxUILine), '\n')
	if _, err := NewLineReader(bytes.NewReader(over)).Next(); !errors.Is(err, ErrTooLong) {
		t.Errorf("a line of MaxUILine+1: %v", err)
	}
	if _, err := NewLineReader(strings.NewReader("{")).Next(); err != io.ErrUnexpectedEOF {
		t.Errorf("an end inside a line: %v", err)
	}
}

// ui.md §5.3 step 1: the envelope gives the type and its body, whatever
// the type, in any member order and with escapes read.
func TestTheEnvelopeGivesTheTypeAndItsBody(t *testing.T) {
	for line, want := range map[string]Envelope{
		`{"version":"1.0","mosey_handup":{"destination":"B"}}` + "\n":        {"mosey_handup", []byte(`{"destination":"B"}`)},
		` { "createSurface" : [1, {"a":null}] , "version" : "1.0" } ` + "\n": {"createSurface", []byte(`[1, {"a":null}]`)},
		`{"version":"1.0","error":null}` + "\n":                              {"error", []byte(`null`)},
	} {
		e, err := ParseEnvelope([]byte(line))
		if err != nil || e.Type != want.Type || !bytes.Equal(e.Body, want.Body) {
			t.Errorf("%q: %q %s, %v", line, e.Type, e.Body, err)
		}
	}
}

// ui.md §5.3 step 1: a line that is not UTF-8, not one JSON object, has a
// duplicate member at any depth, or is not the envelope, is invalid; a
// line over MaxUILine is too long.
func TestALineOutsideTheFramingIsRefused(t *testing.T) {
	for _, l := range []string{
		``,
		`{"version":"1.0","t":{}}`, // no LF
		`{"version":"1.0","t":{}}` + "\n\n",
		`{"version":"1.0","t":{}` + "\n",
		`["version"]` + "\n",
		`"version"` + "\n",
		`{"version":"1.0","t":{}} {}` + "\n",
		`{"version":"2.0","t":{}}` + "\n",
		`{"version":1.0,"t":{}}` + "\n",
		`{"t":{}}` + "\n",
		`{"version":"1.0"}` + "\n",
		`{"version":"1.0","":{}}` + "\n",
		`{"version":"1.0","version":"1.0","t":{}}` + "\n",
		`{"version":"1.0","t":{},"t":{}}` + "\n",
		`{"version":"1.0","t":{},"u":{}}` + "\n",
		`{"version":"1.0","t":{"a":1,"a":2}}` + "\n",
		`{"version":"1.0","t":{"a":1,"a":2}}` + "\n",
		`{"version":"1.0","t":[{"b":[{"c":1,"c":1}]}]}` + "\n",
		"{\"version\":\"1.0\",\"t\":\"\xff\"}\n",
	} {
		if e, err := ParseEnvelope([]byte(l)); !errors.Is(err, ErrInvalid) || e.Type != "" || e.Body != nil {
			t.Errorf("%q: %+v, %v", l, e, err)
		}
	}
	// Only a line that is not one line of UTF-8 JSON is a framing error;
	// a line of JSON outside the envelope is not (ui.md §5.3).
	for l, framing := range map[string]bool{
		"\n": true, "{\n": true, `{"version":"1.0","t":{}} {}` + "\n": true, "{\"version\":\"1.0\",\"t\":\"\xff\"}\n": true,
		`{"version":"1.0","t":{}}`: true, `{"version":"1.0",` + "\n" + `"t":{}}` + "\n": true,
		`["version"]` + "\n": false, `{"version":"2.0","t":{}}` + "\n": false, `{"version":"1.0","t":{"a":1,"a":2}}` + "\n": false,
	} {
		if _, err := ParseEnvelope([]byte(l)); errors.Is(err, ErrNotJSON) != framing || !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v, want a framing error %v", l, err, framing)
		}
	}
	// The same name in two different objects is not a duplicate.
	if _, err := ParseEnvelope([]byte(`{"version":"1.0","t":{"a":{"a":1},"b":[{"a":1},{"a":2}]}}` + "\n")); err != nil {
		t.Errorf("one name in two objects: %v", err)
	}
	if _, err := ParseEnvelope(append(bytes.Repeat([]byte{' '}, MaxUILine), '\n')); !errors.Is(err, ErrTooLong) {
		t.Errorf("a line over MaxUILine: %v", err)
	}
}

// ui.md §5.3: the error line is the spec's, and a refusal maps to the
// code and text of jump.md §11.
func TestTheErrorLineIsTheSpecsLine(t *testing.T) {
	for err, want := range map[error]string{
		ErrUnsupported:      `{"version":"1.0","error":{"code":"unsupported","surfaceId":"","message":"unsupported message"}}` + "\n",
		ErrTooLong:          `{"version":"1.0","error":{"code":"too-large","surfaceId":"","message":"message too long"}}` + "\n",
		ErrInvalid:          `{"version":"1.0","error":{"code":"invalid","surfaceId":"","message":"invalid message"}}` + "\n",
		io.ErrUnexpectedEOF: `{"version":"1.0","error":{"code":"invalid","surfaceId":"","message":"invalid message"}}` + "\n",
		ErrInvalidCall:      `{"version":"1.0","error":{"code":"INVALID_FUNCTION_CALL","surfaceId":"","message":"invalid function call"}}` + "\n",
	} {
		code, text := ErrorFor(err)
		if b, merr := MarshalError(code, "", text); merr != nil || string(b) != want {
			t.Errorf("%v: %s, %v", err, b, merr)
		}
	}
	// Each error that ErrorFor maps is one that proto answers.
	for _, err := range []error{ErrUnsupported, ErrTooLong, ErrInvalid, ErrInvalidCall, io.ErrUnexpectedEOF} {
		if !Refused(fmt.Errorf("reading: %w", err)) {
			t.Errorf("%v is not Refused", err)
		}
	}
	if Refused(io.EOF) {
		t.Errorf("a clean end is Refused")
	}
	b, err := MarshalError(CodeLimit, "s<1>", "too many surfaces")
	if want := `{"version":"1.0","error":{"code":"limit","surfaceId":"s<1>","message":"too many surfaces"}}` + "\n"; err != nil || string(b) != want {
		t.Errorf("with a surface: %s, %v", b, err)
	}
	for _, bad := range []struct {
		code     Code
		id, text string
	}{
		{"VALIDATION_FAILED", "", "x"},
		{"", "", "x"},
		{CodeInvalid, "", ""},
		{CodeInvalid, "", "\xff"},
		{CodeInvalid, "\xff", "x"},
	} {
		if _, err := MarshalError(bad.code, bad.id, bad.text); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

// A2UI's generic error (renderer_to_agent.json, copied in
// internal/ui/a2ui/testdata): version and error only; error has a string
// code that is none of the three validation codes, a string message, and
// exactly one of surfaceId and functionCallId. Each code's line holds
// that. The schema check itself comes with the checker of step 22 (b).
func TestEveryErrorLineHasTheShapeOfA2UIsGenericError(t *testing.T) {
	for _, code := range []Code{CodeInvalid, CodeUnsupported, CodeTooLarge, CodeLimit, CodeNotAllowed, CodeInvalidCall} {
		b, err := MarshalError(code, "", "x")
		if err != nil {
			t.Fatal(err)
		}
		var line map[string]map[string]any
		var top map[string]json.RawMessage
		if json.Unmarshal(b, &top) != nil || len(top) != 2 || string(top["version"]) != `"1.0"` {
			t.Fatalf("%s: not the envelope", b)
		}
		delete(top, "version")
		raw, _ := json.Marshal(top)
		if err := json.Unmarshal(raw, &line); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		e := line["error"]
		c, _ := e["code"].(string)
		_, msg := e["message"].(string)
		_, sid := e["surfaceId"].(string)
		_, fid := e["functionCallId"]
		if c == "" || c == "VALIDATION_FAILED" || c == "UNALLOWED_PARENT" || c == "UNALLOWED_CHILD" || !msg || !sid || fid {
			t.Errorf("%s is not A2UI's generic error", b)
		}
	}
}

// FuzzLineReader keeps the reader's bound and framing (ui.md §16): each
// line it gives ends in its only LF and fits the bound; the lines are the
// input's prefix, in order; and it stops exactly where the input ends,
// ends inside a line, or holds a line over the bound. A small bound,
// from the input, lets the fuzzer reach it; short reads split lines
// across reads.
func FuzzLineReader(f *testing.F) {
	f.Add(byte(0), false, []byte("a\nbb\n"))
	f.Add(byte(3), true, []byte("{\"version\":\"1.0\"}\npartial"))
	f.Add(byte(0), true, bytes.Repeat([]byte{'x'}, 40))
	f.Add(byte(40), false, []byte("\n\n\n"))
	f.Fuzz(func(t *testing.T, size byte, short bool, in []byte) {
		max := 16 + int(size)%48
		var r io.Reader = bytes.NewReader(in)
		if short {
			r = iotest.OneByteReader(r)
		}
		l := newLineReader(r, max)
		pos := 0
		for {
			line, err := l.Next()
			if err != nil {
				rest := in[pos:]
				switch {
				case err == io.EOF:
					if len(rest) != 0 {
						t.Fatalf("EOF with %d bytes left", len(rest))
					}
				case err == io.ErrUnexpectedEOF:
					if len(rest) == 0 || len(rest) >= max || bytes.IndexByte(rest, '\n') >= 0 {
						t.Fatalf("an end inside a line, but the rest is %q", rest)
					}
				case errors.Is(err, ErrTooLong):
					if i := bytes.IndexByte(rest, '\n'); i >= 0 && i < max || i < 0 && len(rest) < max {
						t.Fatalf("too long, but the rest is %q (bound %d)", rest, max)
					}
				default:
					t.Fatalf("a refusal of an unknown kind: %v", err)
				}
				return
			}
			if len(line) == 0 || len(line) > max || bytes.IndexByte(line, '\n') != len(line)-1 {
				t.Fatalf("the line %q (bound %d)", line, max)
			}
			if !bytes.HasPrefix(in[pos:], line) {
				t.Fatalf("the line %q is not the input's next bytes", line)
			}
			pos += len(line)
		}
	})
}

// referenceEnvelope is ParseEnvelope's rule written another way, with
// encoding/json's map decoding for the top level: the fuzz target checks
// that the two agree on every line.
func referenceEnvelope(line []byte) (Envelope, bool) {
	b, ok := bytes.CutSuffix(line, []byte{'\n'})
	if len(line) > MaxUILine || !ok || bytes.IndexByte(b, '\n') >= 0 || !utf8.Valid(b) || noDuplicates(b) != nil {
		return Envelope{}, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m) != 2 {
		return Envelope{}, false
	}
	var version string
	if json.Unmarshal(m["version"], &version) != nil || version != Version {
		return Envelope{}, false
	}
	for name, body := range m {
		if name != "version" && name != "" {
			return Envelope{Type: name, Body: body}, true
		}
	}
	return Envelope{}, false
}

// FuzzParseEnvelope: a refused line changes no state, here the line and
// the envelope given back; an accepted one has no duplicate member, and
// its body is valid JSON that is in the line; and ParseEnvelope agrees
// with referenceEnvelope on what it accepts and what it gives back.
func FuzzParseEnvelope(f *testing.F) {
	f.Add([]byte(`{"version":"1.0","mosey_handup":{"destination":"B"}}` + "\n"))
	f.Add([]byte(`{"createSurface":{"a":[1,{"b":null}]},"version":"1.0"}` + "\n"))
	f.Add([]byte(`{"version":"1.0","t":{"a":1,"a":2}}` + "\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		before := append([]byte(nil), line...)
		e, err := ParseEnvelope(line)
		if !bytes.Equal(line, before) {
			t.Fatalf("ParseEnvelope changed its input")
		}
		if ref, ok := referenceEnvelope(before); ok != (err == nil) || ref.Type != e.Type || !bytes.Equal(ref.Body, e.Body) {
			t.Fatalf("%q: ParseEnvelope gave %q %s, %v; the reference %q %s, %v", line, e.Type, e.Body, err, ref.Type, ref.Body, ok)
		}
		if err != nil {
			if e.Type != "" || e.Body != nil {
				t.Fatalf("refused %q (%v) but gave %+v", line, err, e)
			}
			if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrTooLong) {
				t.Fatalf("a refusal of an unknown kind: %v", err)
			}
			return
		}
		if e.Type == "" || e.Type == "version" || !json.Valid(e.Body) || !bytes.Contains(line, e.Body) {
			t.Fatalf("%q gave %+v", line, e)
		}
		if noDuplicates(e.Body) != nil {
			t.Fatalf("%q: the body has a duplicate", line)
		}
		if len(e.Body) > 0 {
			e.Body[0] ^= 0xff
			if !bytes.Equal(line, before) {
				t.Fatalf("the body shares the line's bytes")
			}
		}
	})
}

// ui.md §5.4: the capabilities line is the spec's line, with the ids in
// the order of the table, and an owner can tell it from every other line.
func TestTheCapabilitiesLineIsTheSpecsLine(t *testing.T) {
	b, err := MarshalCapabilities([]string{"https://a/m", "https://b/basic"})
	want := `{"a2uiRendererCapabilities":{"1.0":{"supportedCatalogIds":["https://a/m","https://b/basic"]}}}` + "\n"
	if err != nil || string(b) != want {
		t.Fatalf("got %s, %v", b, err)
	}
	if !IsCapabilities(b) {
		t.Errorf("IsCapabilities does not know the line")
	}
	e, _ := MarshalError(CodeInvalid, "", "x")
	for _, other := range [][]byte{e, []byte(`{"version":"1.0","action":{}}` + "\n"), []byte("{\n"),
		[]byte(`{"version":"1.0","rendererCapabilities":{"supportedCatalogIds":[]}}` + "\n"),
		[]byte(`{"a2uiRendererCapabilities":"1.0"}` + "\n"),
		[]byte(`{"a2uiRendererCapabilities":{},"version":"1.0"}` + "\n"),
		[]byte(`{"a2uiRendererCapabilities":{},"a2uiRendererCapabilities":{}}` + "\n"),
		[]byte(`{"a2uiRendererCapabilities":{}}`)} {
		if IsCapabilities(other) {
			t.Errorf("IsCapabilities takes %s", other)
		}
	}
	for _, bad := range [][]string{nil, {""}, {"x", "\xff"}} {
		if _, err := MarshalCapabilities(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
