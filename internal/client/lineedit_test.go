package client

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func edit(t *testing.T, max int, in string) (line, echo string, done bool) {
	t.Helper()
	e := newLineEditor(max)
	out, n, done := e.feed([]byte(in), nil)
	if done && n == 0 || !done && n != len(in) {
		t.Fatalf("%q: took %d bytes, done %v", in, n, done)
	}
	return string(e.line), string(out), done
}

func TestEnterEndsTheLineAndIsNotInIt(t *testing.T) {
	for _, end := range []string{"\r", "\n"} {
		line, echo, done := edit(t, 16, "abc"+end+"rest")
		if line != "abc" || echo != "abc\r\n" || !done {
			t.Errorf("%q: %q %q %v", end, line, echo, done)
		}
	}
	if _, _, done := edit(t, 16, "abc"); done {
		t.Error("a line with no end is done")
	}
}

func TestBackspaceRemovesTheLastCharacter(t *testing.T) {
	for _, bs := range []string{"\b", "\x7f"} {
		line, echo, _ := edit(t, 16, "aé"+bs+"b"+bs+bs+bs)
		if line != "" || echo != "aé\b \bb\b \b\b \b" {
			t.Errorf("%q: %q %q", bs, line, echo)
		}
	}
}

func TestCtrlUClearsTheLine(t *testing.T) {
	line, echo, _ := edit(t, 16, "a😀\x15x")
	if line != "x" || echo != "a😀\b \b\b \bx" {
		t.Errorf("%q %q", line, echo)
	}
}

func TestOtherControlsAreIgnored(t *testing.T) {
	line, echo, _ := edit(t, 16, "a\x00\x03\x1b\tb\u0085c")
	if line != "abc" || echo != "abc" {
		t.Errorf("%q %q", line, echo)
	}
}

func TestACharacterOverTheBoundIsDropped(t *testing.T) {
	line, _, _ := edit(t, 4, "abc€d")
	if line != "abcd" {
		t.Errorf("%q", line)
	}
}

// The editor keeps more than MaxSecret, so a long line still fails in
// readLine instead of being cut to a wrong passphrase.
func TestALineOverMaxSecretStillGivesErrTooLong(t *testing.T) {
	for _, c := range []string{"x", "€", "😀"} {
		e := newLineEditor(promptLineMax)
		e.feed([]byte(strings.Repeat(c, MaxSecret+1)), nil)
		if len(e.line) <= MaxSecret {
			t.Errorf("%q: the editor kept %d bytes", c, len(e.line))
		}
		_, err := readLine(strings.NewReader(string(e.line)+"\n"), MaxSecret)
		if err != errTooLong {
			t.Errorf("%q: %v", c, err)
		}
	}
}

// model is the line editor again, on runes, as the fuzz target's
// reference.
func model(max int, in string) (line string, echo string, n int, done bool) {
	var rs []rune
	var e strings.Builder
	size := 0
	for i, r := range in {
		n = i + utf8.RuneLen(r)
		switch {
		case r == '\r' || r == '\n':
			e.WriteString("\r\n")
			return string(rs), e.String(), n, true
		case r == '\b' || r == 0x7f:
			if len(rs) > 0 {
				size -= utf8.RuneLen(rs[len(rs)-1])
				rs = rs[:len(rs)-1]
				e.WriteString("\b \b")
			}
		case r == 0x15:
			e.WriteString(strings.Repeat("\b \b", len(rs)))
			rs, size = nil, 0
		case unicode.IsControl(r):
		case size+utf8.RuneLen(r) <= max:
			rs = append(rs, r)
			size += utf8.RuneLen(r)
			e.WriteRune(r)
		}
	}
	return string(rs), e.String(), len(in), false
}

func FuzzLineEditor(f *testing.F) {
	f.Add("abc\r", 8, 2)
	f.Add("a😀\x15é\b\x7fxyz\n", 5, 1)
	f.Fuzz(func(t *testing.T, in string, max, cut int) {
		if !utf8.ValidString(in) {
			in = strings.ToValidUTF8(in, "\uFFFD")
		}
		max = int(uint(max) % 64)
		e := newLineEditor(max)
		// Fed in two parts, as two reads of the console give it.
		cut = int(uint(cut) % uint(len(in)+1))
		for cut > 0 && cut < len(in) && !utf8.RuneStart(in[cut]) {
			cut--
		}
		echo, n, done := e.feed([]byte(in[:cut]), nil)
		if !done {
			var m int
			echo, m, done = e.feed([]byte(in[cut:]), echo)
			n += m
		}
		wantLine, wantEcho, wantN, wantDone := model(max, in)
		if string(e.line) != wantLine || string(echo) != wantEcho || n != wantN || done != wantDone {
			t.Fatalf("%q max %d cut %d: %q %q %d %v, want %q %q %d %v",
				in, max, cut, e.line, echo, n, done, wantLine, wantEcho, wantN, wantDone)
		}
		if len(e.line) > max || !utf8.Valid(e.line) {
			t.Fatalf("line %q over %d or not UTF-8", e.line, max)
		}
		e.reset()
		if len(e.line) != 0 || strings.Trim(string(e.line[:cap(e.line)]), "\x00") != "" {
			t.Fatal("reset left bytes")
		}
	})
}
