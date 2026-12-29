package screen

import "encoding/binary"

// Wrap is how a row ends (docs/spec/screen.md §2.1, WRAP in §5.6). The
// zero value is a hard end: the line ended there, or nothing is known. A
// screen reader reads a soft-wrapped row and the next as one line, as VTE
// gives them [D: Dan, 2026-12-28]. So does moseygui's copy, and the
// terminal client's renderer lets the local terminal wrap the row itself,
// so that its copy does too [D: Dan, 2026-12-29].
type Wrap uint8

const (
	// WrapSoft says the row carries on in the next one: the emulator's
	// autowrap moved the text there, not a line feed from the program.
	// The newest history line's next row is the screen's first.
	WrapSoft Wrap = 1 << iota
	// WrapPadded says the row wrapped a column early, because a wide
	// character did not fit in its last column: that last cell is
	// padding, not text. Only a soft-wrapped row is padded.
	WrapPadded
)

// valid is a value the format can carry: padded only with soft.
func (w Wrap) valid() bool {
	return w <= WrapSoft|WrapPadded && (w&WrapPadded == 0 || w&WrapSoft != 0)
}

// wrapAt is ws[i], or a hard end past the end of ws: a slice of wraps
// leaves out the hard ends after its last soft wrap.
func wrapAt(ws []Wrap, i int) Wrap {
	if i < 0 || i >= len(ws) {
		return 0
	}
	return ws[i]
}

// usedWraps is ws without the hard ends at its end.
func usedWraps(ws []Wrap) []Wrap {
	n := len(ws)
	for n > 0 && ws[n-1] == 0 {
		n--
	}
	return ws[:n]
}

// sameWraps compares two slices of wraps, each read as hard ends past its
// end.
func sameWraps(a, b []Wrap) bool {
	a, b = usedWraps(a), usedWraps(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// validWraps checks each wrap's value, and that there are no more than n.
func validWraps(ws []Wrap, n int) bool {
	if len(usedWraps(ws)) > n {
		return false
	}
	for _, w := range ws {
		if !w.valid() {
			return false
		}
	}
	return true
}

// Wrap is how row y ends.
func (g *Grid) Wrap(y int) Wrap { return wrapAt(g.Wraps, y) }

// appendWraps is one of WRAP's fields for ws (§5.6): a varint count of
// the soft-wrapped rows, then a varint for each, first row first: the
// rows skipped since the one before (or since row 0), times two, plus 1
// when the row is padded. A shell's screen has few wrapped rows, so a
// list costs a byte or two where a bitmap of 40 rows would cost ten.
func appendWraps(b []byte, ws []Wrap) []byte {
	n := 0
	for _, w := range ws {
		if w != 0 {
			n++
		}
	}
	b = binary.AppendUvarint(b, uint64(n))
	next := 0
	for y, w := range ws {
		if w == 0 {
			continue
		}
		v := uint64(y-next) << 1
		if w&WrapPadded != 0 {
			v |= 1
		}
		b = binary.AppendUvarint(b, v)
		next = y + 1
	}
	return b
}
