package termkeys

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/keys"
)

const testLimit = 16 << 10

// translate runs reads through one Translator and joins what it sends.
func translate(t *testing.T, f keys.KittyFlags, reads ...string) string {
	t.Helper()
	var tr Translator
	var out []byte
	for _, r := range reads {
		b := []byte(r)
		for len(b) > 0 {
			o, n := tr.Translate(b, f, testLimit)
			if n == 0 {
				t.Fatalf("no progress on %q", b)
			}
			out = append(out, o...)
			b = b[n:]
		}
	}
	return string(out)
}

func TestWithDisambiguateTheKeysThatLegacyBytesConfuseGetKittyCodes(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"Esc alone", "\x1b", "\x1b[27u"},
		{"Alt+x", "\x1bx", "\x1b[120;3u"},
		{"Alt+Shift+x", "\x1bX", "\x1b[120;4u"},
		{"Ctrl+c", "\x03", "\x1b[99;5u"},
		{"Ctrl+h, as BS reads today", "\x08", "\x1b[104;5u"},
		{"Ctrl+Space", "\x00", "\x1b[32;5u"},
		{"Alt+Backspace", "\x1b\x7f", "\x1b[127;3u"},
		{"Alt+Enter", "\x1b\r", "\x1b[13;3u"},
		{"Alt+Esc", "\x1b\x1b", "\x1b[27;3u"},
		{"Shift+Tab", "\x1b[Z", "\x1b[9;2u"},
		{"Ctrl+Up", "\x1b[1;5A", "\x1b[1;5A"},
		{"F5", "\x1b[15~", "\x1b[15~"},
		{"Ctrl+F5", "\x1b[15;5~", "\x1b[15;5~"},
		{"Up in DECCKM", "\x1bOA", "\x1b[A"},
		{"F1", "\x1bOP", "\x1b[P"},
		{"Alt+[ at the end of a read", "\x1b[", "\x1b[91;3u"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := translate(t, keys.Disambiguate, tc.in); got != tc.want {
				t.Errorf("%q gave %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWithDisambiguateTextEnterTabAndBackspaceStayAsTheyAre(t *testing.T) {
	in := "héllo wörld\r\t\x7f漢"
	if got := translate(t, keys.Disambiguate, in); got != in {
		t.Errorf("got %q, want %q", got, in)
	}
}

func TestEscThenAKeyInTwoReadsIsTheEscKeyThenTheKey(t *testing.T) {
	if got, want := translate(t, keys.Disambiguate, "\x1b", "x"), "\x1b[27ux"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEscThenASequenceInOneReadIsTheEscKeyThenTheSequence(t *testing.T) {
	if got, want := translate(t, keys.Disambiguate, "\x1b\x1b[A"), "\x1b[27u\x1b[A"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWithReportAllKeysTextKeysAreCodesToo(t *testing.T) {
	f := keys.Disambiguate | keys.ReportAllKeys
	for _, tc := range []struct{ in, want string }{
		{"a", "\x1b[97u"},
		{"A", "\x1b[97;2u"},
		{"\r", "\x1b[13u"},
		{" ", "\x1b[32u"},
	} {
		if got := translate(t, f, tc.in); got != tc.want {
			t.Errorf("%q gave %q, want %q", tc.in, got, tc.want)
		}
	}
	all := f | keys.ReportAlternates | keys.ReportText
	if got, want := translate(t, all, "A"), "\x1b[97:65;2;65u"; got != want {
		t.Errorf("A with every flag gave %q, want %q", got, want)
	}
}

func TestMouseAndFocusReportsGoThroughAsTheyCame(t *testing.T) {
	for _, in := range []string{
		"\x1b[<0;10;5M", "\x1b[<0;10;5m", "\x1b[M !!", "\x1b[I", "\x1b[O",
		"\x1b[?1;2c", "\x1b[1;2;3;4X",
	} {
		if got := translate(t, keys.Disambiguate|keys.ReportAllKeys, in); got != in {
			t.Errorf("%q gave %q", in, got)
		}
	}
}

func TestPastedTextGoesThroughAsItCame(t *testing.T) {
	f := keys.Disambiguate | keys.ReportAllKeys
	paste := "\x1b[200~a\x1bb\x03\r\x1b[201~"
	if got, want := translate(t, f, paste+"a"), paste+"\x1b[97u"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// The end marker cut in two by the reads.
	got := translate(t, f, "\x1b[200~x\x1b[2", "01~a")
	if want := "\x1b[200~x\x1b[201~\x1b[97u"; got != want {
		t.Errorf("a cut marker gave %q, want %q", got, want)
	}
}

func TestACSICutOffAtTheEndOfAReadGoesThroughAsItCame(t *testing.T) {
	if got, want := translate(t, keys.Disambiguate, "a\x1b[1;5"), "a\x1b[1;5"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestOneCallSendsAtMostTheLimit(t *testing.T) {
	f := keys.KittyFlags(31)
	in := bytes.Repeat([]byte{0x01}, testLimit)
	var tr Translator
	out, n := tr.Translate(in, f, testLimit)
	if len(out) > testLimit {
		t.Fatalf("sent %d bytes, more than %d", len(out), testLimit)
	}
	if n == 0 || n == len(in) {
		t.Fatalf("took %d of %d bytes; want some but not all", n, len(in))
	}
	if !bytes.Equal(out, bytes.Repeat(out[:len(out)/n], n)) {
		t.Errorf("the part sent is not whole keys")
	}
}

func TestWithNoFlagsTheBytesGoThroughAsTheyCame(t *testing.T) {
	in := "\x1bx\x1b\x03\x1b[<0;1;1M\x1b[1;5A\xff\xfe\x1b[200~\x1b\x1b[201~é"
	if got := translate(t, 0, in); got != in {
		t.Errorf("got %q, want %q", got, in)
	}
}

// everyMod is each combination of Shift, Alt and Ctrl.
var everyMod = func() []keys.Mod {
	var m []keys.Mod
	for i := range 8 {
		m = append(m, keys.Mod(i))
	}
	return m
}()

func TestEveryKeyXtermSendsDecodesAsOneEventWithTheSameBytes(t *testing.T) {
	check := func(name string, enc []byte) {
		if len(enc) == 0 {
			return
		}
		ev := next(enc)
		if ev.n != len(enc) {
			t.Errorf("%s %q: decoded %d of %d bytes", name, enc, ev.n, len(enc))
			return
		}
		if ev.kind == raw {
			t.Errorf("%s %q: decoded as raw bytes", name, enc)
			return
		}
		if got := legacy(ev); !bytes.Equal(got, enc) {
			t.Errorf("%s %q: decoded to a key that sends %q", name, enc, got)
		}
	}
	for k := keys.Enter; k <= keys.F12; k++ {
		for _, m := range everyMod {
			for _, app := range []bool{false, true} {
				check(fmt.Sprintf("key %d mod %d app %v", k, m, app), keys.Named(k, m, keys.Modes{AppCursor: app}))
			}
		}
	}
	for r := rune(0x20); r < 0x7f; r++ {
		for _, m := range everyMod {
			c := keys.CharKey{Code: r}
			check(fmt.Sprintf("char %q mod %d", r, m), keys.KittyChar(c, m, keys.Press, keys.Modes{}))
		}
	}
}

func TestLegacyGivesTheTextAKittyKeyTypes(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"\x1b[97u", "a"},
		{"\x1b[97;2u", "A"},
		{"\x1b[49:33;2u", "!"},
		{"\x1b[49;2u", "\x1b[49;2u"},
		{"\x1b[97;65u", "\x1b[97;65u"},
		{"\x1b[97;1:3u", ""},
		{"\x1b[97;1:2u", "a"},
		{"\x1b[97;;97u", "a"},
		{"\x1b[0;;104:105u", "hi"},
		{"\x1b[127u", "\x7f"},
		{"\x1b[127;1:3u", ""},
		{"\x1b[D", "\x1b[D"},
		{"\x1b[1;1:3D", ""},
		{"\x1b[1;5D", "\x1b[1;5D"},
		{"\x1b[97;5u", "\x1b[97;5u"},
		{"\x1b[27u", "\x1b[27u"},
		{"\x1b[57399u", "\x1b[57399u"},
		{"plain\r", "plain\r"},
		{"\x1b[<0;1;1M", "\x1b[<0;1;1M"},
		{"x\x1b[97", "x\x1b[97"},
	} {
		if got := string(Legacy([]byte(tc.in))); got != tc.want {
			t.Errorf("Legacy(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLegacyOfAKittyRunOfTextIsTheText(t *testing.T) {
	f := keys.Disambiguate | keys.ReportAllKeys | keys.ReportEvents
	var b strings.Builder
	for _, r := range "Hello" {
		c := keys.CharKey{Code: r}
		var m keys.Mod
		if r >= 'A' && r <= 'Z' {
			c = keys.CharKey{Code: r + 'a' - 'A', Shifted: r}
			m = keys.Shift
		}
		b.Write(keys.KittyChar(c, m, keys.Press, keys.Modes{Kitty: f}))
		b.Write(keys.KittyChar(c, m, keys.Release, keys.Modes{Kitty: f}))
	}
	if got := string(Legacy([]byte(b.String()))); got != "Hello" {
		t.Errorf("got %q from %q", got, b.String())
	}
}
