package handup

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// The canonical line of jump.md §12.1's example.
func TestARequestMarshalsToTheSpecsLine(t *testing.T) {
	b, err := MarshalRequest(Request{Destination: "B", Session: "work", Dir: "src", Command: "htop"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":"1.0","mosey_handup":{"destination":"B","session":"work","dir":"src","command":"htop"}}` + "\n"
	if string(b) != want {
		t.Errorf("got %s", b)
	}
}

// jump.md §11.2: each byte of a value becomes at most 2 bytes under
// json.Encoder with SetEscapeHTML(false), so the largest request mosey
// writes is about 6.3 KiB, under MaxUILine. Each value here is at the top
// of its grammar, made of the character that grows most in it.
func TestTheLargestValidRequestFitsInMaxUILine(t *testing.T) {
	sname := strings.Repeat("s", bootstrap.MaxSessionName)
	// Each text is at most MaxStartText bytes: a character of n bytes
	// fits MaxStartText/n times.
	fill := func(c string, max int) string { return strings.Repeat(c, max/len(c)) }
	growers := []string{`"`, `\`, "\t", " ", " ", "<", "&"}
	longest := 0
	for _, dest := range []string{`"`, `\`} {
		for _, dir := range growers {
			for _, text := range growers {
				for _, asType := range []bool{false, true} {
					if dir == "\t" {
						continue // TAB is not in dirtext
					}
					r := Request{
						Destination: fill(dest, bootstrap.MaxDestination),
						Session:     sname,
						Dir:         fill(dir, bootstrap.MaxStartText),
					}
					if asType {
						r.Type = fill(text, bootstrap.MaxStartText)
					} else {
						r.Command = fill(text, bootstrap.MaxStartText)
					}
					b, err := MarshalRequest(r)
					if err != nil {
						t.Fatalf("%q %q %q: %v", dest, dir, text, err)
					}
					longest = max(longest, len(b))
					if got, err := ParseRequest(b); err != nil || got != r {
						t.Fatalf("the largest request does not read back: %v", err)
					}
				}
			}
		}
	}
	// Two bytes for each byte of the values, and the rest is under 150.
	if bound := 2*(bootstrap.MaxDestination+bootstrap.MaxSessionName+2*bootstrap.MaxStartText) + 150; longest > bound || longest > MaxUILine {
		t.Errorf("the largest request is %d bytes; the bound is %d and MaxUILine %d", longest, bound, MaxUILine)
	}
	t.Logf("the largest request is %d bytes", longest)
}

// jump.md §11.2: a line that is not valid JSON, has a duplicate member,
// or an unknown member in mosey_handup, is refused; so is any value
// outside its grammar (§12.1). Another type is unsupported.
func TestLinesOutsideTheGrammarAreRefused(t *testing.T) {
	invalid := []string{
		``,
		`{"version":"1.0","mosey_handup":{"destination":"B"}}`, // no LF
		`{"version":"1.0","mosey_handup":{"destination":"B"}}` + "\n\n",
		`{"version":"1.0","mosey_handup":{"destination":"B"}` + "\n",
		`["version"]` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B"}} {}` + "\n",
		`{"version":"2.0","mosey_handup":{"destination":"B"}}` + "\n",
		`{"version":1.0,"mosey_handup":{"destination":"B"}}` + "\n",
		`{"mosey_handup":{"destination":"B"}}` + "\n",
		`{"version":"1.0"}` + "\n",
		`{"version":"1.0","version":"1.0","mosey_handup":{"destination":"B"}}` + "\n",
		`{"version":"1.0","version":"1.0","mosey_handup":{"destination":"B"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B"},"mosey_handup":{"destination":"B"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B"},"error":{}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","destination":"C"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","agent":true}}` + "\n",
		`{"version":"1.0","mosey_handup":{}}` + "\n",
		`{"version":"1.0","mosey_handup":[]}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":""}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"-oProxyCommand=x"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"a b"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":5}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","session":"a b"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","session":""}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","new":false}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","new":"true"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","new":true,"session":"w"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","type":"a","command":"b"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","dir":"a\tb"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","command":"a\u001bb"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","command":"a\u0085b"}}` + "\n",
		`{"version":"1.0","mosey_handup":{"destination":"B","command":"` + strings.Repeat("x", bootstrap.MaxStartText+1) + `"}}` + "\n",
		"{\"version\":\"1.0\",\"mosey_handup\":{\"destination\":\"B\xff\"}}\n",
	}
	for _, l := range invalid {
		if r, err := ParseRequest([]byte(l)); !errors.Is(err, ErrInvalid) || r != (Request{}) {
			t.Errorf("%q: %+v, %v", l, r, err)
		}
	}
	for _, l := range []string{
		`{"version":"1.0","createSurface":{"surfaceId":"x"}}` + "\n",
		`{"createSurface":[1,{"a":[]}],"version":"1.0"}` + "\n",
		`{"version":"1.0","mosey_other":null}` + "\n",
	} {
		if _, err := ParseRequest([]byte(l)); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: %v, want unsupported", l, err)
		}
	}
	if _, err := ParseRequest(append(bytes.Repeat([]byte{' '}, MaxUILine), '\n')); !errors.Is(err, ErrTooLong) {
		t.Errorf("a line over MaxUILine: %v", err)
	}
}

// Members may come in any order, and escapes are read; the request is the
// same as the canonical line's.
func TestARequestInAnyOrderReadsAsTheCanonicalOne(t *testing.T) {
	r, err := ParseRequest([]byte(` { "mosey_handup" : { "new" : true , "destination" : "dan@B", "type":"ls\t-l" } , "version" : "1.0" } ` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Request{Destination: "dan@B", New: true, Type: "ls\t-l"}); r != want {
		t.Fatalf("got %+v", r)
	}
	b, _ := MarshalRequest(r)
	if want := `{"version":"1.0","mosey_handup":{"destination":"dan@B","new":true,"type":"ls\t-l"}}` + "\n"; string(b) != want {
		t.Errorf("canonical: %s", b)
	}
}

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

// proto's answers (jump.md §11.2, §12.1).
func TestProtosAnswersAreTheSpecsLines(t *testing.T) {
	b, err := MarshalNest(ReasonNoClient)
	if want := `{"version":"1.0","mosey_handup":{"state":"nest","reason":"no-client"}}` + "\n"; err != nil || string(b) != want {
		t.Errorf("nest: %s, %v", b, err)
	}
	b, err = MarshalError(ErrorMessage(ErrUnsupported))
	if want := `{"version":"1.0","error":{"message":"unsupported message"}}` + "\n"; err != nil || string(b) != want {
		t.Errorf("error: %s, %v", b, err)
	}
	for _, bad := range []string{"", "No-Client", "a b", strings.Repeat("r", maxReason+1)} {
		if _, err := MarshalNest(bad); err == nil {
			t.Errorf("reason %q accepted", bad)
		}
	}
	if _, err := MarshalNest("reason-255"); err != nil {
		t.Errorf("reason-255: %v", err)
	}
}

// The line reader's invariant (jump.md §18): a refused line changes no
// state, here the line itself and the request given back; an accepted
// one reads back the same from its canonical form, and the canonical
// form is a fixed point.
func FuzzParseRequest(f *testing.F) {
	for _, r := range []Request{
		{Destination: "B"},
		{Destination: "dan@b.example", Session: "work", Dir: "src", Command: "htop"},
		{Destination: "b", New: true, Dir: "/tmp/漢", Type: "ls\t-l "},
		{Destination: `"\`, Command: `<&>"\`},
	} {
		b, err := MarshalRequest(r)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`{"mosey_handup":{"new":true,"destination":"dan"},"version":"1.0"}` + "\n"))
	f.Add([]byte(`{"version":"1.0","createSurface":{"a":[1,2,{"b":null}]}}` + "\n"))
	f.Add([]byte(`{"version":"1.0","mosey_handup":{"destination":"B","destination":"C"}}` + "\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		before := append([]byte(nil), line...)
		r, err := ParseRequest(line)
		if !bytes.Equal(line, before) {
			t.Fatalf("ParseRequest changed its input")
		}
		if err != nil {
			if r != (Request{}) {
				t.Fatalf("refused %q (%v) but gave %+v", line, err, r)
			}
			if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrTooLong) {
				t.Fatalf("refusal of an unknown kind: %v", err)
			}
			return
		}
		b, err := MarshalRequest(r)
		if err != nil {
			t.Fatalf("accepted %q as %+v, which does not marshal: %v", line, r, err)
		}
		again, err := ParseRequest(b)
		if err != nil || again != r {
			t.Fatalf("%q reads as %+v; its canonical form %q reads as %+v, %v", line, r, b, again, err)
		}
		if c, _ := MarshalRequest(again); !bytes.Equal(c, b) {
			t.Fatalf("the canonical form %q is not a fixed point: %q", b, c)
		}
	})
}
