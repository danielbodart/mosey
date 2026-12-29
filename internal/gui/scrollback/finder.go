package scrollback

import (
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// MaxQuery is the longest text that a Finder holds, in bytes [D]. A
// text much wider than any row never matches, and the bound keeps each
// search short.
const MaxQuery = 1024

// Finder is the search that Ctrl+Shift+F opens (terminal.md §2): the text
// the user types and the match it shows. Each change to the text searches
// again from the bottom, so the match is the newest one. Older and Newer
// move to the next match up or down, and wrap round at each end (Dan,
// 2026-12-01). The zero value is closed.
type Finder struct {
	open    bool
	text    string
	match   Match
	found   bool
	wrapped bool
	// counted is the last Position, kept until the text, the match,
	// the history or the screen changes.
	counted counted
}

// counted is a Position and what it was counted from.
type counted struct {
	valid        bool
	text         string
	match        Match
	first        uint64
	rows         int
	g            *screen.Grid
	newer, total int
}

// Open starts a new search with no text.
func (f *Finder) Open() { *f = Finder{open: true} }

// Close ends the search. The match no longer shows.
func (f *Finder) Close() { *f = Finder{} }

// IsOpen says whether a search is open.
func (f *Finder) IsOpen() bool { return f.open }

// Text is the text that the search looks for.
func (f *Finder) Text() string { return f.text }

// Match is the match to show, if there is one and s still holds its row.
func (f *Finder) Match(s *Scrollback) (Match, bool) {
	if !f.found || f.match.Row < s.First() {
		return Match{}, false
	}
	return f.match, true
}

// Type adds text to the end of the search text, up to MaxQuery bytes,
// and searches again from the bottom. It gives whether a match shows.
func (f *Finder) Type(s *Scrollback, g *screen.Grid, text string) bool {
	if !f.open {
		return false
	}
	if room := MaxQuery - len(f.text); len(text) > room {
		// Cut at the start of a rune, so that valid UTF-8 stays valid.
		for room > 0 && !utf8.RuneStart(text[room]) {
			room--
		}
		text = text[:room]
	}
	f.text += text
	f.wrapped = false
	return f.again(s, g)
}

// Backspace removes the last rune of the search text and searches again.
// It gives whether a match shows.
func (f *Finder) Backspace(s *Scrollback, g *screen.Grid) bool {
	if !f.open || f.text == "" {
		return f.found
	}
	_, n := utf8.DecodeLastRuneInString(f.text)
	f.text = f.text[:len(f.text)-n]
	f.wrapped = false
	return f.again(s, g)
}

// again searches from the bottom: the newest match is the nearest to
// what the user sees.
func (f *Finder) again(s *Scrollback, g *screen.Grid) bool {
	f.match, f.found = s.Find(g, f.query(), Pos{Row: ^uint64(0)}, true)
	return f.found
}

// Older moves to the next match up, into the history. At the oldest
// match it wraps round to the newest, and Wrapped then says so. With no
// match, it searches again from the bottom. It gives whether a match
// shows.
func (f *Finder) Older(s *Scrollback, g *screen.Grid) bool { return f.step(s, g, true) }

// Newer moves to the next match down, towards the screen. At the newest
// match it wraps round to the oldest, and Wrapped then says so.
func (f *Finder) Newer(s *Scrollback, g *screen.Grid) bool { return f.step(s, g, false) }

func (f *Finder) step(s *Scrollback, g *screen.Grid, older bool) bool {
	if !f.open {
		return false
	}
	f.wrapped = false
	m, ok := f.Match(s)
	if !ok {
		return f.again(s, g)
	}
	q := f.query()
	next, ok := s.Find(g, q, Pos{Row: m.Row, Col: m.Start}, older)
	if !ok {
		// At an end: go on from the other end, as less, Vim and the
		// browsers do. With one match, that is the same match again.
		from := Pos{Row: s.First(), Col: -1}
		if older {
			from = Pos{Row: ^uint64(0)}
		}
		next, ok = s.Find(g, q, from, older)
		f.wrapped = ok
	}
	if ok {
		f.match = next
	}
	f.found = ok
	return ok
}

// Wrapped says that the last step went round from one end to the other.
// Typing and the next step clear it.
func (f *Finder) Wrapped() bool { return f.open && f.wrapped }

// Position is the match's place among all the matches: number n of
// total, counted from the newest, as the bar shows it ("3 of 17"). With
// no match it is 0 of 0. It counts again only when the text, the match,
// the history or the screen has changed since the last call.
func (f *Finder) Position(s *Scrollback, g *screen.Grid) (n, total int) {
	m, ok := f.Match(s)
	if !ok {
		return 0, 0
	}
	c := &f.counted
	if !c.valid || c.text != f.text || c.match != m || c.first != s.First() || c.rows != s.Len() || c.g != g {
		newer, all := s.Count(g, f.query(), Pos{Row: m.Row, Col: m.Start})
		*c = counted{valid: true, text: f.text, match: m, first: s.First(), rows: s.Len(), g: g, newer: newer, total: all}
	}
	return c.newer, c.total
}

// query ignores case unless the text has a capital letter [D]: the smart
// case of less -i and of Vim's smartcase. A plain search then finds
// "Error" and "error", and a capital asks for that case only.
func (f *Finder) query() Query {
	q := Query{Text: f.text, IgnoreCase: true}
	for _, r := range f.text {
		if unicode.IsUpper(r) {
			q.IgnoreCase = false
			break
		}
	}
	return q
}
