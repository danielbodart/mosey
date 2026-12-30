package secret

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// entryOf is a field of one line, or a longText field, that holds s with
// the caret at its end.
func entryOf(t *testing.T, long bool, s string) *Entry {
	t.Helper()
	e := New()
	if long {
		e = NewLong()
	}
	if s != "" && !e.Insert(s) {
		t.Fatalf("%q refused", s)
	}
	return e
}

// both runs f for a field of one line and for a longText field: one edit
// model serves both (B34).
func both(t *testing.T, f func(t *testing.T, long bool)) {
	t.Run("one line", func(t *testing.T) { f(t, false) })
	t.Run("longText", func(t *testing.T) { f(t, true) })
}

func check(t *testing.T, e *Entry, text string, anchor, caret int) {
	t.Helper()
	if string(e.Bytes()) != text || e.Anchor() != anchor || e.Caret() != caret {
		t.Fatalf("the field holds %q, anchor %d, caret %d; want %q, %d, %d", e.Bytes(), e.Anchor(), e.Caret(), text, anchor, caret)
	}
}

func TestTypingGoesInAtTheCaret(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "ac")
		e.Move(Left, false)
		if !e.Insert("b") {
			t.Fatal("refused")
		}
		check(t, e, "abc", 2, 2)
		e.Move(Start, false)
		e.Insert("語")
		check(t, e, "語abc", 3, 3)
	})
}

func TestTypingReplacesTheSelection(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "hello world")
		e.Select(0, 5)
		e.Insert("é")
		check(t, e, "é world", 2, 2)
		e.SelectAll()
		e.InsertBytes([]byte("x"))
		check(t, e, "x", 1, 1)
	})
}

// ui.md §5.6: an edit in the middle shifts the bytes inside the same
// array, and zeroes the freed tail.
func TestAnEditInTheMiddleMovesTheTextInsideItsArrayAndZeroesTheTail(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "abcdef")
		start := &e.b[:1][0]
		e.Select(1, 4)
		e.Backspace()
		check(t, e, "aef", 1, 1)
		if &e.b[:1][0] != start {
			t.Fatal("the edit made a new array")
		}
		full := e.b[:cap(e.b)]
		if !bytes.Equal(full[3:6], []byte{0, 0, 0}) {
			t.Errorf("the freed tail holds %q", full[3:6])
		}
	})
}

func TestARefusedInsertChangesNothing(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "abc")
		e.Select(1, 2)
		for _, s := range []string{"", "\xff", "\r", "\x1b", strings.Repeat("x", cap(e.b))} {
			if e.Insert(s) {
				t.Errorf("%q taken", s)
			}
			check(t, e, "abc", 1, 2)
		}
	})
}

// The bound counts the text that the insert replaces: a full field takes
// a text in the place of its selection.
func TestTheBoundCountsWhatTheSelectionGivesBack(t *testing.T) {
	e := entryOf(t, false, strings.Repeat("x", MaxFieldText))
	if e.Insert("y") {
		t.Fatal("a full field took a character")
	}
	e.Select(0, 2)
	if !e.Insert("yy") || e.Len() != MaxFieldText {
		t.Fatalf("a full field's selection took no text of its size: %d", e.Len())
	}
}

func TestBackspaceAndDeleteTakeTheCharacterOnTheirSide(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "a語c")
		e.Move(Left, false)
		e.Backspace()
		check(t, e, "ac", 1, 1)
		e.Delete()
		check(t, e, "a", 1, 1)
		e.Delete()
		check(t, e, "a", 1, 1)
		e.Move(Start, false)
		e.Backspace()
		check(t, e, "a", 0, 0)
	})
}

func TestBackspaceAndDeleteTakeTheSelection(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "abcd")
		e.Select(3, 1)
		e.Delete()
		check(t, e, "ad", 1, 1)
		e.Select(0, 2)
		e.Backspace()
		check(t, e, "", 0, 0)
	})
}

// B34: a combining mark sticks to the letter before it. The caret never
// stops between them, and Backspace takes the two together.
func TestACombiningMarkSticksToItsLetter(t *testing.T) {
	const eAcute = "e\u0301" // e and COMBINING ACUTE ACCENT, 3 bytes
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "a"+eAcute+"b")
		e.Move(Left, false)
		check(t, e, "a"+eAcute+"b", 4, 4)
		e.Move(Left, false)
		check(t, e, "a"+eAcute+"b", 1, 1)
		e.Move(Right, false)
		check(t, e, "a"+eAcute+"b", 4, 4)
		e.Backspace()
		check(t, e, "ab", 1, 1)
		e.SetCaret(1, false)
		e.Insert(eAcute)
		e.SetCaret(2, false)
		if e.Caret() != 1 {
			t.Errorf("a click between e and its accent put the caret at %d, want 1", e.Caret())
		}
		e.SetCaret(4, false)
		e.Delete()
		check(t, e, "a"+eAcute, 4, 4)
	})
}

