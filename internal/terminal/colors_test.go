package terminal

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// answers is what a terminal with colours c sends to colorQuery, each
// answer ended by st, the palette entries in palette's order, then a DA1
// answer.
func answers(c screen.Colors, st string) string {
	var b strings.Builder
	rgb := func(col screen.Color) string {
		r, g, bl, _ := col.IsRGB()
		return fmt.Sprintf("rgb:%02x%02x/%02x%02x/%02x%02x", r, r, g, g, bl, bl)
	}
	if c.Foreground != screen.DefaultColor {
		b.WriteString("\x1b]10;" + rgb(c.Foreground) + st)
	}
	if c.Background != screen.DefaultColor {
		b.WriteString("\x1b]11;" + rgb(c.Background) + st)
	}
	if c.Cursor != screen.DefaultColor {
		b.WriteString("\x1b]12;" + rgb(c.Cursor) + st)
	}
	for i, p := range c.Palette {
		if p != screen.DefaultColor {
			fmt.Fprintf(&b, "\x1b]4;%d;%s%s", i, rgb(p), st)
		}
	}
	return b.String() + "\x1b[?62;22c"
}

func sample() screen.Colors {
	c := screen.Colors{Foreground: screen.RGB(0xd4, 0xd4, 0xd4), Background: screen.RGB(0x1e, 0x1e, 0x1e), Cursor: screen.RGB(0xff, 0x80, 0x0a)}
	for i := range c.Palette {
		c.Palette[i] = screen.RGB(uint8(i*16), 0x80, uint8(255-i))
	}
	return c
}

// Every answer is read, with either string terminator, and the DA1
// answer ends the read.
func TestTheAnswersBeforeDA1GiveTheTerminalsColours(t *testing.T) {
	for _, st := range []string{"\x1b\\", "\x07"} {
		c, _, typed, done := parseColorReplies([]byte(answers(sample(), st)), false)
		if !done || c != sample() || len(typed) != 0 {
			t.Errorf("ST %q: done %v, typed %q, colours %+v", st, done, typed, c)
		}
	}
}

// A terminal that knows no OSC colour query answers only DA1: no colour is
// known, and there is nothing more to wait for.
func TestATerminalThatAnswersOnlyDA1KnowsNoColour(t *testing.T) {
	c, _, typed, done := parseColorReplies([]byte("\x1b[?1;2c"), false)
	if !done || c.Known() || len(typed) != 0 {
		t.Fatalf("done %v, typed %q, colours %+v", done, typed, c)
	}
}

// Keys the user typed before, among and after the answers are kept, in
// order, an arrow key's CSI among them.
func TestKeysTypedDuringTheQueryAreKept(t *testing.T) {
	in := "ls" + "\x1b]11;rgb:ffff/ffff/ffff\x1b\\" + "\x1b[A" + " -l" + "\x1b[?62c" + "\r"
	c, _, typed, done := parseColorReplies([]byte(in), false)
	if !done || string(typed) != "ls\x1b[A -l\r" || c.Background != screen.RGB(0xff, 0xff, 0xff) {
		t.Fatalf("done %v, typed %q, colours %+v", done, typed, c)
	}
}

// An answer cut off at the end of what was read so far waits for more;
// once nothing more will come, the cut-off bytes are keys.
func TestACutOffAnswerWaitsForMoreUntilTheLast(t *testing.T) {
	in := []byte("\x1b]11;rgb:ffff/ff")
	if _, _, _, done := parseColorReplies(in, false); done {
		t.Fatal("done on a cut-off answer")
	}
	c, _, typed, done := parseColorReplies(in, true)
	if done || c.Known() || !bytes.Equal(typed, in) {
		t.Fatalf("done %v, typed %q, colours %+v", done, typed, c)
	}
}

