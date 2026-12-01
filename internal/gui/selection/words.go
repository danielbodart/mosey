package selection

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultWordChars are the characters other than letters and digits that
// a double-click takes as part of a word. VTE's documentation says that
// its default takes alphanumeric characters and a built-in set of
// others, but it does not list that set. This set is our own decision
// [D]: the characters of paths, URLs and e-mail addresses, so that a
// double-click on one selects all of it. The colon is not in it, so
// "file.go:12" gives "file.go" and a URL gives the part after "scheme:".
// U+00B7 MIDDLE DOT is in it because it joins the letters of a word in
// Catalan ("col·lecció"). Unicode word breaks (UAX #29) also do not
// break at it: it is a MidLetter.
const DefaultWordChars = `-#%&+,./=?@\_~` + "·"

// WordChars is the test for a word character: a letter, a digit, or one
// of extra. Cell text is a grapheme cluster, so the test reads its first
// character; the marks that follow it go with it.
func WordChars(extra string) func(cluster string) bool {
	return func(cluster string) bool {
		r, _ := utf8.DecodeRuneInString(cluster)
		if cluster == "" || r == utf8.RuneError {
			return false
		}
		return unicode.IsLetter(r) || unicode.IsNumber(r) ||
			strings.ContainsRune(extra, r)
	}
}

// defaultWord is WordChars(DefaultWordChars), built once.
var defaultWord = WordChars(DefaultWordChars)
