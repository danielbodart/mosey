package selection

import (
	"encoding/binary"
	"hash/maphash"
	"math"
	"unicode/utf8"
)

// Pos is a cell: a row by its absolute number and a column. A column
// past the end of its row means the end of the row.
type Pos struct {
	Row uint64
	Col int
}

func (p Pos) before(q Pos) bool {
	return p.Row < q.Row || (p.Row == q.Row && p.Col < q.Col)
}

// Unit is what a selection grows by: the click count of the press that
// started it (terminal.md §3).
type Unit uint8

const (
	// Cells is a drag after one click.
	Cells Unit = iota + 1
	// Words is a double-click: whole words, also while it drags.
	Words
	// Lines is a triple-click: whole lines, also while it drags.
	Lines
)

// Span is the cells a selection covers, from Start to End, both in it,
// in reading order.
type Span struct {
	Start, End Pos
}

// Contains says whether the span covers p. It is what the window asks
// for each cell that it draws.
func (s Span) Contains(p Pos) bool {
	return !p.before(s.Start) && !s.End.before(p)
}

// Selection is the text the user selected. Its zero value selects
// nothing.
type Selection struct {
	// IsWord says whether a cell's text is part of a word, for a
	// double-click. Nil is WordChars(DefaultWordChars).
	IsWord func(cluster string) bool

	anchor, extent Pos
	unit           Unit
	// started is set from the press to Clear: a drag extends it.
	started bool
	// active is set when there is something to copy. A single click
	// selects nothing until the pointer moves to another cell, as in
	// other terminals: a click only puts the anchor down.
	active bool

	// seen holds a hash of each row of the span when the selection last
	// showed, for the rows numbered seenFirst on. moved is set when a
	// press or a drag has changed the selection since then (check).
	seen      []uint64
	seenFirst uint64
	seed      maphash.Seed
	moved     bool
}

// Start begins a selection at p, for a press with this click count:
// 1 for cells, 2 for words, 3 or more for lines.
func (s *Selection) Start(p Pos, clicks int) {
	s.anchor, s.extent, s.started = p, p, true
	switch {
	case clicks >= 3:
		s.unit = Lines
	case clicks == 2:
		s.unit = Words
	default:
		s.unit = Cells
	}
	s.active = s.unit != Cells
	s.moved = true
}

// Extend moves the selection's free end to p, as the pointer drags.
func (s *Selection) Extend(p Pos) {
	if !s.started {
		return
	}
	if p != s.anchor {
		s.active = true
	}
	s.extent = p
	s.moved = true
}

// Clear selects nothing.
func (s *Selection) Clear() {
	*s = Selection{IsWord: s.IsWord, seed: s.seed}
}

// Active says whether there is a selection to draw and copy.
func (s *Selection) Active() bool { return s.active }

// Unit is what the selection grows by.
func (s *Selection) Unit() Unit { return s.unit }

// Keep cuts the selection to the rows numbered first up to end, the ones
// the caller still holds. History drops its oldest rows at its cap, and a
// reset may drop all of them. A selection with none of its rows left is
// cleared, so that it never selects other text under the same numbers.
func (s *Selection) Keep(first, end uint64) {
	if !s.started {
		return
	}
	lo, hi := s.ordered()
	if first >= end || hi.Row < first || lo.Row >= end {
		s.Clear()
		return
	}
	s.anchor = clamp(s.anchor, first, end)
	s.extent = clamp(s.extent, first, end)
}

func clamp(p Pos, first, end uint64) Pos {
	switch {
	case p.Row < first:
		return Pos{Row: first}
	case p.Row >= end:
		return Pos{Row: end - 1, Col: math.MaxInt}
	}
	return p
}

func (s *Selection) ordered() (lo, hi Pos) {
	if s.extent.before(s.anchor) {
		return s.extent, s.anchor
	}
	return s.anchor, s.extent
}

// Span is the cells the selection covers in src, grown to whole words or
// lines by its unit. It is false when nothing is selected, or when src
// holds none of the selection's rows.
//
// Span also clears the selection when the text under it has changed
// since the selection last showed (check).
func (s *Selection) Span(src Source) (Span, bool) {
	span, ok := s.span(src)
	if !ok || !s.check(src, span) {
		return Span{}, false
	}
	return span, true
}

