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

// Finder is the search that Ctrl+Shift+F opens (§3.2): the text the user
// types and the match it shows. Each change to the text searches again
// from the bottom, so the match is the newest one. Older and Newer move
// to the next match up or down. The zero value is closed.
type Finder struct {
	open  bool
	text  string
	match Match
	found bool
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
	return f.again(s, g)
}

// again searches from the bottom: the newest match is the nearest to
// what the user sees.
func (f *Finder) again(s *Scrollback, g *screen.Grid) bool {
	f.match, f.found = s.Find(g, f.query(), Pos{Row: ^uint64(0)}, true)
	return f.found
}

// Older moves to the next match up, into the history. At the oldest
// match the match stays, and Older gives false. With no match, it
// searches again from the bottom.
func (f *Finder) Older(s *Scrollback, g *screen.Grid) bool { return f.step(s, g, true) }

// Newer moves to the next match down, towards the screen. At the newest
// match the match stays, and Newer gives false.
func (f *Finder) Newer(s *Scrollback, g *screen.Grid) bool { return f.step(s, g, false) }

func (f *Finder) step(s *Scrollback, g *screen.Grid, older bool) bool {
	if !f.open {
		return false
	}
	m, ok := f.Match(s)
	if !ok {
		return f.again(s, g)
	}
	next, ok := s.Find(g, f.query(), Pos{Row: m.Row, Col: m.Start}, older)
	if ok {
		f.match = next
	}
	return ok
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
