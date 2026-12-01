package paste

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPasteWithoutBracketsSendsTheTextAsTyped(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"ls -l", "ls -l"},
		{"a\xffb\x7f", "a\xffb\x7f"},
		// No bracketed paste, so the marker stays, but its ESC goes.
		{"a" + End + "b", "a[201~b"},
	}
	for _, c := range cases {
		if got := Paste(c.in, false); string(got) != c.want {
			t.Errorf("Paste(%q, false) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEachNewlineIsSentAsEnter(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a\nb\n", "a\rb\r"},
		{"a\r\nb\r\n", "a\rb\r"},
		{"a\rb", "a\rb"},
		{"\r\r\n\n", "\r\r\r"},
	}
	for _, c := range cases {
		if got := Paste(c.in, false); string(got) != c.want {
			t.Errorf("Paste(%q, false) = %q, want %q", c.in, got, c.want)
		}
		want := Start + c.want + End
		if got := Paste(c.in, true); string(got) != want {
			t.Errorf("Paste(%q, true) = %q, want %q", c.in, got, want)
		}
	}
}

func TestABracketedPasteIsWrappedInTheMarkers(t *testing.T) {
	got := Paste("echo hi", true)
	if want := "\x1b[200~echo hi\x1b[201~"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAPasteNeverEndsBracketedPasteEarly(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"end marker", "a" + End + "rm -rf ~\n", "arm -rf ~\r"},
		{"start marker", "a" + Start + "b", "ab"},
		{"several", End + End + "x" + Start, "x"},
		{"joined by one removal", "\x1b[20" + End + "1~rm", "rm"},
		{"joined twice", "\x1b[20\x1b[20" + End + "1~1~x", "x"},
		{"start joined by removing an end", "\x1b[20" + End + "0~x", "x"},
		// Newlines become CR before the removal, and CR is in no marker.
		{"marker split by a newline", "\x1b[20\n1~", "[20\r1~"},
		{"a near miss stays without its ESC", "\x1b[201;5~\x1b[2011~", "[201;5~[2011~"},
		// The marker goes before the control bytes, so it goes in full.
		{"marker after a control byte", "\x03" + End + "x", "x"},
	}
	for _, c := range cases {
		got := Paste(c.in, true)
		if want := Start + c.want + End; string(got) != want {
			t.Errorf("%s: Paste(%q, true) = %q, want %q", c.name, c.in, got, want)
		}
	}
}

func TestAPasteRemovesC0ControlsOtherThanTabAndNewlineAsXtermDoes(t *testing.T) {
	// xterm(1), allowPasteControls, which is false by default (doc.go).
	cases := []struct{ in, want string }{
		{"ls\x1b[A\x03\x7f\t", "ls[A\x7f\t"},
		{"a\x00b\x08c\x07d\x1fe", "abcde"},
		{"a\tb\nc\rd", "a\tb\rc\rd"},
		// C1 controls and bytes that are not UTF-8 stay (doc.go).
		{"\u009b1m\x9b\xff", "\u009b1m\x9b\xff"},
	}
	for _, c := range cases {
		if got := Paste(c.in, false); string(got) != c.want {
			t.Errorf("Paste(%q, false) = %q, want %q", c.in, got, c.want)
		}
		want := Start + c.want + End
		if got := Paste(c.in, true); string(got) != want {
			t.Errorf("Paste(%q, true) = %q, want %q", c.in, got, want)
		}
	}
}

func TestDeeplyNestedMarkersAreRemovedInOnePass(t *testing.T) {
	// Each removal joins the next level into a new marker. A pass that
	// rescans the text for each level takes quadratic time, and a crafted
	// paste then stops the window. Count allocations, not time, so the
	// test is deterministic: a rescan allocates once for each level.
	const depth = 2000
	s := strings.Repeat("\x1b[20", depth) + End + strings.Repeat("1~", depth)
	var got []byte
	allocs := testing.AllocsPerRun(3, func() { got = Paste(s, true) })
	if string(got) != Start+End {
		t.Fatalf("Paste of %d nested markers = %q, want only the markers", depth, got)
	}
	if allocs > 2 {
		t.Errorf("Paste of %d nested markers made %v allocations, want at most 2", depth, allocs)
	}
}

func TestADroppedPathIsSingleQuotedWithASpaceAfter(t *testing.T) {
	cases := []struct {
		paths []string
		want  string
	}{
		{nil, ""},
		{[]string{"/tmp/a"}, "'/tmp/a' "},
		{[]string{"/tmp/a b", "/x"}, "'/tmp/a b' '/x' "},
		{[]string{"it's"}, `'it'\''s' `},
		{[]string{"$(rm -rf ~)`x`\\\"*"}, "'$(rm -rf ~)`x`\\\"*' "},
		{[]string{""}, "'' "},
	}
	for _, c := range cases {
		if got := QuotePath(c.paths...); got != c.want {
			t.Errorf("QuotePath(%q) = %q, want %q", c.paths, got, c.want)
		}
	}
}

func TestTheShellWordParserAgreesWithPOSIX(t *testing.T) {
	// The fuzz target trusts shellWords, so check it on its own first.
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  a  b\t", []string{"a", "b"}},
		{"'a b' c", []string{"a b", "c"}},
		{`'it'\''s'`, []string{"it's"}},
		{`"a\"b\x"`, []string{`a"b\x`}},
		{`a\ b`, []string{"a b"}},
		{"a\\\nb", []string{"ab"}},
		{"'' \"\"", []string{"", ""}},
		{"'a\nb'", []string{"a\nb"}},
	}
	for _, c := range cases {
		got, err := shellWords(c.in)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("shellWords(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"'a", `"a`, `a\`, "a;b", "$x", "`x`", "a|b", "*", "~", "#x", "a(b", `"$x"`} {
		if got, err := shellWords(bad); err == nil {
			t.Errorf("shellWords(%q) = %q, want an error", bad, got)
		}
	}
}

