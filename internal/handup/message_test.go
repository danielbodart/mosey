package handup

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// msg is a message's bytes: t, then the length of v, then v.
func msg(t byte, v ...byte) []byte {
	b := []byte{t}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(v)))
	return append(b, v...)
}

// elem is a REQUEST element's bytes.
func elem(t byte, v string) []byte { return msg(t, []byte(v)...) }

// cat joins byte slices.
func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

var testID = ID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

// jump.md §13: each message's bytes, as the table gives them.
func TestEachMessageEncodesAsTheSpecsTable(t *testing.T) {
	for _, c := range []struct {
		m    Message
		want []byte
	}{
		{Message{Type: MsgRejoin, ID: testID}, msg(0x02, testID[:]...)},
		{Message{Type: MsgAnswer, State: AnswerStarted}, msg(0x03, 0)},
		{Message{Type: MsgAnswer, State: AnswerNest, Reason: ReasonNotTopCode}, msg(0x03, 1, 7)},
		{Message{Type: MsgAnswer, State: AnswerHeld}, msg(0x03, 2)},
		{Message{Type: MsgAnswer, State: AnswerUnknown}, msg(0x03, 3)},
		{Message{Type: MsgExit, Status: 255}, msg(0x04, 255)},
	} {
		got, err := c.m.Append(nil)
		if err != nil || !bytes.Equal(got, c.want) {
			t.Errorf("%+v: % x, %v; want % x", c.m, got, err, c.want)
		}
	}
	m, err := RequestMessage(testID, Asked{Request: Request{Destination: "B", Session: "work", Command: "htop"}, Origin: OriginRoot})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := m.Append(nil)
	want := msg(0x01, cat(testID[:], elem(0x01, "B"), msg(0x02, 1), elem(0x03, "work"), elem(0x07, "htop"))...)
	if !bytes.Equal(got, want) {
		t.Errorf("REQUEST % x; want % x", got, want)
	}
}

// jump.md §13: the tails of REJOIN, ANSWER and EXIT are skipped; ANSWER
// takes any reason byte, which is an open set, but no unknown state.
func TestTailsAreSkippedAndAnUnknownStateIsAProtocolError(t *testing.T) {
	m, err := ParseMessage(msg(0x03, 1, 200, 9, 9))
	if err != nil || m.State != AnswerNest || m.Reason != 200 {
		t.Errorf("a nest with a tail: %+v, %v", m, err)
	}
	if m, err := ParseMessage(msg(0x04, 3, 0)); err != nil || m.Status != 3 {
		t.Errorf("an EXIT with a tail: %+v, %v", m, err)
	}
	for _, b := range [][]byte{
		msg(0x03, 4),              // an unknown state
		msg(0x03, 1),              // a nest without its reason
		msg(0x03),                 // an ANSWER without its state
		msg(0x04),                 // an EXIT without its status
		msg(0x02, testID[:15]...), // a REJOIN without its whole id
		msg(0x01, testID[:15]...), // a REQUEST without its whole id
		msg(0x05, 1),              // an unknown critical type
		msg(0x04, 1)[:3],          // a length past the end
		append(msg(0x04, 1), 0),   // a byte past the length
	} {
		if m, err := ParseMessage(b); !errors.Is(err, ErrProtocol) || !reflect.DeepEqual(m, Message{}) {
			t.Errorf("% x: %+v, %v", b, m, err)
		}
	}
	if m, err := ParseMessage(msg(0x85, 1, 2)); err != nil || m.Type != 0x85 {
		t.Errorf("an unknown type that may be skipped: %+v, %v", m, err)
	}
}

// jump.md §13: a message over MaxHandupMessage, or a stream that ends
// inside one, is a protocol error; an unknown type that may be skipped
// is skipped; a clean end between messages is io.EOF.
func TestReadMessageBoundsTheLengthAndSkipsOptionalTypes(t *testing.T) {
	r := bytes.NewReader(cat(msg(0x90, 1, 2, 3), msg(0x04, 7)))
	if m, err := ReadMessage(r); err != nil || m.Type != MsgExit || m.Status != 7 {
		t.Errorf("%+v, %v", m, err)
	}
	if _, err := ReadMessage(r); err != io.EOF {
		t.Errorf("at the end: %v", err)
	}
	over := []byte{0x90, 0, 0}
	binary.LittleEndian.PutUint16(over[1:], MaxHandupMessage-headerSize+1)
	if _, err := ReadMessage(io.MultiReader(bytes.NewReader(over), zeros{})); !errors.Is(err, ErrProtocol) {
		t.Errorf("a message of MaxHandupMessage+1: %v", err)
	}
	for _, b := range [][]byte{{0x04}, {0x04, 1, 0}} {
		if _, err := ReadMessage(bytes.NewReader(b)); !errors.Is(err, ErrProtocol) {
			t.Errorf("an end inside % x: %v", b, err)
		}
	}
	largest := msg(0x90, make([]byte, MaxHandupMessage-headerSize)...)
	if m, err := ReadMessage(bytes.NewReader(cat(largest, msg(0x04, 0)))); err != nil || m.Type != MsgExit {
		t.Errorf("after a message of MaxHandupMessage: %+v, %v", m, err)
	}
}