// B34: the code points that ZWJs join are one character.
func TestAZWJSequenceIsOneCharacter(t *testing.T) {
	const family = "👨\u200d👩\u200d👧" // 18 bytes
	e := entryOf(t, false, "x"+family+"y")
	e.Move(End, false)
	e.Move(Left, false)
	e.Move(Left, false)
	check(t, e, "x"+family+"y", 1, 1)
	e.Move(Right, false)
	check(t, e, "x"+family+"y", 19, 19)
	e.Backspace()
	check(t, e, "xy", 1, 1)
	// A ZWJ typed at the end joins the character after it: the caret
	// goes past that one too.
	e.Insert("👨\u200d")
	check(t, e, "x👨\u200dy", 9, 9)
}

// Nothing sticks to an LF: a mark after a line's end is a character of
// its own, and the caret can be on either side of the LF.
func TestNothingSticksToALineEnd(t *testing.T) {
	e := entryOf(t, true, "a\n\u0301")
	e.Move(Left, false)
	check(t, e, "a\n\u0301", 2, 2)
	// Taking the LF out joins the mark to the a: the caret goes to the
	// start of the character that it is in.
	e.Backspace()
	check(t, e, "a\u0301", 0, 0)
}

func TestShiftWithAMoveSelects(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "abc")
		e.Move(Left, true)
		e.Move(Left, true)
		check(t, e, "abc", 3, 1)
		if string(e.Selected()) != "bc" {
			t.Errorf("selected %q", e.Selected())
		}
		e.Move(Right, true)
		check(t, e, "abc", 3, 2)
		// A move with no Shift takes the selection away: Left to its
		// start, Right to its end.
		e.Move(Left, true)
		e.Move(Left, false)
		check(t, e, "abc", 1, 1)
		e.Select(0, 2)
		e.Move(Right, false)
		check(t, e, "abc", 2, 2)
		e.Move(Start, true)
		check(t, e, "abc", 2, 0)
		e.Move(End, false)
		check(t, e, "abc", 3, 3)
	})
}

func TestTheWordMovesGoToTheEndsOfWords(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		const s = "one, twó  three"
		e := entryOf(t, long, s)
		e.Move(WordLeft, false)
		check(t, e, s, 11, 11)
		e.Move(WordLeft, false)
		check(t, e, s, 5, 5)
		e.Move(WordLeft, false)
		check(t, e, s, 0, 0)
		e.Move(WordLeft, false)
		check(t, e, s, 0, 0)
		e.Move(WordRight, false)
		check(t, e, s, 3, 3)
		e.Move(WordRight, false)
		check(t, e, s, 9, 9)
		e.Move(WordRight, true)
		check(t, e, s, 9, 16)
	})
}

func TestTheWordDeletesTakeAWord(t *testing.T) {
	both(t, func(t *testing.T, long bool) {
		e := entryOf(t, long, "one two three")
		e.SetCaret(7, false)
		e.DeleteWordBack()
		check(t, e, "one  three", 4, 4)
		e.DeleteWordForward()
		check(t, e, "one ", 4, 4)
		e.Select(0, 2)
		e.DeleteWordBack()
		check(t, e, "e ", 0, 0)
	})
}

func TestTheLineMovesStopAtLineEnds(t *testing.T) {
	e := entryOf(t, true, "ab\ncd\nef")
	e.SetCaret(4, false)
	e.Move(LineStart, false)
	check(t, e, "ab\ncd\nef", 3, 3)
	e.Move(LineEnd, true)
	check(t, e, "ab\ncd\nef", 3, 5)
	// In a field of one line the line is the whole text.
	o := entryOf(t, false, "abc")
	o.SetCaret(1, false)
	o.Move(LineStart, false)
	o.Move(LineEnd, true)
	check(t, o, "abc", 0, 3)
}

func TestSelectWordSelectsTheWordAtAPoint(t *testing.T) {
	const s = "say héllo,  world"
	for _, c := range []struct {
		at         int
		start, end int
	}{
		{0, 0, 3}, {6, 4, 10}, {10, 10, 11}, {12, 11, 13}, {len(s), 13, len(s)}, {3, 3, 4},
	} {
		e := entryOf(t, false, s)
		e.SelectWord(c.at)
		if a, b := e.Selection(); a != c.start || b != c.end {
			t.Errorf("SelectWord(%d) selected %d to %d (%q), want %d to %d", c.at, a, b, e.Selected(), c.start, c.end)
		}
	}
	e := entryOf(t, true, "ab\n\ncd")
	e.SelectWord(3)
	if a, b := e.Selection(); a != 3 || b != 4 {
		t.Errorf("a double click on an empty line selected %d to %d", a, b)
	}
}

