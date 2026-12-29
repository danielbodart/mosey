package secret

import (
	"unicode"
	"unicode/utf8"
)

// MaxFieldText bounds the text: a2ui.MaxFieldText (ui.md §15). A test
// keeps the two equal; this package does not import a2ui, so that it
// stays a leaf.
const MaxFieldText = 1024

// MaxLongText bounds the text of a longText field: tlv.MaxLongText
// (ui.md §7, §15). A test keeps the two equal.
const MaxLongText = 8192

// Dot is what an obscured field shows for each character (ui.md §5.6).
const Dot = "•"

// Entry is the text of one field, with its caret and its selection
// (B34 of docs/plans/base-catalog-and-themes.md). The zero Entry is not
// ready: use New or NewLong.
//
// The caret and the anchor are byte offsets into the text, always on
// the boundary of a character (Boundary). The selection is the text
// between them; it is empty when they are equal. Every edit leaves the
// two equal, after the text that it put in or at the place of the text
// that it took out.
type Entry struct {
	b []byte
	// long marks the text of a longText field (NewLong).
	long bool
	// caret is where the next edit goes; anchor is the other end of the
	// selection.
	caret, anchor int
}

// New is an empty field of one line.
func New() *Entry { return &Entry{b: make([]byte, 0, MaxFieldText)} }

// NewLong is an empty longText field (ui.md §7): up to MaxLongText
// bytes, and LF and TAB are text in it, as a data model's string may
// hold them (ui.md §4.2).
func NewLong() *Entry { return &Entry{b: make([]byte, 0, MaxLongText), long: true} }

// Long says whether e is the text of a longText field (NewLong).
func (e *Entry) Long() bool { return e.long }

// Insert puts s at the caret, as typed or pasted, in the place of the
// selection, and says whether it did. The caret goes after s. It
// refuses all of s, and changes nothing, when s is empty, is not valid
// UTF-8, holds a control character, or would take the text past the
// field's bound: a field of one line takes MaxFieldText bytes and no
// control character, as a passphrase on a terminal is [D: Claude,
// 2026-12-19]; a longText field takes MaxLongText bytes, and LF and TAB.
func (e *Entry) Insert(s string) bool { return insert(e, s) }

// InsertBytes is Insert of a paste, which comes as bytes: no Go string
// of it is made. The caller zeroes b.
func (e *Entry) InsertBytes(b []byte) bool { return insert(e, b) }

func insert[T string | []byte](e *Entry, s T) bool {
	start, end := e.Selection()
	n := len(e.b) - (end - start) + len(s)
	if len(s) == 0 || n > cap(e.b) {
		return false
	}
	for i := 0; i < len(s); {
		var r rune
		var size int
		switch v := any(s).(type) {
		case string:
			r, size = utf8.DecodeRuneInString(v[i:])
		case []byte:
			r, size = utf8.DecodeRune(v[i:])
		}
		if r == utf8.RuneError && size <= 1 || control(r) && !(e.long && (r == '\n' || r == '\t')) {
			return false
		}
		i += size
	}
	// The whole array: the text moves inside it, and never into a new
	// one (ui.md §5.6).
	full := e.b[:cap(e.b)]
	old := len(e.b)
	copy(full[start+len(s):], full[end:old])
	copy(full[start:], s)
	if n < old {
		clear(full[n:old])
	}
	e.b = full[:n]
	// A ZWJ at the end of s joins the character after it to s, so the
	// caret goes past that one too (Boundary).
	at := start + len(s)
	for !e.Boundary(at) {
		_, size := utf8.DecodeRune(e.b[at:])
		at += size
	}
	e.caret, e.anchor = at, at
	return true
}

// control says whether r is a C0 or C1 control character, or DEL.
func control(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }

// remove takes the bytes from start to end out of the text, moves the
// rest down, zeroes the freed bytes, and puts the caret at start.
func (e *Entry) remove(start, end int) {
	old := len(e.b)
	copy(e.b[start:], e.b[end:old])
	n := old - (end - start)
	clear(e.b[n:old])
	e.b = e.b[:n]
	// The removal can join the character at start to the one before it,
	// as when it takes out the LF between a letter and a mark.
	e.caret = e.snap(start)
	e.anchor = e.caret
}

// DeleteSelection removes the selection, and says whether there was
// one.
func (e *Entry) DeleteSelection() bool {
	start, end := e.Selection()
	if start == end {
		return false
	}
	e.remove(start, end)
	return true
}

// Backspace removes the selection, or else the character before the
// caret, and zeroes its bytes.
func (e *Entry) Backspace() {
	if !e.DeleteSelection() && e.caret > 0 {
		e.remove(e.prev(e.caret), e.caret)
	}
}

