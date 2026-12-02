package termkeys

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/keys"
)

const esc = 0x1b

// kind is what one decoded event is.
type kind uint8

const (
	// raw bytes go through as they came: a sequence that is not a key
	// the decoder knows, such as a mouse report or a focus event.
	raw kind = iota
	named
	char
)

// event is one decoded piece of input: a key, or raw bytes.
type event struct {
	kind kind
	key  keys.Key
	char keys.CharKey
	mod  keys.Mod
	// ss3 is a cursor key in its SS3 form, which the local terminal
	// sends while the program has DECCKM on.
	ss3 bool
	// n is how many input bytes the event is.
	n int
	// pasteStart is the start marker of a bracketed paste (CSI 200 ~).
	pasteStart bool
}

// rawEvent is n bytes that go through as they came.
func rawEvent(n int) event { return event{kind: raw, n: n} }

// next decodes the first event of b, which is not empty. A key is kept
// only if xterm's encoding of it is exactly the bytes it came from;
// otherwise the same bytes are raw. This keeps the decoder from reading
// a key into bytes that mean something else.
func next(b []byte) event {
	ev := candidate(b)
	if ev.kind != raw && !bytes.Equal(legacy(ev), b[:ev.n]) {
		return rawEvent(ev.n)
	}
	return ev
}

// legacy is xterm's bytes for a key event: what internal/gui/keys sends
// with no kitty flags. A key that types text gives nil there, because
// moseygui sends text from its input method; here the text is the bytes.
func legacy(ev event) []byte {
	var out []byte
	switch ev.kind {
	case named:
		out = keys.KittyNamed(ev.key, ev.mod, keys.Press, keys.Modes{AppCursor: ev.ss3})
		if out == nil && ev.key == keys.Space && ev.mod == 0 {
			out = []byte{' '}
		}
	case char:
		out = keys.KittyChar(ev.char, ev.mod, keys.Press, keys.Modes{})
		if out == nil && ev.mod&^keys.Shift == 0 {
			out = utf8.AppendRune(nil, typed(ev.char, ev.mod))
		}
	}
	return out
}

// typed is the character a character key types under m's Shift.
func typed(c keys.CharKey, m keys.Mod) rune {
	if m&keys.Shift != 0 && c.Shifted != 0 {
		return c.Shifted
	}
	return c.Code
}

// candidate reads b as the key it looks like, before the check in next.
func candidate(b []byte) event {
	if b[0] != esc {
		return single(b)
	}
	if len(b) == 1 {
		// An Esc at the end of a read is the Esc key (G17).
		return event{kind: named, key: keys.Escape, n: 1}
	}
	switch b[1] {
	case '[':
		ev, ok, cut := csi(b)
		if ok {
			return ev
		}
		if cut && len(b) > 2 {
			// A CSI cut off at the end of the read: no key ends that
			// way, so it goes through as it came. ESC [ alone is
			// Alt+[, below.
			return rawEvent(len(b))
		}
	case 'O':
		if len(b) >= 3 {
			return ss3(b[2])
		}
	case esc:
		if len(b) > 2 && (b[2] == '[' || b[2] == 'O') {
			// The Esc key, then a sequence in the same read.
			return event{kind: named, key: keys.Escape, n: 1}
		}
		return event{kind: named, key: keys.Escape, mod: keys.Alt, n: 2}
	}
	// Esc and a key in the same read: Alt with that key (G17).
	k := single(b[1:])
	if k.kind == raw {
		return event{kind: named, key: keys.Escape, n: 1}
	}
	k.mod |= keys.Alt
	k.n++
	return k
}

// single reads one key that does not start with Esc: a C0 control code,
// DEL, Space or one character.
func single(b []byte) event {
	c := b[0]
	switch {
	case c == '\r':
		return event{kind: named, key: keys.Enter, n: 1}
	case c == '\t':
		return event{kind: named, key: keys.Tab, n: 1}
	case c == 0x7f:
		return event{kind: named, key: keys.Backspace, n: 1}
	case c == ' ':
		return event{kind: named, key: keys.Space, n: 1}
	case c == 0:
		// Ctrl+Space, which also stands for Ctrl+@ and Ctrl+2.
		return event{kind: named, key: keys.Space, mod: keys.Ctrl, n: 1}
	case c < 0x20:
		// Ctrl with a letter or one of [ \ ] ^ _: BS is Ctrl+H, LF is
		// Ctrl+J. That is what the program reads the byte as today, so a
		// key keeps its meaning when the program asks for kitty codes.
		// (Esc does not come here.)
		r := rune(c) + '@'
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return event{kind: char, char: keys.CharKey{Code: r}, mod: keys.Ctrl, n: 1}
	}
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError && n <= 1 || r >= 0x80 && r <= 0x9f {
		return rawEvent(1)
	}
	if lower := unicode.ToLower(r); lower != r && unicode.ToUpper(lower) == r {
		// An upper-case letter is Shift with the letter key. The
		// program cannot tell it from Caps Lock: the bytes do not say.
		return event{kind: char, char: keys.CharKey{Code: lower, Shifted: r}, mod: keys.Shift, n: n}
	}
	return event{kind: char, char: keys.CharKey{Code: r}, n: n}
}