func TestSetCaretHoldsTheCaretToTheText(t *testing.T) {
	e := entryOf(t, false, "a語")
	for at, want := range map[int]int{-5: 0, 0: 0, 2: 1, 3: 1, 4: 4, 99: 4} {
		e.SetCaret(at, false)
		if e.Caret() != want || e.Anchor() != want {
			t.Errorf("SetCaret(%d) put the caret at %d, want %d", at, e.Caret(), want)
		}
	}
	e.SetCaret(0, false)
	e.SetCaret(4, true)
	check(t, e, "a語", 0, 4)
}

func TestWipeTakesTheCaretToTheStart(t *testing.T) {
	e := entryOf(t, false, "abc")
	e.Select(1, 2)
	e.Wipe()
	check(t, e, "", 0, 0)
}

// boundaries is where the caret may be in s, found apart from Entry by
// splitting s into characters with B34's rule: a combining mark, a ZWJ
// and the code point after a ZWJ stick to the code point before them,
// unless that is an LF or a TAB. It is the fuzz target's reference.
func boundaries(s string) map[int]bool {
	at := map[int]bool{0: true, len(s): true}
	var prev rune = -1
	for i, r := range s {
		sticks := prev != -1 && prev != '\n' && prev != '\t' &&
			(prev == '\u200d' || r == '\u200d' || unicode.Is(unicode.M, r))
		if !sticks {
			at[i] = true
		}
		prev = r
	}
	return at
}

// prevIn and nextIn are the boundaries of at before and after i.
func prevIn(at map[int]bool, i int) int {
	for i--; i > 0 && !at[i]; i-- {
	}
	return max(i, 0)
}

func nextIn(at map[int]bool, i, n int) int {
	for i++; i < n && !at[i]; i++ {
	}
	return min(i, n)
}

// FuzzEntryOps holds an Entry, of one line and of a longText field,
// through any sequence of edits, moves and selections, to these
// invariants: its array never changes (the same first byte, the same
// capacity) and the bytes after the text are all zero (ui.md §5.6); the
// text is valid UTF-8 within its bound; the caret and the anchor are in
// the text, on a boundary of a character as boundaries finds them; an
// insert, a Backspace and a Delete agree with a model of the text; and
// a refused input changes nothing.
func FuzzEntryOps(f *testing.F) {
	f.Add([]byte("\x00pw\x00\x02i\x00\x00\xc3\xa9\x00\x0b"))
	f.Add([]byte("\x00\xff\x00\x02"))
	f.Add([]byte("\x00a\xcc\x81b\x00\x04\x00\x02\x04\x01\x03"))
	f.Add([]byte("\x00a\nb\tc\x00\x04\x04\x02\x05\x01\x00\x09"))
	f.Add([]byte("\x00\xf0\x9f\x91\xa8\xe2\x80\x8d\xf0\x9f\x91\xa9 x\x00\x08\x00\x03\x0a\x07\x0c"))
	f.Add([]byte("\x00one two\x00\x09\x04\x02\x0a\x06\x00\x01\x00\x05\x0c"))
	// A paste (op 1) of MaxLongText bytes, and one of a byte more.
	f.Add(append(append([]byte{1}, bytes.Repeat([]byte("x"), MaxLongText)...), 0))
	f.Add(append(append([]byte{1}, bytes.Repeat([]byte("x"), MaxLongText+1)...), 0))
	f.Fuzz(func(t *testing.T, ops []byte) {
		entryOps(t, New(), MaxFieldText, ops)
		entryOps(t, NewLong(), MaxLongText, ops)
	})
}

