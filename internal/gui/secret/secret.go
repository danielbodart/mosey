package secret

import (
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

// Entry is the text of one field. The zero Entry is not ready: use New
// or NewLong.
type Entry struct {
	b []byte
	// long marks the text of a longText field (NewLong).
	long bool
}

// New is an empty field of one line.
func New() *Entry { return &Entry{b: make([]byte, 0, MaxFieldText)} }

// NewLong is an empty longText field (ui.md §7): up to MaxLongText
// bytes, and LF and TAB are text in it, as a data model's string may
// hold them (ui.md §4.2).
func NewLong() *Entry { return &Entry{b: make([]byte, 0, MaxLongText), long: true} }

// Long says whether e is the text of a longText field (NewLong).
func (e *Entry) Long() bool { return e.long }

// Insert adds s at the end, as typed or pasted, and says whether it did.
// It refuses all of s when s is not valid UTF-8, holds a control
// character, or would take the text past the field's bound: a field of
// one line takes MaxFieldText bytes and no control character, as a
// passphrase on a terminal is [D: Claude, 2026-12-19]; a longText field
// takes MaxLongText bytes, and LF and TAB.
func (e *Entry) Insert(s string) bool { return insert(e, s) }

// InsertBytes is Insert of a paste, which comes as bytes: no Go string
// of it is made. The caller zeroes b.
func (e *Entry) InsertBytes(b []byte) bool { return insert(e, b) }

func insert[T string | []byte](e *Entry, s T) bool {
	if len(s) == 0 || len(e.b)+len(s) > cap(e.b) {
		return false
	}
	for i := 0; i < len(s); {
		var r rune
		var n int
		switch v := any(s).(type) {
		case string:
			r, n = utf8.DecodeRuneInString(v[i:])
		case []byte:
			r, n = utf8.DecodeRune(v[i:])
		}
		if r == utf8.RuneError && n <= 1 || control(r) && !(e.long && (r == '\n' || r == '\t')) {
			return false
		}
		i += n
	}
	// The capacity is the bound, so append never grows the array.
	e.b = append(e.b, s...)
	return true
}

// control says whether r is a C0 or C1 control character, or DEL.
func control(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }

// Backspace removes the last character, and zeroes its bytes.
func (e *Entry) Backspace() {
	if len(e.b) == 0 {
		return
	}
	_, n := utf8.DecodeLastRune(e.b)
	clear(e.b[len(e.b)-n:])
	e.b = e.b[:len(e.b)-n]
}

// Runes is the number of characters: the dots that an obscured field
// shows.
func (e *Entry) Runes() int { return utf8.RuneCount(e.b) }

// Len is the number of bytes of the text.
func (e *Entry) Len() int { return len(e.b) }

// Bytes is the text. It shares the field's array: the caller keeps it no
// longer than until the next edit, and does not change it.
func (e *Entry) Bytes() []byte { return e.b }

// Wipe zeroes the text, and leaves the field empty.
func (e *Entry) Wipe() {
	clear(e.b[:cap(e.b)])
	e.b = e.b[:0]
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