// Components of 1 to 4 hex digits scale to 8 bits as XParseColor does;
// anything else is not a colour.
func TestColourComponentsScaleAsXParseColorDoes(t *testing.T) {
	for spec, want := range map[string]screen.Color{
		"rgb:f/0/8":          screen.RGB(0xff, 0, 0x88),
		"rgb:ff/00/80":       screen.RGB(0xff, 0, 0x80),
		"rgb:fff/000/800":    screen.RGB(0xff, 0, 0x80),
		"rgb:FFFF/0000/8080": screen.RGB(0xff, 0, 0x80),
		"rgb:1e1e/1e1e/1e1e": screen.RGB(0x1e, 0x1e, 0x1e),
	} {
		if got, ok := parseRGB([]byte(spec)); !ok || got != want {
			t.Errorf("%s: %#x, %v", spec, got, ok)
		}
	}
	for _, spec := range []string{"rgb:fffff/0/0", "rgb:/0/0", "rgb:0/0", "rgb:0/0/0/0", "rgba:0/0/0/0", "#ffffff", "rgb:g/0/0"} {
		if _, ok := parseRGB([]byte(spec)); ok {
			t.Errorf("%s was taken as a colour", spec)
		}
	}
}

// Only the first answer for a colour counts, and an index outside 0..15,
// or an OSC that is not an answer, sets nothing.
func TestOnlyTheFirstAnswerOfTheSixteenCounts(t *testing.T) {
	in := "\x1b]4;1;rgb:ff/00/00\x1b\\\x1b]4;1;rgb:00/ff/00\x1b\\\x1b]4;16;rgb:00/00/ff\x1b\\\x1b]4;01;rgb:00/00/ff\x1b\\\x1b]13;rgb:ff/ff/ff\x1b\\\x1b[?62c"
	c, _, _, done := parseColorReplies([]byte(in), false)
	want := screen.Colors{}
	want.Palette[1] = screen.RGB(0xff, 0, 0)
	if !done || c != want {
		t.Fatalf("done %v, colours %+v", done, c)
	}
}

// The query asks for all 19 colours, one sequence each, then the kitty
// keyboard flags, then the program-status probe, and DA1 last.
func TestTheQueryAsksForNineteenColoursTheKittyFlagsProgramStatusThenDA1(t *testing.T) {
	q := string(colorQuery)
	if strings.Count(q, "\x1b]") != 20 || !strings.HasSuffix(q, "\x1b[c") ||
		!strings.HasSuffix(q, "\x1b[?u\x1b]7501;?\x1b\\\x1b[c") ||
		!strings.Contains(q, "\x1b]4;15;?\x1b\\") || !strings.HasPrefix(q, "\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b]12;?\x1b\\") {
		t.Fatalf("query %q", q)
	}
}

// The parser of the terminal's answers is fuzzed (AGENTS.md), against two
// invariants: on any input, the typed bytes are a subsequence of it and
// every colour is RGB or not known; and keys typed around a terminal's
// answers for any colours come back exactly, with exactly those colours.
func FuzzParseColorReplies(f *testing.F) {
	f.Add([]byte(answers(sample(), "\x1b\\")), []byte("ls"), []byte{1, 2, 3})
	f.Add([]byte("\x1b]11;rgb:ffff/ffff/ffff\x07\x1b[A\x1b[?62c"), []byte("\x1b"), []byte{})
	f.Add([]byte("\x1b]4;15;rgb:f/f/f\x1b\\\x1b[?1;2c"), []byte("\x1b[B"), []byte{0xff, 0, 0x80})
	f.Add([]byte("\x1b[?0u\x1b]7501;?:states=idle\x1b\\\x1b[?62c"), []byte("q"), []byte{1})
	f.Fuzz(func(t *testing.T, b, keys, rgb []byte) {
		for _, final := range []bool{false, true} {
			c, _, typed, done := parseColorReplies(b, final)
			if !subsequence(typed, b) {
				t.Fatalf("typed %q is not within %q", typed, b)
			}
			for _, col := range append([]screen.Color{c.Foreground, c.Background, c.Cursor}, c.Palette[:]...) {
				if col != screen.DefaultColor && !isRGB(col) {
					t.Fatalf("colours %+v", c)
				}
			}
			if done && !bytes.Contains(b, []byte("c")) {
				t.Fatalf("done without a DA1 answer in %q", b)
			}
		}
		// Keys with no ESC, which never start a sequence, before the
		// answers to colours made from rgb, and after the DA1 answer.
		keys = bytes.ReplaceAll(keys, []byte{0x1b}, nil)
		var want screen.Colors
		all := []*screen.Color{&want.Foreground, &want.Background, &want.Cursor}
		for i := range want.Palette {
			all = append(all, &want.Palette[i])
		}
		for i := 0; i+2 < len(rgb) && i/3 < len(all); i += 3 {
			*all[i/3] = screen.RGB(rgb[i], rgb[i+1], rgb[i+2])
		}
		in := append(append(append([]byte{}, keys...), answers(want, "\x1b\\")...), keys...)
		c, _, typed, done := parseColorReplies(in, false)
		if !done || c != want || !bytes.Equal(typed, append(append([]byte{}, keys...), keys...)) {
			t.Fatalf("%q: done %v, typed %q, colours %+v, want %+v", in, done, typed, c, want)
		}
	})
}