// Delete removes the selection, or else the character after the caret,
// and zeroes its bytes.
func (e *Entry) Delete() {
	if !e.DeleteSelection() && e.caret < len(e.b) {
		e.remove(e.caret, e.next(e.caret))
	}
}

// DeleteWordBack removes the selection, or else the text from the start
// of the word before the caret to the caret (Ctrl+Backspace).
func (e *Entry) DeleteWordBack() {
	if !e.DeleteSelection() {
		e.remove(e.wordLeft(e.caret), e.caret)
	}
}

// DeleteWordForward removes the selection, or else the text from the
// caret to the end of the word after it (Ctrl+Delete).
func (e *Entry) DeleteWordForward() {
	if !e.DeleteSelection() {
		e.remove(e.caret, e.wordRight(e.caret))
	}
}

// Runes is the number of characters: the dots that an obscured field
// shows.
func (e *Entry) Runes() int { return utf8.RuneCount(e.b) }

// Len is the number of bytes of the text.
func (e *Entry) Len() int { return len(e.b) }

// Bytes is the text. It shares the field's array: the caller keeps it no
// longer than until the next edit, and does not change it.
func (e *Entry) Bytes() []byte { return e.b }

// Caret is the caret's byte offset into the text.
func (e *Entry) Caret() int { return e.caret }

// Anchor is the byte offset of the selection's other end: the caret's,
// when nothing is selected.
func (e *Entry) Anchor() int { return e.anchor }

// Selection is the selection's start and end, as byte offsets, start
// first. They are equal when nothing is selected.
func (e *Entry) Selection() (start, end int) {
	return min(e.caret, e.anchor), max(e.caret, e.anchor)
}

// Selected is the selected text. It shares the field's array, as Bytes
// does. The caller gives it to no clipboard for an obscured field
// (ui.md §5.6).
func (e *Entry) Selected() []byte {
	start, end := e.Selection()
	return e.b[start:end]
}

// Wipe zeroes the text, and leaves the field empty.
func (e *Entry) Wipe() {
	clear(e.b[:cap(e.b)])
	e.b = e.b[:0]
	e.caret, e.anchor = 0, 0
}

// Move is a move of the caret by the keys.
type Move int

const (
	// Left and Right go one character (Boundary). With a selection and
	// no extend, they go to its start or its end, as a desktop's text
	// field does.
	Left Move = iota
	Right
	// WordLeft goes to the start of the word before the caret, and
	// WordRight to the end of the word after it (Ctrl+Left, Ctrl+Right).
	WordLeft
	WordRight
	// LineStart and LineEnd go to the start and the end of the caret's
	// line: its text between two LFs. A field of one line has one line.
	// The renderer moves by the lines as it draws them, which wrap
	// (SetCaret); these are for a text with no such lines.
	LineStart
	LineEnd
	// Start and End go to the start and the end of the text.
	Start
	End
)

// Move moves the caret by m. With extend, the anchor stays, so the
// selection grows or shrinks (Shift); else the selection goes.
func (e *Entry) Move(m Move, extend bool) {
	start, end := e.Selection()
	at := e.caret
	switch m {
	case Left:
		if start != end && !extend {
			at = start
		} else {
			at = e.prev(at)
		}
	case Right:
		if start != end && !extend {
			at = end
		} else {
			at = e.next(at)
		}
	case WordLeft:
		at = e.wordLeft(at)
	case WordRight:
		at = e.wordRight(at)
	case LineStart:
		for at > 0 && e.b[at-1] != '\n' {
			at--
		}
	case LineEnd:
		for at < len(e.b) && e.b[at] != '\n' {
			at++
		}
	case Start:
		at = 0
	case End:
		at = len(e.b)
	}
	e.SetCaret(at, extend)
}

// SetCaret puts the caret at the byte offset at, or at the start of the
// character that holds it, held to the text: a click, or a move by the
// lines as the renderer draws them. With extend, the anchor stays (a
// drag, or Shift); else it comes to the caret.
func (e *Entry) SetCaret(at int, extend bool) {
	e.caret = e.snap(at)
	if !extend {
		e.anchor = e.caret
	}
}

// Select selects the text from anchor to caret, byte offsets that are
// held to the text and to the starts of characters, as SetCaret holds
// them.
func (e *Entry) Select(anchor, caret int) {
	e.anchor = e.snap(anchor)
	e.caret = e.snap(caret)
}

// SelectAll selects the whole text, with the caret at its end (Ctrl+A).
func (e *Entry) SelectAll() { e.anchor, e.caret = 0, len(e.b) }

