package secret

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

func TestMaxFieldTextIsTheBoundOfTheCatalog(t *testing.T) {
	if MaxFieldText != a2ui.MaxFieldText {
		t.Fatalf("MaxFieldText %d, a2ui.MaxFieldText %d", MaxFieldText, a2ui.MaxFieldText)
	}
}

func TestMaxLongTextIsTheBoundOfTheWire(t *testing.T) {
	if MaxLongText != tlv.MaxLongText {
		t.Fatalf("MaxLongText %d, tlv.MaxLongText %d", MaxLongText, tlv.MaxLongText)
	}
}

// ui.md §7: a longText field takes MaxLongText bytes, and lines and tabs,
// but no other control character; a field of one line takes neither.
func TestALongTextFieldTakesLinesAndMaxLongTextBytes(t *testing.T) {
	e := NewLong()
	if !e.Long() || New().Long() {
		t.Fatal("Long does not tell the two apart")
	}
	if !e.Insert("one\ntwo\tthree") {
		t.Fatal("LF and TAB refused")
	}
	for _, s := range []string{"\r", "\x1b", "\x7f", "\u0085"} {
		if e.Insert(s) {
			t.Errorf("%q taken", s)
		}
	}
	if !e.Insert(strings.Repeat("x", MaxLongText-e.Len())) || e.Len() != MaxLongText {
		t.Errorf("a text of exactly MaxLongText bytes: %d", e.Len())
	}
	if e.Insert("x") {
		t.Error("a text over MaxLongText taken")
	}
	if New().Insert("a\nb") {
		t.Error("a field of one line takes LF")
	}
}

func TestTheFieldCountsACharacterForEachRune(t *testing.T) {
	e := New()
	for _, s := range []string{"p", "é", "語"} {
		if !e.Insert(s) {
			t.Fatalf("%q refused", s)
		}
	}
	if e.Runes() != 3 || string(e.Bytes()) != "pé語" {
		t.Errorf("%d runes, %q", e.Runes(), e.Bytes())
	}
	e.Backspace()
	if string(e.Bytes()) != "pé" {
		t.Errorf("after a backspace %q", e.Bytes())
	}
}

func TestInsertRefusesAllOfABadText(t *testing.T) {
	e := New()
	e.Insert("ok")
	for _, s := range []string{"", "\xff", "a\nb", "\t", "\x7f", "\u0085", strings.Repeat("x", MaxFieldText-1)} {
		if e.Insert(s) {
			t.Errorf("%q taken", s)
		}
	}
	if e.Len() != 2 {
		t.Errorf("a refused text changed the value: %d bytes", e.Len())
	}
	if !e.Insert(strings.Repeat("x", MaxFieldText-2)) || e.Len() != MaxFieldText {
		t.Errorf("a value of exactly MaxFieldText bytes: %d", e.Len())
	}
}

// ui.md §5.6: Wipe zeroes the whole array, and with it the string that
// the renderer's data model shares.
func TestWipeZeroesTheTextAndTheStringThatSharesIt(t *testing.T) {
	e := New()
	e.Insert("hunter2")
	shared := a2ui.SharedString(e.Bytes())
	buf := e.b[:cap(e.b)]
	e.Wipe()
	if !bytes.Equal(buf, make([]byte, MaxFieldText)) || e.Len() != 0 {
		t.Error("Wipe left bytes")
	}
	if shared.S != string(make([]byte, 7)) {
		t.Errorf("the shared string kept %q", shared.S)
	}
}

