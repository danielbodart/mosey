package selection

import (
	"math"
	"strings"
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
// started it (§3.3).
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
}

// Clear selects nothing.
func (s *Selection) Clear() {
	isWord := s.IsWord
	*s = Selection{IsWord: isWord}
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
func (s *Selection) Span(src Source) (Span, bool) {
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
	var b strings.Builder
	for n := span.Start.Row; ; n++ {
		row := src.Row(n)
		c0, c1 := 0, len(row.Cells)-1
		if n == span.Start.Row {
			c0 = max(span.Start.Col, 0)
		}
		if n == span.End.Row {
			c1 = min(span.End.Col, c1)
		}
		mark := b.Len()
		for x := c0; x <= c1; x++ {
			c := row.Cells[x]
			switch {
			case c.Width == 0:
				// The second cell of a wide character, which its
				// first cell already wrote.
			case c.Text == "":
				b.WriteByte(' ')
			default:
				writeSafe(&b, c.Text)
			}
		}
		last := n == span.End.Row
		if !row.Wraps || last {
			trimBlanks(&b, mark)
		}
		if last {
			break
		}
		if !row.Wraps {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// trimBlanks drops the spaces at the end of b, back to the byte at mark.
func trimBlanks(b *strings.Builder, mark int) {
	s := b.String()
	t := strings.TrimRight(s[mark:], " ")
	if len(t) == len(s)-mark {
		return
	}
	kept := s[:mark+len(t)]
	b.Reset()
	b.WriteString(kept)
}

// writeSafe writes the text of one cell without the characters that
// package screen forbids in a cell. The server already strips them and
// the client checks again, but Text does not trust its Source: a newline
// smuggled into a cell would run a command when it is pasted.
func writeSafe(b *strings.Builder, s string) {
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if (r == utf8.RuneError && n == 1) || unsafe(r) {
			continue
		}
		b.WriteRune(r)
	}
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
