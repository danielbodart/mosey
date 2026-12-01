package selection

// text walks the cells of a Source, in reading order, for first <= row <
// end. A wrapped row runs on into the next, so a word or a line may cover
// more than one row. Every step is bounded by the rows the Source holds.
type text struct {
	src        Source
	first, end uint64
}

// fit puts p on a cell of its row that starts a character: a column past
// the end goes to the last cell, and the second cell of a wide character
// goes to its first. An empty row gives column 0.
func (t text) fit(p Pos) Pos {
	cells := t.src.Row(p.Row).Cells
	p.Col = min(max(p.Col, 0), len(cells)-1)
	for p.Col > 0 && cells[p.Col].Width == 0 {
		p.Col--
	}
	return Pos{Row: p.Row, Col: max(p.Col, 0)}
}

// cellStart is p at the start of its character.
func (t text) cellStart(p Pos) Pos {
	if p.Col < 0 {
		p.Col = 0
	}
	cells := t.src.Row(p.Row).Cells
	if p.Col >= len(cells) {
		return p
	}
	return t.fit(p)
}

// cellEnd is p at the end of its character: on the second cell of a
// wide character, so that the window draws both cells.
func (t text) cellEnd(p Pos) Pos {
	cells := t.src.Row(p.Row).Cells
	if p.Col < 0 || p.Col >= len(cells) {
		return p
	}
	p = t.fit(p)
	if cells[p.Col].Width == 2 && p.Col+1 < len(cells) {
		p.Col++
	}
	return p
}

// class is what a double-click groups: a run of word characters, a run
// of blanks, or one other character.
type class uint8

const (
	blankClass class = iota
	wordClass
	otherClass
)

// classOf is the class of the character at p, which fit has placed.
func (t text) classOf(p Pos, isWord func(string) bool) class {
	cells := t.src.Row(p.Row).Cells
	if p.Col < 0 || p.Col >= len(cells) {
		return blankClass
	}
	switch c := cells[p.Col]; {
	case c.Text == "":
		return blankClass
	case isWord(c.Text):
		return wordClass
	}
	return otherClass
}

// prev is the character before p, also across the wrap from the row
// above, or false at the start of a line.
func (t text) prev(p Pos) (Pos, bool) {
	if p.Col > 0 {
		return t.fit(Pos{Row: p.Row, Col: p.Col - 1}), true
	}
	if p.Row > t.first && t.src.Row(p.Row-1).Wraps {
		return t.fit(Pos{Row: p.Row - 1, Col: len(t.src.Row(p.Row-1).Cells) - 1}), true
	}
	return p, false
}

// next is the character after p, also across the wrap to the row below,
// or false at the end of a line.
func (t text) next(p Pos) (Pos, bool) {
	row := t.src.Row(p.Row)
	col := p.Col + 1
	for col < len(row.Cells) && row.Cells[col].Width == 0 {
		col++
	}
	if col < len(row.Cells) {
		return Pos{Row: p.Row, Col: col}, true
	}
	if row.Wraps && p.Row+1 < t.end {
		return t.fit(Pos{Row: p.Row + 1}), true
	}
	return p, false
}

// wordStart is the first character of the word at p.
func (t text) wordStart(p Pos, isWord func(string) bool) Pos {
	var c class
	if n := len(t.src.Row(p.Row).Cells); p.Col >= n {
		// Past the end of the row is a blank, as the row's own trailing
		// blanks are: the run of blanks back to the text.
		p.Col, c = n, blankClass
	} else {
		p = t.fit(p)
		c = t.classOf(p, isWord)
	}
	if c == otherClass {
		return p
	}
	for {
		q, ok := t.prev(p)
		if !ok || t.classOf(q, isWord) != c {
			return p
		}
		p = q
	}
}

// wordEnd is the last cell of the word at p.
func (t text) wordEnd(p Pos, isWord func(string) bool) Pos {
	if p.Col >= len(t.src.Row(p.Row).Cells) {
		return p
	}
	p = t.fit(p)
	c := t.classOf(p, isWord)
	if c != otherClass {
		for {
			q, ok := t.next(p)
			if !ok || t.classOf(q, isWord) != c {
				break
			}
			p = q
		}
	}
	return t.cellEnd(p)
}

// lineStart is the first cell of the line that row n is part of.
func (t text) lineStart(n uint64) Pos {
	for n > t.first && t.src.Row(n-1).Wraps {
		n--
	}
	return Pos{Row: n}
}

// lineEnd is the last cell of the line that row n is part of.
func (t text) lineEnd(n uint64) Pos {
	for n+1 < t.end && t.src.Row(n).Wraps {
		n++
	}
	return Pos{Row: n, Col: max(len(t.src.Row(n).Cells)-1, 0)}
}
