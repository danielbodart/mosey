package termkeys

import (
	"bytes"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/keys"
)

var translateSeeds = []string{
	"", "a", "\x1b", "\x1bx", "\x1b\x1b[A", "\x03\x08\x00\r\t\x7f",
	"\x1b[1;5A", "\x1bOA", "\x1b[15;5~", "\x1b[Z", "\x1b[<0;1;1M", "\x1b[M !!",
	"\x1b[200~a\x1b[A\x1b[201~b", "\x1b[200~x\x1b[2", "héllo", "\xff\x1b\xc3",
	"\x1b[", "\x1bO", "\x1b[1;5", "\x1b[999;9~", "\x1b[01;5A",
}

// FuzzTranslate holds the decoder to its rules for any read, cut at any
// place, under any flags: it never panics and always makes progress; one
// call sends at most its limit; with flags 0 it sends the bytes as they
// came; and every key it decodes is one whose xterm bytes are exactly the
// bytes it read (the agreement with internal/gui/keys).
func FuzzTranslate(f *testing.F) {
	for _, s := range translateSeeds {
		f.Add([]byte(s), uint8(0), uint8(MinMax))
		f.Add([]byte(s), uint8(1), uint8(255))
		f.Add([]byte(s), uint8(31), uint8(MinMax))
	}
	f.Fuzz(func(t *testing.T, in []byte, flags, limit uint8) {
		fl := keys.KittyFlags(flags & 31)
		lim := max(int(limit), MinMax)
		for i := 0; i < len(in); {
			ev := next(in[i:])
			if ev.n <= 0 || ev.n > len(in)-i {
				t.Fatalf("event of %d bytes at %d of %d", ev.n, i, len(in))
			}
			if ev.kind != raw && !bytes.Equal(legacy(ev), in[i:i+ev.n]) {
				t.Fatalf("decoded %q as a key that sends %q", in[i:i+ev.n], legacy(ev))
			}
			i += ev.n
		}
		var plain, kitty Translator
		var got []byte
		for b := in; len(b) > 0; {
			out, n := plain.Translate(b, 0, lim)
			if n <= 0 || n > len(b) || len(out) > lim {
				t.Fatalf("flags 0: took %d of %d bytes, sent %d over a limit of %d", n, len(b), len(out), lim)
			}
			got = append(got, out...)
			b = b[n:]
		}
		if !bytes.Equal(got, in) {
			t.Fatalf("flags 0 changed %q to %q", in, got)
		}
		for b := in; len(b) > 0; {
			out, n := kitty.Translate(b, fl, lim)
			if n <= 0 || n > len(b) || len(out) > lim {
				t.Fatalf("flags %d: took %d of %d bytes, sent %d over a limit of %d", fl, n, len(b), len(out), lim)
			}
			b = b[n:]
		}
		if plain != kitty {
			t.Fatalf("the paste state depends on the flags: %+v and %+v", plain, kitty)
		}
	})
}

// FuzzLegacy holds prediction's view of a kitty terminal's read to its
// rules: it never panics, is never longer than the read, leaves a read
// with no Esc as it is, and for a character key that internal/gui/keys
// encodes, gives either the codes as they came, nothing for a release,
// or exactly the text the key types.
func FuzzLegacy(f *testing.F) {
	for _, s := range []string{"", "a", "\x1b[97u", "\x1b[97;2u", "\x1b[0;;104:105u", "\x1b[97;1:3u", "\x1b[D", "\x1b[1;5D", "\x1b["} {
		f.Add([]byte(s), int32('a'), int32(0), uint8(0), uint8(9), uint8(0))
	}
	f.Fuzz(func(t *testing.T, in []byte, code, shifted int32, mod, flags, event uint8) {
		out := Legacy(in)
		if len(out) > len(in) {
			t.Fatalf("Legacy(%q) = %q is longer", in, out)
		}
		if bytes.IndexByte(in, esc) < 0 && !bytes.Equal(out, in) {
			t.Fatalf("Legacy(%q) = %q changed bytes with no Esc", in, out)
		}

		c := keys.CharKey{Code: rune(code), Shifted: rune(shifted)}
		m := keys.Mod(mod) & (keys.Shift | keys.Alt | keys.Ctrl | keys.Super | keys.CapsLock | keys.NumLock)
		e := keys.Event(event % 3)
		fl := keys.KittyFlags(flags&31) | keys.ReportAllKeys
		enc := keys.KittyChar(c, m, e, keys.Modes{Kitty: fl})
		if len(enc) == 0 {
			return
		}
		got := Legacy(enc)
		switch {
		case bytes.Equal(got, enc):
		case len(got) == 0:
			if e != keys.Release {
				t.Fatalf("%q, not a release, gave nothing", enc)
			}
		default:
			if e == keys.Release || m&(keys.Alt|keys.Ctrl|keys.Super) != 0 {
				t.Fatalf("%q (event %d, mods %d) typed %q", enc, e, m, got)
			}
			if m&keys.Shift != 0 && (fl&(keys.ReportAlternates|keys.ReportText) == 0 || !printable(int(c.Shifted)) || c.Shifted == c.Code) {
				// The codes do not carry the shifted key: Legacy may
				// guess a letter's upper case.
				return
			}
			want := typedBy(c, m)
			if want == 0 {
				return
			}
			if !bytes.Equal(got, utf8.AppendRune(nil, want)) {
				t.Fatalf("%q typed %q, want %q", enc, got, string(want))
			}
		}
	})
}

// typedBy is the text a character key types under m, as far as the key
// says it: Caps Lock is left to the encoder's text field.
func typedBy(c keys.CharKey, m keys.Mod) rune {
	if m&keys.CapsLock != 0 {
		return 0
	}
	if m&keys.Shift != 0 {
		return c.Shifted
	}
	return c.Code
}