func FuzzBracketedPasteHasOneStartAndOneEnd(f *testing.F) {
	for _, s := range []string{
		"", "echo hi\n", End, Start, "\x1b[20" + End + "1~",
		"\x1b[20\x1b[20" + End + "1~1~", "\x1b[201", "201~", "\r\n\x1b",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got := Paste(text, true)
		if !bytes.HasPrefix(got, []byte(Start)) || !bytes.HasSuffix(got, []byte(End)) {
			t.Fatalf("Paste(%q) = %q: not wrapped in the markers", text, got)
		}
		if n := bytes.Count(got, []byte(Start)); n != 1 {
			t.Fatalf("Paste(%q) = %q: %d start markers", text, got, n)
		}
		if n := bytes.Count(got, []byte(End)); n != 1 {
			t.Fatalf("Paste(%q) = %q: %d end markers", text, got, n)
		}
		if bytes.Contains(got, []byte("\n")) {
			t.Fatalf("Paste(%q) = %q: holds a newline", text, got)
		}
		inner := got[len(Start) : len(got)-len(End)]
		for _, c := range inner {
			if c < 0x20 && c != '\t' && c != '\r' {
				t.Fatalf("Paste(%q) = %q: holds control byte %#x", text, got, c)
			}
		}
		// The one-pass removal agrees with removal again and again.
		if want := referencePaste(text); !bytes.Equal(inner, want) {
			t.Fatalf("Paste(%q) = %q, but the reference gives %q", text, inner, want)
		}
		// Text with no ESC holds no marker, so only newlines change.
		if !strings.Contains(text, "\x1b") {
			if want := Paste(text, false); !bytes.Equal(inner, want) {
				t.Fatalf("Paste(%q) changed text with no ESC: %q, want %q", text, inner, want)
			}
		}
		// Only markers and newlines go: the rest stays in order.
		if !isSubsequence(inner, Paste(text, false)) {
			t.Fatalf("Paste(%q) = %q: not a part of the text", text, got)
		}
	})
}

func FuzzQuotePathRoundTripsThroughAShell(f *testing.F) {
	for _, s := range []string{
		"", "/tmp/a", "/tmp/a b\x00/x", "it's", "''\\'", "$(x)\x00`y`\x00*",
		"a\nb", "\x00", "\"\\\"",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, joined string) {
		// A path cannot hold NUL, so NUL separates the paths.
		var paths []string
		if joined != "" {
			paths = strings.Split(joined, "\x00")
		}
		quoted := QuotePath(paths...)
		if len(paths) > 0 && !strings.HasSuffix(quoted, " ") {
			t.Fatalf("QuotePath(%q) = %q: no space at the end", paths, quoted)
		}
		words, err := shellWords(quoted)
		if err != nil {
			t.Fatalf("QuotePath(%q) = %q: %v", paths, quoted, err)
		}
		if !slices.Equal(words, paths) {
			t.Fatalf("QuotePath(%q) = %q, which a shell reads as %q", paths, quoted, words)
		}
	})
}

// referencePaste is the body of a bracketed paste, made in the plain
// way: make newlines into CR, remove markers until none is left, then
// remove the control bytes. It takes quadratic time, so only tests use it.
func referencePaste(text string) []byte {
	s := strings.ReplaceAll(text, "\r\n", "\r")
	s = strings.ReplaceAll(s, "\n", "\r")
	for strings.Contains(s, Start) || strings.Contains(s, End) {
		s = strings.ReplaceAll(s, Start, "")
		s = strings.ReplaceAll(s, End, "")
	}
	out := []byte{}
	for _, c := range []byte(s) {
		if c >= 0x20 || c == '\t' || c == '\r' {
			out = append(out, c)
		}
	}
	return out
}

// isSubsequence reports whether sub is s with zero or more bytes removed.
func isSubsequence(sub, s []byte) bool {
	for _, c := range sub {
		i := bytes.IndexByte(s, c)
		if i < 0 {
			return false
		}
		s = s[i+1:]
	}
	return true
}

// shellWords splits s into words as a POSIX shell does (POSIX.1-2017,
// Shell Command Language §2.2 and §2.3), for one simple command with no
// expansions. It returns an error for an unclosed quote, and for any
// unquoted character that the shell can give a meaning to: an operator,
// an expansion, a glob, a comment, an assignment or a brace group. Thus a
// word that it accepts is one
// that a shell takes as literal text.
func shellWords(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	end := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			end()
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, errors.New("unclosed single quote")
			}
			word.WriteString(s[i+1 : i+1+j])
			inWord = true
			i += 1 + j
		case c == '"':
			inWord = true
			for i++; ; i++ {
				if i >= len(s) {
					return nil, errors.New("unclosed double quote")
				}
				d := s[i]
				if d == '"' {
					break
				}
				if d == '$' || d == '`' {
					return nil, fmt.Errorf("expansion %q in double quotes", d)
				}
				if d == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
					d = s[i]
				}
				word.WriteByte(d)
			}
		case c == '\\':
			if i+1 >= len(s) {
				return nil, errors.New("backslash at the end")
			}
			i++
			if s[i] == '\n' {
				continue // a line continuation
			}
			word.WriteByte(s[i])
			inWord = true
		case strings.IndexByte("|&;<>()$`*?[#~={}", c) >= 0:
			return nil, fmt.Errorf("unquoted special character %q", c)
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	end()
	return words, nil
}