// check keeps the selection on the text that the user saw selected.
// Screen rows keep their numbers while the program writes over them, and
// a clear or the alternate screen puts other text under the same
// numbers. The remote program controls that text (gui-and-platforms.md
// §3.8). Without check, a copy could take text that the user did not
// select. Thus, as in VTE and xterm, the selection clears when the text
// under it changes.
//
// After a press or a drag, check takes a hash of each row of the span.
// The window draws the span then, so that is the text the user sees.
// After that, each of these rows must keep its hash, else check clears
// the selection and is false. A cut by Keep only makes the span smaller,
// and check skips the rows that src no longer holds.
func (s *Selection) check(src Source, span Span) bool {
	if s.moved || s.seen == nil {
		if s.seed == (maphash.Seed{}) {
			s.seed = maphash.MakeSeed()
		}
		s.seen, s.seenFirst, s.moved = s.seen[:0], span.Start.Row, false
		for n := span.Start.Row; ; n++ {
			s.seen = append(s.seen, s.hashRow(src.Row(n)))
			if n == span.End.Row {
				return true
			}
		}
	}
	// A change can also make a word or a line span smaller, so that it
	// no longer covers the row that changed. Thus check tests every row
	// that it saw and that src still holds, and the span must be in them.
	first, end := src.Bounds()
	seenEnd := s.seenFirst + uint64(len(s.seen))
	ok := span.Start.Row >= s.seenFirst && span.End.Row < seenEnd
	for i, h := range s.seen {
		n := s.seenFirst + uint64(i)
		if !ok {
			break
		}
		ok = n < first || n >= end || h == s.hashRow(src.Row(n))
	}
	if !ok {
		s.Clear()
	}
	return ok
}

// hashRow is a hash of all that a row shows and copies: the text and
// width of each cell, and whether the row wraps.
func (s *Selection) hashRow(r Row) uint64 {
	var h maphash.Hash
	h.SetSeed(s.seed)
	var n [binary.MaxVarintLen64]byte
	for _, c := range r.Cells {
		// The length goes first, so that two different rows never
		// give the same bytes.
		h.Write(n[:binary.PutUvarint(n[:], uint64(len(c.Text)))])
		h.WriteString(c.Text)
		h.WriteByte(c.Width)
	}
	if r.Wraps {
		h.WriteByte(1)
	}
	return h.Sum64()
}

func (s *Selection) span(src Source) (Span, bool) {
	if !s.active {
		return Span{}, false
	}
	first, end := src.Bounds()
	lo, hi := s.ordered()
	if first >= end || hi.Row < first || lo.Row >= end {
		return Span{}, false
	}
	lo, hi = clamp(lo, first, end), clamp(hi, first, end)
	t := text{src: src, first: first, end: end}
	switch s.unit {
	case Words:
		isWord := s.IsWord
		if isWord == nil {
			isWord = defaultWord
		}
		lo, hi = t.wordStart(lo, isWord), t.wordEnd(hi, isWord)
	case Lines:
		lo, hi = t.lineStart(lo.Row), t.lineEnd(hi.Row)
	default:
		lo, hi = t.cellStart(lo), t.cellEnd(hi)
	}
	return Span{Start: lo, End: hi}, true
}

// Text is what a copy of the selection puts on the clipboard: each
// character once, also a wide one, no blanks at the end of a row, a
// wrapped row joined to the next with no newline, and other rows joined
// with "\n". It holds no control character other than the newlines it
// puts between rows (doc.go). It is "" when nothing is selected.
func (s *Selection) Text(src Source) string {
	span, ok := s.Span(src)
	if !ok {
		return ""
	}
	// A byte slice, not a strings.Builder, so that a row loses its
	// trailing blanks by a cut of the slice. A copy of all the text kept
	// at each row would make Text quadratic in a size that the remote
	// program sets.
	var b []byte
	for n := span.Start.Row; ; n++ {
		row := src.Row(n)
		c0, c1 := 0, len(row.Cells)-1
		if n == span.Start.Row {
			c0 = max(span.Start.Col, 0)
		}
		if n == span.End.Row {
			c1 = min(span.End.Col, c1)
		}
		mark := len(b)
		for x := c0; x <= c1; x++ {
			c := row.Cells[x]
			switch {
			case c.Width == 0:
				// The second cell of a wide character, which its
				// first cell already wrote.
			case c.Text == "":
				b = append(b, ' ')
			default:
				b = appendSafe(b, c.Text)
			}
		}
		last := n == span.End.Row
		if !row.Wraps || last {
			b = trimBlanks(b, mark)
		}
		if last {
			break
		}
		if !row.Wraps {
			b = append(b, '\n')
		}
	}
	return string(b)
}

// trimBlanks drops the spaces at the end of b, back to the byte at mark.
func trimBlanks(b []byte, mark int) []byte {
	for len(b) > mark && b[len(b)-1] == ' ' {
		b = b[:len(b)-1]
	}
	return b
}

// appendSafe appends the text of one cell without the characters that
// package screen forbids in a cell. The server already strips them and
// the client checks again, but Text does not trust its Source: a newline
// smuggled into a cell would run a command when it is pasted.
func appendSafe(b []byte, s string) []byte {
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if (r == utf8.RuneError && n == 1) || unsafe(r) {
			continue
		}
		b = utf8.AppendRune(b, r)
	}
	return b
}

// unsafe is the set of code points that never go into copied text from a
// cell: C0, DEL and C1 are terminal controls; the bidi embeddings,
// overrides and isolates reorder the text after them (Trojan Source,
// CVE-2021-42574); and some programs break lines at U+2028 and U+2029.
// It is the set that screen's allow-list forbids in a cell (D27).
func unsafe(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f) ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
		r == 0x2028 || r == 0x2029
}
