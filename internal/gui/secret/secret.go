package secret

import (
	"unicode/utf8"
)

// MaxFieldText bounds the text: a2ui.MaxFieldText (ui.md §15). A test
// keeps the two equal; this package does not import a2ui, so that it
// stays a leaf.
const MaxFieldText = 1024

// Dot is what an obscured field shows for each character (ui.md §5.6).
const Dot = "•"

// Entry is the text of one field. The zero Entry is not ready: use New.
type Entry struct {
	b []byte
}

// New is an empty field.
func New() *Entry { return &Entry{b: make([]byte, 0, MaxFieldText)} }

// Insert adds s at the end, as typed or pasted, and says whether it did.
// It refuses all of s when s is not valid UTF-8, holds a control
// character, or would take the text past MaxFieldText: the field is one
// line of text, as a passphrase on a terminal is [D: Claude, 2026-12-19].
func (e *Entry) Insert(s string) bool { return insert(e, s) }

// InsertBytes is Insert of a paste, which comes as bytes: no Go string
// of it is made. The caller zeroes b.
func (e *Entry) InsertBytes(b []byte) bool { return insert(e, b) }

func insert[T string | []byte](e *Entry, s T) bool {
	if len(s) == 0 || len(e.b)+len(s) > MaxFieldText {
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
		if r == utf8.RuneError && n <= 1 || control(r) {
			return false
		}
		i += n
	}
	// The capacity is MaxFieldText, so append never grows the array.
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
