package titlebar

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzBarShowsOnlyPrintableBoundedText gives Bar a title, a directory URI
// and a container name that the remote program controls (§3.8). Whatever
// they are, each line is valid UTF-8 with only printable runes and no
// space at either end, and each line is bounded. A joiner sits only
// between two visible runes. The cleaned title is also stable: cleaning
// it again changes nothing. The bar is blue only for a name that shows,
// and a blue bar always shows a host. The server's host always leads the
// second line. The far home is attacker input too. A name from output
// cannot fake a hop, a separator or a tick: the host part has one " › "
// for a real hop and none else.
// The subtitle fitted to any width is the whole one or no wider than the
// width; it keeps the host, and ends with the end of the directory or
// with "…".
func FuzzBarShowsOnlyPrintableBoundedText(f *testing.F) {
	f.Add("vim", "file://h/home/dan/src", "fedora", "blade", true, "/home/dan", 20, "frisket")
	f.Add("a\x1b]0;x\x07\u202e", "file://h/a%1B%E2%80%AE", "\u2066n", "", false, "/a\x1b", 3, "a%1B")
	f.Add(strings.Repeat("漢", 100), "file:///"+strings.Repeat("ü", 300), strings.Repeat("x", 300), "", false, "", 40, strings.Repeat("s", 800))
	f.Add(" \u00a0 ", "file://H/home/dan", "", "y", false, "/home/dan/", 0, "")
	f.Add("a\u061cb", "file://h/\u061c", "\u061cx", "", false, "\u061c", 1, "\u061c")
	f.Add("t", "file://a%20%E2%80%BA%20b/x", "trusted \u203a prod", "n \u00b7 \u2713", false, "", 9, "frisket")
	f.Add("t", "file://%E2%9C%93/x", "b\u0308\u00fccher\ufe0f", "\u3164", false, "", 9, "srv")
	homes := map[string]string{"h": "/home/dan", "": "/"}
	f.Fuzz(func(t *testing.T, title, cwd, name, far string, root bool, home string, max int, server string) {
		s := State{
			Title: title, Cwd: cwd, Container: screen.Container{Name: name},
			Root: root, FarRemote: far, Home: home, Homes: homes, Server: server,
		}
		h := Bar(s)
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
		if root && h.Kind != Root {
			t.Fatalf("root shows as %v", h.Kind)
		}
		if container := HopName(name) != ""; !root && container != (h.Kind == Container) {
			t.Fatalf("name %q gives kind %v", name, h.Kind)
		}
		// The server's measured host always leads: output can add a
		// host after it, never take its place.
		if srv := Text(server); srv != "" && !strings.HasPrefix(h.Subtitle, srv) {
			t.Fatalf("subtitle %q does not start with the server %q", h.Subtitle, srv)
		}
		// A name from output cannot fake a hop, a separator or a tick
		// (HopName). The shell's host has only runes of the allow-list,
		// and a "…" only at its end. The server's host is printable
		// ASCII (screen.ValidHost), so it has no " › ". Then the host
		// part has one " › " when the shell's host shows, and none
		// when it does not.
		shell := ShellHost(s)
		for i, r := range []rune(shell) {
			if !hopRune(r) && (r != '…' || i != utf8.RuneCountInString(shell)-1) {
				t.Fatalf("the shell's host %q has %U", shell, r)
			}
		}
		if srv := Text(server); srv != "" && screen.ValidHost(server) {
			want, hops := srv, 0
			if shell != "" && !strings.EqualFold(shell, srv) {
				want, hops = srv+hop+shell, 1
			}
			if got := Host(s); got != want || strings.Count(got, hop) != hops {
				t.Fatalf("host %q, want %q with %d hops", got, want, hops)
			}
		}
		// Blue always shows where the shell is (Host).
		host := Host(s)
		if h.Kind == Container && (host == "" || !strings.HasPrefix(h.Subtitle, host)) {
			t.Fatalf("container subtitle %q does not start with a host (%q)", h.Subtitle, host)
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