// entryOps runs ops on e, a new field whose bound is max.
func entryOps(t *testing.T, e *Entry, max int, ops []byte) {
	start := &e.b[:1][0]
	arg := func() int {
		if len(ops) < 2 {
			ops = nil
			return 0
		}
		v := int(binary.LittleEndian.Uint16(ops)) - 64
		ops = ops[2:]
		return v
	}
	for len(ops) > 0 {
		op := ops[0]
		ops = ops[1:]
		before := string(e.b)
		caret, anchor := e.caret, e.anchor
		at := boundaries(before)
		s0, s1 := min(caret, anchor), maxInt(caret, anchor)
		want := ""
		switch op % 13 {
		case 0, 1:
			// Insert the text up to the next 0 byte, as typed (0) or as
			// a paste (1).
			i := bytes.IndexByte(ops, 0)
			if i < 0 {
				i = len(ops)
			}
			s := string(ops[:i])
			ops = ops[minInt(i+1, len(ops)):]
			ok := s != "" && utf8.ValidString(s) && len(before)-(s1-s0)+len(s) <= max &&
				!strings.ContainsFunc(s, func(r rune) bool {
					if e.Long() && (r == '\n' || r == '\t') {
						return false
					}
					return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)
				})
			var got bool
			if op%13 == 0 {
				got = e.Insert(s)
			} else {
				got = e.InsertBytes([]byte(s))
			}
			if got != ok {
				t.Fatalf("Insert(%q) = %v, want %v", s, got, ok)
			}
			if !got {
				if string(e.b) != before || e.caret != caret || e.anchor != anchor {
					t.Fatal("a refused insert changed the field")
				}
				want = before
				break
			}
			want = before[:s0] + s + before[s1:]
			if e.caret < s0+len(s) {
				t.Fatalf("the caret %d is before the insert's end %d", e.caret, s0+len(s))
			}
		case 2:
			e.Backspace()
			switch {
			case s0 != s1:
				want = before[:s0] + before[s1:]
			case caret > 0:
				want = before[:prevIn(at, caret)] + before[caret:]
			default:
				want = before
			}
		case 3:
			e.Delete()
			switch {
			case s0 != s1:
				want = before[:s0] + before[s1:]
			case caret < len(before):
				want = before[:caret] + before[nextIn(at, caret, len(before)):]
			default:
				want = before
			}
		case 4:
			p := 0
			if len(ops) > 0 {
				p, ops = int(ops[0]), ops[1:]
			}
			m, extend := Move(p%8), p&8 != 0
			e.Move(m, extend)
			want = before
			if !extend && s0 == s1 {
				switch m {
				case Left:
					if e.caret != prevIn(at, caret) {
						t.Fatalf("Left went from %d to %d in %q", caret, e.caret, before)
					}
				case Right:
					if e.caret != nextIn(at, caret, len(before)) {
						t.Fatalf("Right went from %d to %d in %q", caret, e.caret, before)
					}
				}
			}
			if extend && e.anchor != anchor {
				t.Fatal("a move with Shift moved the anchor")
			}
		case 5:
			e.SetCaret(arg(), op&0x80 != 0)
			want = before
		case 6:
			e.Select(arg(), arg())
			want = before
		case 7:
			e.SelectAll()
			want = before
		case 8:
			e.SelectWord(arg())
			want = before
		case 9, 10:
			if op%13 == 9 {
				e.DeleteWordBack()
			} else {
				e.DeleteWordForward()
			}
			want = string(e.b)
			if s0 != s1 {
				if want != before[:s0]+before[s1:] {
					t.Fatalf("a word delete of a selection left %q of %q", want, before)
				}
				break
			}
			// What went is one run of the text, on the caret's side.
			cut := len(before) - len(want)
			if op%13 == 9 && want != before[:caret-cut]+before[caret:] ||
				op%13 == 10 && want != before[:caret]+before[caret+cut:] {
				t.Fatalf("a word delete left %q of %q", want, before)
			}
		case 11:
			e.Wipe()
		case 12:
			e.DeleteSelection()
			want = before[:s0] + before[s1:]
		}
		if string(e.b) != want {
			t.Fatalf("op %d: the field holds %q, want %q", op%13, e.b, want)
		}
		if !utf8.Valid(e.b) || e.Len() > max {
			t.Fatalf("the value %q is not valid UTF-8 within %d bytes", e.b, max)
		}
		if cap(e.b) != max || &e.b[:1][0] != start {
			t.Fatal("the array changed")
		}
		if rest := e.b[len(e.b):cap(e.b)]; !bytes.Equal(rest, make([]byte, len(rest))) {
			t.Fatal("bytes past the value are not zero")
		}
		now := boundaries(string(e.b))
		if e.caret < 0 || e.caret > len(e.b) || e.anchor < 0 || e.anchor > len(e.b) || !now[e.caret] || !now[e.anchor] {
			t.Fatalf("the caret %d or the anchor %d is off a boundary of %q", e.caret, e.anchor, e.b)
		}
		if e.Runes() != utf8.RuneCount(e.b) {
			t.Fatal("Runes miscounts")
		}
	}
}

func minInt(a, b int) int { return min(a, b) }
func maxInt(a, b int) int { return max(a, b) }