// zeros reads as many zero bytes as asked.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// jump.md §13: a REQUEST's elements, checked in full; an unknown critical
// element or origin kind is not understood (nest, unsupported) only in a
// REQUEST that is otherwise well formed.
func TestARequestsElementsAreCheckedInFull(t *testing.T) {
	ok := cat(elem(0x01, "B"), msg(0x02, 0, 9, 9), elem(0x04, "\x01"), elem(0x05, "src"), elem(0x06, "ls\t-l"), msg(0x9f, 1))
	a, err := ParseRequest(ok)
	if want := (Asked{Request: Request{Destination: "B", New: true, Dir: "src", Type: "ls\t-l"}, Origin: OriginUser}); err != nil || a != want {
		t.Errorf("%+v, %v", a, err)
	}
	for name, b := range map[string][]byte{
		"no destination":      msg(0x02, 0),
		"no origin":           elem(0x01, "B"),
		"out of order":        cat(msg(0x02, 0), elem(0x01, "B")),
		"twice":               cat(elem(0x01, "B"), elem(0x01, "C"), msg(0x02, 0)),
		"an empty origin":     cat(elem(0x01, "B"), msg(0x02)),
		"an empty session":    cat(elem(0x01, "B"), msg(0x02, 0), elem(0x03, "")),
		"a bad destination":   cat(elem(0x01, "-B"), msg(0x02, 0)),
		"a bad session":       cat(elem(0x01, "B"), msg(0x02, 0), elem(0x03, "a b")),
		"new of 2":            cat(elem(0x01, "B"), msg(0x02, 0), msg(0x04, 2)),
		"session and new":     cat(elem(0x01, "B"), msg(0x02, 0), elem(0x03, "w"), msg(0x04, 1)),
		"type and command":    cat(elem(0x01, "B"), msg(0x02, 0), elem(0x06, "a"), elem(0x07, "b")),
		"an overrun":          cat(elem(0x01, "B"), msg(0x02, 0))[:5],
		"a header cut short":  cat(elem(0x01, "B"), msg(0x02, 0), []byte{0x80, 0}),
		"unknown, and no dst": cat(msg(0x02, 0), elem(0x08, "x")),
	} {
		if a, err := ParseRequest(b); !errors.Is(err, ErrProtocol) || a != (Asked{}) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
	}
	for name, b := range map[string][]byte{
		"an unknown critical element":  cat(elem(0x01, "B"), msg(0x02, 0), elem(0x08, "x")),
		"a first element of type 0x00": cat(elem(0x00, "x"), elem(0x01, "B"), msg(0x02, 0)),
		"an unknown origin kind":       cat(elem(0x01, "B"), msg(0x02, 2)),
	} {
		if a, err := ParseRequest(b); !errors.Is(err, ErrNotUnderstood) || a != (Asked{}) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
	}
}