func isRGB(c screen.Color) bool { _, _, _, ok := c.IsRGB(); return ok }

// subsequence says whether every byte of a appears in b, in order.
func subsequence(a, b []byte) bool {
	for _, c := range a {
		i := bytes.IndexByte(b, c)
		if i < 0 {
			return false
		}
		b = b[i+1:]
	}
	return true
}

// A terminal with kitty keys answers CSI ? flags u before DA1; one
// without answers only DA1, so no wait decides it (G17).
func TestAKittyAnswerBeforeDA1SaysTheTerminalHasKittyKeys(t *testing.T) {
	c, f, typed, done := parseColorReplies([]byte("x\x1b[?0u\x1b[?62c"), false)
	if !done || !f.kitty || f.status || string(typed) != "x" || c.Known() {
		t.Fatalf("done %v, found %+v, typed %q", done, f, typed)
	}
	_, f, _, done = parseColorReplies([]byte("\x1b[?62c"), false)
	if !done || f.kitty {
		t.Fatalf("only DA1: done %v, found %+v", done, f)
	}
	if _, _, _, done := parseColorReplies([]byte("\x1b[?1"), false); done {
		t.Fatal("a cut-off kitty answer is done")
	}
}

// A terminal that takes program status answers the probe before DA1,
// with or without revision 0.4's lists; one without answers only DA1, so
// no wait decides it (bootstrap.md §6.2.1).
func TestAProgramStatusAnswerBeforeDA1SaysTheTerminalTakesIt(t *testing.T) {
	for _, in := range []string{
		"\x1b]7501;?\x1b\\\x1b[?62c",
		"\x1b]7501;?\a\x1b[?62c",
		"\x1b]7501; ? :states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\\x1b[?62c",
		"x\x1b]11;rgb:0/0/0\x1b\\\x1b[?0u\x1b]7501;?\x1b\\y\x1b[?62c",
	} {
		_, f, typed, done := parseColorReplies([]byte(in), false)
		if !done || !f.status || strings.ContainsAny(string(typed), "\x1b7") {
			t.Errorf("%q: done %v, found %+v, typed %q", in, done, f, typed)
		}
	}
	for _, in := range []string{
		"\x1b[?62c",
		"\x1b]7501;state=working\x1b\\\x1b[?62c",
		"\x1b]7501;?x\x1b\\\x1b[?62c",
		"\x1b]750;?\x1b\\\x1b[?62c",
	} {
		if _, f, _, done := parseColorReplies([]byte(in), false); !done || f.status {
			t.Errorf("%q: done %v, found %+v", in, done, f)
		}
	}
	// Cut off, it waits for the rest.
	if _, _, _, done := parseColorReplies([]byte("\x1b]7501;?"), false); done {
		t.Fatal("a cut-off answer is done")
	}
}
