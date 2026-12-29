package titlebar

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzBarShowsOnlyPrintableBoundedText gives Bar a title and a directory
// URI that the remote program controls (gui-and-platforms.md §3.8), and a
// host as the frame gives it: names cleaned with HopName and Text
// (frame.TerminalFacts). Whatever they are, each line is valid UTF-8 with
// only printable runes and no space at either end, and each line is
// bounded. A joiner sits only between two visible runes. The cleaned title
// is also stable: cleaning it again changes nothing. The far home is
// attacker input too. The subtitle fitted to any width is the whole one or
// no wider than the width; it keeps the host, and ends with the end of the
// directory or with "…".
func FuzzBarShowsOnlyPrintableBoundedText(f *testing.F) {
	f.Add("vim", "file://h/home/dan/src", "fedora", "/home/dan", 20, "frisket")
	f.Add("a\x1b]0;x\x07\u202e", "file://h/a%1B%E2%80%AE", "\u2066n", "/a\x1b", 3, "a%1B")
	f.Add(strings.Repeat("漢", 100), "file:///"+strings.Repeat("ü", 300), strings.Repeat("x", 300), "", 40, strings.Repeat("s", 800))
	f.Add(" \u00a0 ", "file://H/home/dan", "", "/home/dan/", 0, "")
	f.Add("a\u061cb", "file://h/\u061c", "\u061cx", "\u061c", 1, "\u061c")
	homes := map[string]string{"h": "/home/dan", "": "/"}
	f.Fuzz(func(t *testing.T, title, cwd, name, home string, max int, server string) {
		host := Text(server)
		switch n := HopName(name); {
		case n == "":
		case host == "":
			host = n
		default:
			host += hop + n
		}
		h := Bar(title, "", Local, host, Directory(cwd, home, homes), theme.Builtin())
		check := func(what, line string, max int) {
			if len(line) > max {
				t.Fatalf("%s is %d bytes, more than %d: %q", what, len(line), max, line)
			}
			if !utf8.ValidString(line) {
				t.Fatalf("%s is not valid UTF-8: %q", what, line)
			}
			// The check does not call printable, so a change there
			// cannot pass unseen. It asks the screen package's title
			// rule, and then the Unicode categories and the bidi set
			// on their own.
			if what == "title" && !screen.ValidTitle(line) {
				t.Fatalf("screen.ValidTitle refuses the title %q", line)
			}
			runes := []rune(line)
			for i, r := range runes {
				if r == '‍' {
					if i == 0 || i == len(runes)-1 || !shows(runes[i-1]) || !shows(runes[i+1]) {
						t.Fatalf("%s has a joiner with nothing to join: %q", what, line)
					}
					continue
				}
				if r != ' ' && !shows(r) {
					t.Fatalf("%s has %U: %q", what, r, line)
				}
			}
			if strings.TrimSpace(line) != line {
				t.Fatalf("%s has a space at an end: %q", what, line)
			}
		}
		check("title", h.Title, MaxLine)
		check("subtitle", h.Subtitle, 3*MaxLine+len(hop)+len(separator))
		if again := Text(h.Title); again != h.Title {
			t.Fatalf("cleaning the title again gives %q, not %q", again, h.Title)
		}
		if host != "" && !strings.HasPrefix(h.Subtitle, host) {
			t.Fatalf("subtitle %q does not start with the host %q", h.Subtitle, host)
		}
		max %= 2 * MaxLine
		fit := h.Fit(max, utf8.RuneCountInString)
		check("fitted subtitle", fit, 3*MaxLine+len(hop)+len(separator))
		if fit != h.Subtitle {
			if utf8.RuneCountInString(fit) > max {
				t.Fatalf("%q fitted to %d is wider", fit, max)
			}
			prefix := ""
			if h.name != "" {
				prefix = h.name + separator
			}
			rest, ok := strings.CutPrefix(fit, prefix+ellipsis)
			if !ok {
				t.Fatalf("%q fitted to %q lost the host %q or the …", h.Subtitle, fit, h.name)
			}
			if !strings.HasSuffix(h.dir, rest) {
				t.Fatalf("%q fitted to %q does not end as the directory %q", h.Subtitle, fit, h.dir)
			}
		}
	})
}

