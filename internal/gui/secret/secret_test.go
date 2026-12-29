package secret

import (
	"bytes"
	"strings"
	"testing"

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
