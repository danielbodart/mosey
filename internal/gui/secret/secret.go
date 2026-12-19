package secret

import (
	"strings"
	"unicode/utf8"
)

// MaxSecret bounds the value: a2ui.MaxSecret, the bound of a SecretField's
// value in an action event (ui.md §15). A test keeps the two equal; this
// package does not import a2ui, so that it stays a leaf.
const MaxSecret = 1024

// Dot is what the field shows for each character (ui.md §5.6 rule 4).
const Dot = "•"

// Entry is the value of one field. The zero Entry is not ready: use New.
type Entry struct {
	b     []byte
	shown bool
}

// New is an empty field.
func New() *Entry { return &Entry{b: make([]byte, 0, MaxSecret)} }

// Insert adds s at the end, as typed or pasted, and says whether it did.
// It refuses all of s when s is not valid UTF-8, holds a control
// character, or would take the value past MaxSecret: a passphrase is one
// line of text, as on a terminal [D: Claude, 2026-12-19].
func (e *Entry) Insert(s string) bool { return insert(e, s) }

// InsertBytes is Insert of a paste, which comes as bytes: no Go string
// of it is made. The caller zeroes b.
func (e *Entry) InsertBytes(b []byte) bool { return insert(e, b) }

func insert[T string | []byte](e *Entry, s T) bool {
	if len(s) == 0 || len(e.b)+len(s) > MaxSecret {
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
	// The capacity is MaxSecret, so append never grows the array.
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

// Runes is the number of characters: the dots that the field shows.
func (e *Entry) Runes() int { return utf8.RuneCount(e.b) }

// Len is the number of bytes of the value.
func (e *Entry) Len() int { return len(e.b) }

// Reveal shows the value, or hides it again (ui.md §5.6 rule 4: a local
// toggle that shows the value is allowed).
func (e *Entry) Reveal(on bool) { e.shown = on }

// Shown says whether the value shows.
func (e *Entry) Shown() bool { return e.shown }

// Visible is what the field draws: a dot for each character, or the value
// itself while it shows. The value as a string is a copy that nobody can
// zero; only Reveal makes it (threat-model.md §4.17).
func (e *Entry) Visible() string {
	if e.shown {
		return string(e.b)
	}
	return strings.Repeat(Dot, e.Runes())
}

// Take gives the value and leaves the field empty and hidden. The caller
// owns the bytes and zeroes them; the field has a new buffer, so no part
// of it holds the value.
func (e *Entry) Take() []byte {
	v := e.b
	e.b, e.shown = make([]byte, 0, MaxSecret), false
	return v
}

// Wipe zeroes the value, and leaves the field empty and hidden.
func (e *Entry) Wipe() {
	clear(e.b[:cap(e.b)])
	e.b, e.shown = e.b[:0], false
}