// FuzzTheTopLineLeadsWithTheAppWhole gives Bar a program status app and
// a title, both from the far side (gui-and-platforms.md §3.8). Whatever
// they are:
//   - an app that is not statusmark.App's result does not show;
//   - the top line is "app · title", or the one part that is there, and
//     a title that is the app but for case shows once;
//   - the line is printable, bounded and has no space at either end;
//   - the app leads: the title can add text after it, but never take its
//     place, and the app has no " · " of its own;
//   - the line fitted to any width is the whole one, the app alone, or
//     "app · " and the start of the title and "…", no wider than the
//     width.
func FuzzTheTopLineLeadsWithTheAppWhole(f *testing.F) {
	f.Add("claude", "Fix the bar", 12)
	f.Add("claude", "CLAUDE", 3)
	f.Add("a · b", "x · y", 4)
	f.Add(strings.Repeat("y", 15)+"…", "t‍‍x a", 20)
	f.Add("", "claude · Working", 9)
	f.Fuzz(func(t *testing.T, app, title string, max int) {
		h := Bar(title, app, Local, "", "", theme.Builtin())
		shown := ""
		if statusmark.IsApp(app) {
			shown = app
		}
		if strings.Contains(shown, separator) {
			t.Fatalf("the app %q has a separator", shown)
		}
		text := Text(title)
		want := shown + separator + text
		switch {
		case shown == "" || strings.EqualFold(shown, text):
			want = text
		case text == "":
			want = shown
		}
		if h.Title != want {
			t.Fatalf("app %q title %q: %q, want %q", app, title, h.Title, want)
		}
		if shown != "" && !strings.HasPrefix(h.Title, shown) && !strings.EqualFold(h.Title, shown) {
			t.Fatalf("the top line %q does not lead with the app %q", h.Title, shown)
		}
		bound := MaxLine + len(separator) + statusmark.MaxApp + len(ellipsis)
		lineOK := func(what, line string) {
			if len(line) > bound || !utf8.ValidString(line) || strings.TrimSpace(line) != line {
				t.Fatalf("%s %q", what, line)
			}
			runes := []rune(line)
			for i, r := range runes {
				if r == '‍' {
					if i == 0 || i == len(runes)-1 || !shows(runes[i-1]) || !shows(runes[i+1]) {
						t.Fatalf("%s has a joiner with nothing to join: %q", what, line)
					}
					continue
				}
				if r != ' ' && !shows(r) {
					t.Fatalf("%s has %U: %q", what, r, line)
				}
			}
		}
		lineOK("top line", h.Title)
		max %= 2 * MaxLine
		fit := h.FitTitle(max, utf8.RuneCountInString)
		lineOK("fitted top line", fit)
		if fit == h.Title || fit == shown {
			return
		}
		if utf8.RuneCountInString(fit) > max {
			t.Fatalf("%q fitted to %d is wider", fit, max)
		}
		rest, ok := strings.CutPrefix(fit, shown+separator)
		if !ok || shown == "" {
			t.Fatalf("%q fitted to %q lost the app %q", h.Title, fit, shown)
		}
		start, ok := strings.CutSuffix(rest, ellipsis)
		if !ok || !strings.HasPrefix(text, start) {
			t.Fatalf("%q fitted to %q is not the start of the title %q and …", h.Title, fit, text)
		}
	})
}

// shows is the fuzz target's own rule for a rune that draws something:
// a letter, mark, number, punctuation or symbol, and never one of the
// bidi controls (Unicode UAX #9 §2) or Arabic letter mark. It does not
// call printable, so the target checks printable and is not the same
// code.
func shows(r rune) bool {
	switch {
	case r == 0x061c, r == 0x200e, r == 0x200f,
		r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return false
	}
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S)
}

// FuzzButtonLayoutIsBoundedAndStable gives ParseButtons any value of the
// button-layout setting, which another process sends (the settings
// portal). Only the three known buttons show, each at most once, and
// writing the result and reading it again gives the same buttons.
func FuzzButtonLayoutIsBoundedAndStable(f *testing.F) {
	f.Add("appmenu:close")
	f.Add("appmenu:minimize,maximize,close")
	f.Add("close,close:close")
	f.Add("a:b:c,close")
	f.Add(" spacer , minimize :icon")
	f.Fuzz(func(t *testing.T, s string) {
		b := ParseButtons(s)
		seen := map[Button]bool{}
		for _, x := range append(append([]Button{}, b.Left...), b.Right...) {
			if x != Minimize && x != Maximize && x != Close {
				t.Fatalf("%q gives the button %d", s, x)
			}
			if seen[x] {
				t.Fatalf("%q gives %v twice", s, x)
			}
			seen[x] = true
		}
		if again := ParseButtons(b.String()); again.String() != b.String() {
			t.Fatalf("%q: %q reads again as %q", s, b.String(), again.String())
		}
	})
}

// hopRune is the fuzz target's own rule for a rune that a name in the hop
// chain may show: a letter but not a title-case one, a decimal digit, a
// mark but not an enclosing one, or one of ".-_:". It is never a
// variation selector or a default ignorable. It does not call HopName,
// so the target checks HopName and is not the same code.
func hopRune(r rune) bool {
	switch {
	case unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
		return false
	case r == '.', r == '-', r == '_', r == ':':
		return true
	case unicode.IsLetter(r):
		return !unicode.IsTitle(r)
	case unicode.IsMark(r):
		return !unicode.Is(unicode.Me, r)
	}
	return unicode.IsDigit(r)
}