// ss3 reads ESC O and its final byte: a cursor key in DECCKM, Home and
// End, or F1 to F4.
func ss3(f byte) event {
	for k, kf := range finals {
		if kf == f {
			return event{kind: named, key: k, ss3: true, n: 3}
		}
	}
	return rawEvent(3)
}

// finals is the final byte of the keys that xterm sends as CSI x or SS3
// x, with CSI 1;m x for a modifier.
var finals = map[keys.Key]byte{
	keys.Up: 'A', keys.Down: 'B', keys.Right: 'C', keys.Left: 'D',
	keys.Home: 'H', keys.End: 'F',
	keys.F1: 'P', keys.F2: 'Q', keys.F3: 'R', keys.F4: 'S',
}

// tildes is the number of the keys that xterm sends as CSI n ~.
var tildes = map[int]keys.Key{
	2: keys.Insert, 3: keys.Delete, 5: keys.PageUp, 6: keys.PageDown,
	15: keys.F5, 17: keys.F6, 18: keys.F7, 19: keys.F8, 20: keys.F9,
	21: keys.F10, 23: keys.F11, 24: keys.F12,
}

// The bracketed-paste markers (xterm mode 2004).
var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

// csi reads a complete CSI at the start of b: parameters 0x30–0x3F,
// intermediates 0x20–0x2F and a final byte 0x40–0x7E. It is not ok if
// the CSI has a byte outside those ranges, or if it is cut off at the end
// of b, which cut says.
func csi(b []byte) (ev event, ok, cut bool) {
	j := 2
	for j < len(b) && b[j] >= 0x30 && b[j] <= 0x3f {
		j++
	}
	params := b[2:j]
	for j < len(b) && b[j] >= 0x20 && b[j] <= 0x2f {
		j++
	}
	if j >= len(b) {
		return event{}, false, true
	}
	if b[j] < 0x40 || b[j] > 0x7e {
		return event{}, false, false
	}
	f, n := b[j], j+1
	if n != 2+len(params)+1 {
		// Intermediates: no key has them.
		return rawEvent(n), true, false
	}
	switch {
	case f == 'M' && len(params) == 0:
		// An X10 mouse report: three raw bytes follow.
		return rawEvent(min(n+3, len(b))), true, false
	case bytes.HasPrefix(b, pasteStart):
		return event{kind: raw, n: n, pasteStart: true}, true, false
	case f == 'Z' && len(params) == 0:
		return event{kind: named, key: keys.Tab, mod: keys.Shift, n: n}, true, false
	case f == '~':
		num, mod, ok := numMod(params)
		if k, known := tildes[num]; ok && known {
			return event{kind: named, key: k, mod: mod, n: n}, true, false
		}
	default:
		for k, kf := range finals {
			if kf != f {
				continue
			}
			if len(params) == 0 {
				return event{kind: named, key: k, n: n}, true, false
			}
			if num, mod, ok := numMod(params); ok && num == 1 && mod != 0 {
				return event{kind: named, key: k, mod: mod, n: n}, true, false
			}
		}
	}
	return rawEvent(n), true, false
}

// numMod reads "n" or "n;m" with xterm's modifier parameter m = 1 +
// (Shift 1 | Alt 2 | Ctrl 4). Leading zeros and other forms are left to
// next's check, which refuses them.
func numMod(p []byte) (num int, mod keys.Mod, ok bool) {
	a, m, two := bytes.Cut(p, []byte{';'})
	num, ok = smallInt(a)
	if !ok || !two {
		return num, 0, ok
	}
	v, ok := smallInt(m)
	if !ok || v < 2 || v > 8 {
		return 0, 0, false
	}
	return num, keys.Mod(v - 1), true
}

// smallInt reads 1 to 3 decimal digits.
func smallInt(b []byte) (int, bool) {
	if len(b) == 0 || len(b) > 3 {
		return 0, false
	}
	v := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}