// jump.md §11.2, §13: the largest request fits in one message, as it fits
// in one line.
func TestTheLargestRequestFitsInMaxHandupMessage(t *testing.T) {
	a := Asked{Request: Request{
		Destination: strings.Repeat("d", bootstrap.MaxDestination),
		Session:     strings.Repeat("s", bootstrap.MaxSessionName),
		Dir:         strings.Repeat("x", bootstrap.MaxStartText),
		Command:     strings.Repeat("c", bootstrap.MaxStartText),
	}, Origin: OriginRoot}
	m, err := RequestMessage(testID, a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Append(nil)
	if err != nil || len(b) > MaxHandupMessage {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	got, err := ParseMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := ParseRequest(got.Elements); err != nil || back != a || got.ID != testID {
		t.Errorf("it does not read back: %v", err)
	}
}

// jump.md §13: a reason byte that this build does not know reaches the
// command as reason-N.
func TestAReasonByteHasItsNameOrReasonN(t *testing.T) {
	for r, want := range map[Reason]string{
		1: "no-agent", 2: "unknown-host-key", 3: "chain", 4: "connect-failed",
		5: "unsupported", 6: "busy", 7: "not-top", 0: "reason-0", 8: "reason-8", 255: "reason-255",
	} {
		if got := r.Name(); got != want || !validReason(got) {
			t.Errorf("%d: %q", r, got)
		}
	}
}

// FuzzParseMessage holds jump.md §13's invariant, the hello's
// (transport.md §3.6): a refused input changes no state, here the input
// and the message given back; an accepted message of a known type
// re-encodes to the same bytes less its tail, and reads back the same.
func FuzzParseMessage(f *testing.F) {
	f.Add(msg(0x01, cat(testID[:], elem(0x01, "B"), msg(0x02, 0))...))
	f.Add(msg(0x02, cat(testID[:], []byte{9})...))
	f.Add(msg(0x03, 1, 200, 1))
	f.Add(msg(0x03, 0))
	f.Add(msg(0x04, 0, 1, 2))
	f.Add(msg(0x85, 1))
	f.Add(msg(0x05))
	f.Fuzz(func(t *testing.T, b []byte) {
		before := append([]byte(nil), b...)
		m, err := ParseMessage(b)
		if !bytes.Equal(b, before) {
			t.Fatal("ParseMessage changed its input")
		}
		if err != nil {
			if !errors.Is(err, ErrProtocol) {
				t.Fatalf("a refusal of an unknown kind: %v", err)
			}
			if !reflect.DeepEqual(m, Message{}) {
				t.Fatalf("refused % x but gave %+v", b, m)
			}
			return
		}
		if !m.Type.known() {
			if m.Type&msgIgnorable == 0 || !reflect.DeepEqual(m, Message{Type: m.Type}) {
				t.Fatalf("accepted % x as %+v", b, m)
			}
			return
		}
		// The value less its tail: what this build knows of it.
		v := b[headerSize:]
		switch m.Type {
		case MsgRejoin:
			v = v[:IDSize]
		case MsgAnswer:
			v = v[:1]
			if m.State == AnswerNest {
				v = b[headerSize : headerSize+2]
			}
		case MsgExit:
			v = v[:1]
		}
		got, err := m.Append(nil)
		if want := msg(b[0], v...); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("% x re-encodes as % x, %v; want % x", b, got, err, want)
		}
		again, err := ParseMessage(got)
		if err != nil || again.Type != m.Type || again.ID != m.ID || again.State != m.State ||
			again.Reason != m.Reason || again.Status != m.Status || !bytes.Equal(again.Elements, m.Elements) {
			t.Fatalf("% x reads back as %+v, %v; want %+v", got, again, err, m)
		}
	})
}

// strip is b, a REQUEST's elements, less what a receiver skips: the
// optional elements and the origin's tail. It is the reference for
// FuzzParseRequest, so it reads only the element framing.
func strip(b []byte) []byte {
	var out []byte
	for len(b) >= elemHeader {
		n := int(binary.LittleEndian.Uint16(b[1:3]))
		if n > len(b)-elemHeader {
			break
		}
		e := b[:elemHeader+n]
		b = b[elemHeader+n:]
		switch {
		case e[0]&elemOptional != 0:
		case e[0] == elemOrigin && n > 1:
			out = append(out, msg(elemOrigin, e[elemHeader])...)
		default:
			out = append(out, e...)
		}
	}
	return out
}

// FuzzParseRequest holds jump.md §13's invariant for a REQUEST's
// elements: a refused input changes no state; an accepted one re-encodes
// to the same bytes less its unknown optional elements and its origin's
// tail, and reads back the same.
func FuzzParseRequest(f *testing.F) {
	f.Add(cat(elem(0x01, "B"), msg(0x02, 0)))
	f.Add(cat(elem(0x01, "dan@b.example"), msg(0x02, 1, 7), elem(0x03, "work"), elem(0x05, "/tmp/漢"), elem(0x07, "htop"), msg(0x81, 1)))
	f.Add(cat(elem(0x01, "B"), msg(0x02, 0), msg(0x04, 1), elem(0x06, "ls\t-l ")))
	f.Add(cat(elem(0x01, "B"), msg(0x02, 3)))
	f.Add(cat(elem(0x01, "B"), msg(0x02, 0), elem(0x08, "x")))
	f.Add(cat(elem(0x00, "x"), elem(0x01, "B"), msg(0x02, 0)))
	f.Fuzz(func(t *testing.T, b []byte) {
		before := append([]byte(nil), b...)
		a, err := ParseRequest(b)
		if !bytes.Equal(b, before) {
			t.Fatal("ParseRequest changed its input")
		}
		if err != nil {
			if a != (Asked{}) {
				t.Fatalf("refused % x (%v) but gave %+v", b, err, a)
			}
			if !errors.Is(err, ErrProtocol) && !errors.Is(err, ErrNotUnderstood) {
				t.Fatalf("a refusal of an unknown kind: %v", err)
			}
			return
		}
		got, err := AppendRequest(nil, a)
		if want := strip(b); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("% x re-encodes as % x, %v; want % x", b, got, err, want)
		}
		if again, err := ParseRequest(got); err != nil || again != a {
			t.Fatalf("% x reads back as %+v, %v; want %+v", got, again, err, a)
		}
	})
}
