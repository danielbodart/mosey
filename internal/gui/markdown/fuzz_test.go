package markdown

import (
	"reflect"
	"testing"
)

// FuzzParse holds Parse to its invariants on any text, as a hostile
// owner can send it in a Text: it never panics, gives at most MaxRuns
// runs, none empty, each with a style of its own from the run before it;
// the plain text is the input less some of the characters that marks are
// made of (backslash, backtick, "*", "_" and the space that a code span
// takes off); a text with no mark is one plain run of itself; two parses
// agree. Parse of Escape of the text is one plain run of the text, when
// it is within MaxInput.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"", "plain", "**bold** and *it* and `code`", "***x***", "*a **b** c*", "__a_b__",
		"[docs](https://example.com/_x_)", "<https://e.com/*y*>", "\\*no\\*", "`` `a` ``",
		"*foo**bar*", "a**b*c", "é*ü*", "_\u00a0a_", "`a``b`", "[a](b", "<a b>", "x\\",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		runs := Parse(s)
		checkRuns(t, s, runs)
		if again := Parse(s); !reflect.DeepEqual(runs, again) {
			t.Fatal("two parses differ")
		}
		if e := Escape(s); s != "" && len(e) <= MaxInput {
			if got := Parse(e); len(got) != 1 || got[0] != (Run{Text: s}) {
				t.Fatalf("Parse(Escape(%q)) = %q", s, got)
			}
		}
	})
}