// FuzzEntryOps holds an Entry, of one line and of a longText field, to a
// model of runes through any sequence of edits: the text is valid UTF-8
// within its bound, its array never grows, and the bytes past it are
// zero. A longText field takes LF and TAB too.
func FuzzEntryOps(f *testing.F) {
	f.Add([]byte("ipw\x00bi\xc3\xa9\x00t"))
	f.Add([]byte("i\xff\x00w"))
	f.Add([]byte("r\x00ib\x00b\x00bt"))
	f.Add([]byte("ia\nb\tc\x00b"))
	// A paste (op 6) of MaxLongText bytes, and one of a byte more.
	f.Add(append(append([]byte{6}, bytes.Repeat([]byte("x"), MaxLongText)...), 0))
	f.Add(append(append([]byte{6}, bytes.Repeat([]byte("x"), MaxLongText+1)...), 0))
	f.Fuzz(func(t *testing.T, ops []byte) {
		entryOps(t, New(), MaxFieldText, ops)
		entryOps(t, NewLong(), MaxLongText, ops)
	})
}

// entryOps runs ops on e, a new field whose bound is max, against a
// model.
func entryOps(t *testing.T, e *Entry, max int, ops []byte) {
	{
		start := &e.b[:1][0]
		var model []rune
		for len(ops) > 0 {
			op := ops[0]
			ops = ops[1:]
			switch op % 3 {
			case 0:
				// Insert the text up to the next 0 byte, as typed (op
				// odd) or as a paste (op even).
				i := bytes.IndexByte(ops, 0)
				if i < 0 {
					i = len(ops)
				}
				s := string(ops[:i])
				ops = ops[min(i+1, len(ops)):]
				want := s != "" && utf8.ValidString(s) && len(string(model))+len(s) <= max &&
					!strings.ContainsFunc(s, func(r rune) bool {
						if e.Long() && (r == '\n' || r == '\t') {
							return false
						}
						return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)
					})
				insert := e.Insert
				if op%2 == 0 {
					insert = func(s string) bool { return e.InsertBytes([]byte(s)) }
				}
				if got := insert(s); got != want {
					t.Fatalf("Insert(%q) = %v, want %v", s, got, want)
				}
				if want {
					model = append(model, []rune(s)...)
				}
			case 1:
				e.Backspace()
				if len(model) > 0 {
					model = model[:len(model)-1]
				}
			case 2:
				e.Wipe()
				model = nil
			}
			if !utf8.Valid(e.b) || e.Len() > max || string(e.Bytes()) != string(model) || e.Runes() != len(model) {
				t.Fatalf("the value %q, the model %q", e.b, string(model))
			}
			if cap(e.b) != max || &e.b[:1][0] != start {
				t.Fatal("the array grew")
			}
			if rest := e.b[len(e.b):cap(e.b)]; !bytes.Equal(rest, make([]byte, len(rest))) {
				t.Fatal("bytes past the value are not zero")
			}
		}
	}
}

// A paste's CR LF becomes LF in place, as a textarea takes it, and a
// lone CR stays, so that the field refuses it (ui.md §7).
func TestLineEndsMakesEachCRLFAnLF(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb\r\n": "a\nb\n", "a\rb": "a\rb", "\r\r\n": "\r\n", "": "", "a\n\r": "a\n\r",
	} {
		b := []byte(in)
		got := LineEnds(b)
		if string(got) != want {
			t.Errorf("LineEnds(%q) = %q, want %q", in, got, want)
		}
		if len(got) > 0 && &got[0] != &b[0] {
			t.Errorf("LineEnds(%q) made a new array", in)
		}
	}
	e := NewLong()
	if !e.InsertBytes(LineEnds([]byte("one\r\ntwo"))) || string(e.Bytes()) != "one\ntwo" {
		t.Errorf("the field holds %q", e.Bytes())
	}
}

// LineEnds reads a paste, which a remote program can put on the
// clipboard (OSC 52). It agrees with strings.ReplaceAll, in place.
func FuzzLineEnds(f *testing.F) {
	for _, s := range []string{"a\r\nb", "\r\r\n\n", "\r", "\n\r", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		b := []byte(s)
		got := LineEnds(b)
		if want := strings.ReplaceAll(s, "\r\n", "\n"); string(got) != want {
			t.Fatalf("LineEnds(%q) = %q, want %q", s, got, want)
		}
		if cap(got) != cap(b) {
			t.Fatal("LineEnds made a new array")
		}
	})
}