// SelectWord selects the word that holds the byte offset at: a run of
// word characters (a double click). On a run of spaces it selects the
// run, and on another character only that character.
func (e *Entry) SelectWord(at int) {
	at = e.snap(at)
	if at == len(e.b) && at > 0 {
		at = e.prev(at)
	}
	if at == len(e.b) {
		e.anchor, e.caret = at, at
		return
	}
	k := e.class(at)
	start, end := at, e.next(at)
	if k != classOther {
		for start > 0 && e.class(e.prev(start)) == k {
			start = e.prev(start)
		}
		for end < len(e.b) && e.class(end) == k {
			end = e.next(end)
		}
	}
	e.anchor, e.caret = start, end
}

// The characters of the caret (B34): a character is a code point with
// the code points that stick to it. A code point of the Unicode general
// categories Mn, Me and Mc (a combining mark), and a ZWJ (U+200D) and the
// code point after a ZWJ, stick to the code point before them, so that
// the caret never stops between a letter and its accent, or inside an
// emoji of several code points that ZWJs join [D: Claude, 2026-12-29: a
// simple rule from the unicode package's tables; Unicode's full grapheme
// rules (UAX #29) would need a new dependency]. Nothing sticks to an LF
// or a TAB, which are lines and stops, not letters.

// zwj is ZERO WIDTH JOINER.
const zwj = '\u200d'

// Boundary says whether the byte offset i of the text is the boundary of
// a character, where the caret may be.
func (e *Entry) Boundary(i int) bool { return Boundary(e.b, i) }

// Boundary says whether the byte offset i of b is the boundary of a
// character: 0, len(b), or the start of a code point that does not
// stick to the one before it.
func Boundary(b []byte, i int) bool {
	if i <= 0 || i >= len(b) {
		return i == 0 || i == len(b)
	}
	if !utf8.RuneStart(b[i]) {
		return false
	}
	r, _ := utf8.DecodeRune(b[i:])
	p, _ := utf8.DecodeLastRune(b[:i])
	if p == '\n' || p == '\t' {
		return true
	}
	return !(p == zwj || r == zwj || unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc))
}

// snap is at held to the text, and moved back to the start of the
// character that holds it.
func (e *Entry) snap(at int) int {
	at = min(max(at, 0), len(e.b))
	for !e.Boundary(at) {
		at--
	}
	return at
}

// next is the boundary after the byte offset at, or the end.
func (e *Entry) next(at int) int {
	at = max(at, 0)
	for at < len(e.b) {
		_, n := utf8.DecodeRune(e.b[at:])
		at += n
		if e.Boundary(at) {
			break
		}
	}
	return min(at, len(e.b))
}

// prev is the boundary before the byte offset at, or 0.
func (e *Entry) prev(at int) int {
	at = min(at, len(e.b))
	for at > 0 {
		_, n := utf8.DecodeLastRune(e.b[:at])
		at -= n
		if e.Boundary(at) {
			break
		}
	}
	return max(at, 0)
}

// The classes of characters for the moves by word: a word is a run of
// letters, digits, marks and '_', as a desktop's text field counts one.
const (
	classWord = iota
	classSpace
	classOther
)

// class is the class of the character at the boundary at.
func (e *Entry) class(at int) int {
	r, _ := utf8.DecodeRune(e.b[at:])
	switch {
	case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == '_':
		return classWord
	case r == '\n':
		// A double click on a line's end selects only it.
		return classOther
	case unicode.IsSpace(r):
		return classSpace
	}
	return classOther
}

// wordLeft is the start of the word before the byte offset at: back
// over what is no word, then back over the word. With no word before
// at, it is 0.
func (e *Entry) wordLeft(at int) int {
	for at > 0 && e.class(e.prev(at)) != classWord {
		at = e.prev(at)
	}
	for at > 0 && e.class(e.prev(at)) == classWord {
		at = e.prev(at)
	}
	return at
}

// wordRight is the end of the word after the byte offset at: on over
// what is no word, then on over the word, as GTK's text field moves.
func (e *Entry) wordRight(at int) int {
	for at < len(e.b) && e.class(at) != classWord {
		at = e.next(at)
	}
	for at < len(e.b) && e.class(at) == classWord {
		at = e.next(at)
	}
	return at
}

// LineEnds is b with each CR LF made LF, in place, for a paste into a
// longText field: a textarea takes a Windows program's line ends so
// [HTML §4.10.11, "normalize newlines"]. A lone CR stays, and the field
// refuses it as a control character. b's array keeps the pasted bytes,
// so the caller still zeroes all of it, also past the end of the result.
func LineEnds(b []byte) []byte {
	j := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\r' && i+1 < len(b) && b[i+1] == '\n' {
			continue
		}
		b[j] = b[i]
		j++
	}
	return b[:j]
}
