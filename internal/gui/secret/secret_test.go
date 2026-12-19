package secret

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

func TestMaxSecretIsTheBoundOfTheActionEvent(t *testing.T) {
	if MaxSecret != a2ui.MaxSecret {
		t.Fatalf("MaxSecret %d, a2ui.MaxSecret %d", MaxSecret, a2ui.MaxSecret)
	}
}

func TestTheFieldShowsADotForEachCharacter(t *testing.T) {
	e := New()
	for _, s := range []string{"p", "é", "語"} {
		if !e.Insert(s) {
			t.Fatalf("%q refused", s)
		}
	}
	if e.Runes() != 3 || e.Visible() != Dot+Dot+Dot {
		t.Errorf("%d runes, shows %q", e.Runes(), e.Visible())
	}
	e.Reveal(true)
	if !e.Shown() || e.Visible() != "pé語" {
		t.Errorf("shown %v %q", e.Shown(), e.Visible())
	}
	e.Backspace()
	if e.Visible() != "pé" {
		t.Errorf("after a backspace %q", e.Visible())
	}
}

func TestInsertRefusesAllOfABadText(t *testing.T) {
	e := New()
	e.Insert("ok")
	for _, s := range []string{"", "\xff", "a\nb", "\t", "\x7f", "\u0085", strings.Repeat("x", MaxSecret-1)} {
		if e.Insert(s) {
			t.Errorf("%q taken", s)
		}
	}
	if e.Len() != 2 {
		t.Errorf("a refused text changed the value: %d bytes", e.Len())
	}
	if !e.Insert(strings.Repeat("x", MaxSecret-2)) || e.Len() != MaxSecret {
		t.Errorf("a value of exactly MaxSecret bytes: %d", e.Len())
	}
}

// ui.md §5.6 rule 2: the field is zeroed when it gives its value, and by
// Wipe; the bytes that Take gives are the caller's.
func TestTakeLeavesNoCopyAndWipeZeroes(t *testing.T) {
	e := New()
	e.Insert("hunter2")
	old := e.b[:cap(e.b)]
	e.Reveal(true)
	v := e.Take()
	if string(v) != "hunter2" || e.Len() != 0 || e.Shown() {
		t.Fatalf("Take gave %q and left %d bytes, shown %v", v, e.Len(), e.Shown())
	}
	if &e.b[:1][0] == &old[0] {
		t.Error("the field kept the taken buffer")
	}
	e.Insert("second")
	buf := e.b[:cap(e.b)]
	e.Wipe()
	if !bytes.Equal(buf, make([]byte, MaxSecret)) || e.Len() != 0 {
		t.Error("Wipe left bytes")
	}
}

// FuzzEntryOps holds an Entry to a model of runes through any sequence
// of edits: the value is valid UTF-8 within MaxSecret, its array never
// grows, the bytes past it are zero, and Take gives the model's text.
func FuzzEntryOps(f *testing.F) {
	f.Add([]byte("ipw\x00bi\xc3\xa9\x00t"))
	f.Add([]byte("i\xff\x00w"))
	f.Add([]byte("r\x00ib\x00b\x00bt"))
	f.Fuzz(func(t *testing.T, ops []byte) {
		e := New()
		start := &e.b[:1][0]
		var model []rune
		for len(ops) > 0 {
			op := ops[0]
			ops = ops[1:]
			switch op % 5 {
			case 0:
				// Insert the text up to the next 0 byte, as typed (op
				// odd) or as a paste (op even).
				i := bytes.IndexByte(ops, 0)
				if i < 0 {
					i = len(ops)
				}
				s := string(ops[:i])
				ops = ops[min(i+1, len(ops)):]
				want := s != "" && utf8.ValidString(s) && len(string(model))+len(s) <= MaxSecret &&
					!strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) })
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
				e.Reveal(!e.Shown())
			case 3:
				e.Wipe()
				model = nil
			case 4:
				if v := e.Take(); string(v) != string(model) {
					t.Fatalf("Take gave %q, want %q", v, string(model))
				}
				model, start = nil, &e.b[:1][0]
			}
			if !utf8.Valid(e.b) || e.Len() > MaxSecret || string(e.b) != string(model) || e.Runes() != len(model) {
				t.Fatalf("the value %q, the model %q", e.b, string(model))
			}
			if cap(e.b) != MaxSecret || &e.b[:1][0] != start {
				t.Fatal("the array grew")
			}
			if rest := e.b[len(e.b):cap(e.b)]; !bytes.Equal(rest, make([]byte, len(rest))) {
				t.Fatal("bytes past the value are not zero")
			}
		}
	})
}
