package a2regex

import (
	"regexp"
	"testing"
	"unicode/utf8"
)

// FuzzTranslate holds, for any pattern and value: Translate never
// panics; a pattern it accepts compiles with Go's regexp, within
// MaxSize, and the same pattern gives the same Go form and the same
// match; a refused pattern is refused again, with the same error.
func FuzzTranslate(f *testing.F) {
	for _, s := range []string{
		"^[0-9]+$", `\d+\s*\d+`, "(a|ab)*c", "(a+)+$", `^\u{1F600}+$`, `[\b\-\d]`, `^(?=.*\d).{8,}$`,
		"(?:ab+)?c", "a{2,3}?", `\uD83D\uDE00`, "[^]", "[]", `\0`, "(?<n>a)", "((((a))))", "a|b|", `[\s\S]*`,
	} {
		f.Add(s, "abc 123")
	}
	f.Fuzz(func(t *testing.T, pattern, value string) {
		src, size, err := Translate(pattern)
		src2, size2, err2 := Translate(pattern)
		if src != src2 || size != size2 || (err == nil) != (err2 == nil) || err != nil && err.Error() != err2.Error() {
			t.Fatalf("%q translated twice to %q (%v) and %q (%v)", pattern, src, err, src2, err2)
		}
		if err != nil {
			return
		}
		if size > MaxSize || utf8.RuneCountInString(pattern) > MaxPattern {
			t.Fatalf("%q accepted with size %d", pattern, size)
		}
		re, err := regexp.Compile(src)
		if err != nil {
			t.Fatalf("%q gave %q, which regexp refuses: %v", pattern, src, err)
		}
		r, err := Compile(pattern)
		if err != nil {
			t.Fatalf("%q: Translate took it and Compile did not: %v", pattern, err)
		}
		if !utf8.ValidString(value) {
			return
		}
		got := r.Match(value)
		if want := utf8.RuneCountInString(value) <= MaxValue && re.MatchString(value); got != want {
			t.Fatalf("%q on %q: %v, want %v", pattern, value, got, want)
		}
		if r.Match(value) != got {
			t.Fatalf("%q on %q matched two ways", pattern, value)
		}
	})
}
