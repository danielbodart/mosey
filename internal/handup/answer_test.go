package handup

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

// Each answer proto writes reads back as itself (jump.md §12.1).
func TestEveryAnswerReadsBackAsItself(t *testing.T) {
	for _, a := range []Answer{
		{State: StateStarted},
		{State: StateNest, Reason: ReasonNoClient},
		{State: StateNest, Reason: "reason-255"},
		{State: StateExit},
		{State: StateExit, Status: 255},
		{State: StateGone},
	} {
		b, err := MarshalAnswer(a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		if got, err := ParseAnswer(b); err != nil || got != a {
			t.Errorf("%s reads as %+v, %v", b, got, err)
		}
	}
}

// Every member of a mosey message is critical (jump.md §11.2), so an
// answer with a member that its state does not take, or that this build
// does not know, is refused, as is one outside its grammar.
func TestAnswersOutsideTheGrammarAreRefused(t *testing.T) {
	invalid := []string{
		`{"version":"1.0","mosey_handup":{"state":"other"}}`,
		`{"version":"1.0","mosey_handup":{}}`,
		`{"version":"1.0","mosey_handup":{"state":"started","extra":1}}`,
		`{"version":"1.0","mosey_handup":{"state":"started","reason":"busy"}}`,
		`{"version":"1.0","mosey_handup":{"state":"gone","status":1}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest"}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":""}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":"Busy"}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":"busy\n"}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":"` + strings.Repeat("a", 33) + `"}}`,
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":"busy","reason":"chain"}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit"}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit","status":256}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit","status":-1}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit","status":1.0}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit","status":1e1}}`,
		`{"version":"1.0","mosey_handup":{"state":"exit","status":"1"}}`,
		`{"version":"2.0","mosey_handup":{"state":"started"}}`,
		`{"version":"1.0","mosey_handup":{"state":"started"},"other":{}}`,
	}
	for _, line := range invalid {
		if a, err := ParseAnswer([]byte(line + "\n")); !errors.Is(err, uisock.ErrInvalid) || a != (Answer{}) {
			t.Errorf("%q: %+v, %v", line, a, err)
		}
	}
	if _, err := ParseAnswer([]byte(`{"version":"1.0","mosey_handup":{"state":"started"}}`)); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a line with no LF: %v", err)
	}
	// A2UI's error, which proto sends for a line it refuses, is another
	// type: the command does not take it as an answer.
	b, err := uisock.MarshalError(uisock.CodeInvalid, "", uisock.MessageInvalid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseAnswer(b); !errors.Is(err, uisock.ErrUnsupported) {
		t.Errorf("an error line: %v", err)
	}
}

// FuzzParseAnswer: a refused line changes nothing and gives no answer;
// an accepted one marshals to the canonical form, which reads back as the
// same answer (jump.md §11.2's invariant for the line reader).
func FuzzParseAnswer(f *testing.F) {
	for _, a := range []Answer{
		{State: StateStarted},
		{State: StateNest, Reason: "unknown-host-key"},
		{State: StateExit, Status: 7},
		{State: StateGone},
	} {
		b, err := MarshalAnswer(a)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(`{"mosey_handup":{"status":3,"state":"exit"},"version":"1.0"}` + "\n"))
	f.Add([]byte(`{"version":"1.0","error":{"code":"invalid","surfaceId":"","message":"invalid message"}}` + "\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		before := append([]byte(nil), line...)
		a, err := ParseAnswer(line)
		if !bytes.Equal(line, before) {
			t.Fatalf("ParseAnswer changed its input")
		}
		if err != nil {
			if a != (Answer{}) {
				t.Fatalf("refused %q (%v) but gave %+v", line, err, a)
			}
			if !errors.Is(err, uisock.ErrInvalid) && !errors.Is(err, uisock.ErrUnsupported) && !errors.Is(err, uisock.ErrTooLong) {
				t.Fatalf("refusal of an unknown kind: %v", err)
			}
			return
		}
		canon, err := MarshalAnswer(a)
		if err != nil {
			t.Fatalf("accepted %+v does not marshal: %v", a, err)
		}
		again, err := ParseAnswer(canon)
		if err != nil || again != a {
			t.Fatalf("%q reads back as %+v, %v; want %+v", canon, again, err, a)
		}
		if b, _ := MarshalAnswer(again); !bytes.Equal(b, canon) {
			t.Fatalf("the canonical form is not stable: %q then %q", canon, b)
		}
	})
}
