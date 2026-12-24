package client

import (
	"unicode"
	"unicode/utf8"
)

// promptLineMax is the most bytes the line editor keeps: MaxSecret, and
// room for one more character. A character is refused only when the line
// already has more than MaxSecret bytes, so readLine still sees a line
// over the bound and gives errTooLong [derived: a UTF-8 character is at
// most utf8.UTFMax bytes].
const promptLineMax = MaxSecret + utf8.UTFMax

// lineEditor is the line editing that a cooked Unix terminal does for a
// prompt, for the Windows console, where the prompt reads key records
// and does its own editing (prompt_windows.go). It knows few keys, as a
// password prompt needs few:
//
//   - CR or LF ends the line.
//   - Backspace (BS or DEL) removes the last character.
//   - Ctrl-U removes the whole line.
//   - Every other control character is ignored, and so are escape
//     sequences' bytes after the ESC, which are text (the prompt turns
//     VT input off, so keys such as the arrows come as no character).
//   - A character that does not fit in max bytes is dropped.
//
// It takes valid UTF-8, which winconsole.Decoder gives.
type lineEditor struct {
	line []byte
	max  int
}

// newLineEditor makes the line's buffer at its full size at once, so an
// append never moves the line and leaves a copy that reset cannot zero.
func newLineEditor(max int) *lineEditor {
	return &lineEditor{line: make([]byte, 0, max), max: max}
}

// feed edits the line with in, up to the end of a line. It appends to
// echo what a terminal with echo on would show, and says how many bytes
// of in it took and whether the line ended. The ending CR or LF is taken
// but is not in the line.
func (e *lineEditor) feed(in []byte, echo []byte) (out []byte, n int, done bool) {
	for n < len(in) {
		r, size := utf8.DecodeRune(in[n:])
		n += size
		switch {
		case r == '\r' || r == '\n':
			return append(echo, "\r\n"...), n, true
		case r == '\b' || r == 0x7f:
			if len(e.line) > 0 {
				_, last := utf8.DecodeLastRune(e.line)
				clear(e.line[len(e.line)-last:])
				e.line = e.line[:len(e.line)-last]
				echo = append(echo, "\b \b"...)
			}
		case r == 0x15: // Ctrl-U
			for range utf8.RuneCount(e.line) {
				echo = append(echo, "\b \b"...)
			}
			e.reset()
		case unicode.IsControl(r):
		case len(e.line)+size <= e.max:
			e.line = append(e.line, in[n-size:n]...)
			echo = append(echo, in[n-size:n]...)
		}
	}
	return echo, n, false
}

// reset zeroes the line and empties it.
func (e *lineEditor) reset() {
	clear(e.line[:cap(e.line)])
	e.line = e.line[:0]
}
