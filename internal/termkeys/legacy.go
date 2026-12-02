package termkeys

import (
	"bytes"
	"unicode"
	"unicode/utf8"
)

// The kitty protocol's modifier bits, one less than the modifier
// parameter (kitty's keyboard-protocol document, "Modifiers").
const (
	kShift = 1 << iota
	kAlt
	kCtrl
	kSuper
	kHyper
	kMeta
	kCapsLock
	kNumLock
)

// The kitty protocol's event types ("Event types").
const kRelease = 3

// Legacy is one read from a terminal that sends kitty codes, as
// prediction can read it (D12, prediction.md §5): the text that a key
// types, Backspace, and the plain Left and Right keys, in xterm's bytes.
// A key release types nothing, so it is left out. Everything else is
// kept as it came, and prediction treats it as a key it does not
// foresee. That is what it does with the same keys in xterm's bytes.
//
// The result is never longer than b. Bytes with no Esc are b as it is.
// Legacy takes the text from the codes: the text field, the key, or the
// shifted key. The one guess is that Shift with a letter types its upper
// case when the codes do not say. Nothing guesses Caps Lock.
func Legacy(b []byte) []byte {
	if bytes.IndexByte(b, esc) < 0 {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if b[i] != esc || i+1 >= len(b) || b[i+1] != '[' {
			out = append(out, b[i])
			i++
			continue
		}
		n, keyBytes, ok := kittyKey(b[i:])
		if !ok {
			out = append(out, b[i])
			i++
			continue
		}
		out = append(out, keyBytes...)
		i += n
	}
	return out
}

// kittyKey reads a CSI at the start of b (ESC [ is there). It is not ok
// if the CSI is cut off or malformed. Otherwise n is its length, and
// keyBytes what prediction gets for it: the legacy bytes if Legacy knows
// the key, nothing for a release, or the CSI as it came.
func kittyKey(b []byte) (n int, keyBytes []byte, ok bool) {
	j := 2
	for j < len(b) && b[j] >= 0x30 && b[j] <= 0x3f {
		j++
	}
	params := b[2:j]
	for j < len(b) && b[j] >= 0x20 && b[j] <= 0x2f {
		j++
	}
	if j >= len(b) || b[j] < 0x40 || b[j] > 0x7e {
		return 0, nil, false
	}
	n = j + 1
	seq := b[:n]
	if n != 2+len(params)+1 {
		return n, seq, true
	}
	f := b[j]
	fields := bytes.Split(params, []byte{';'})
	if len(fields) > 3 {
		return n, seq, true
	}
	field := func(i int) [][]byte {
		if i >= len(fields) {
			return nil
		}
		return bytes.Split(fields[i], []byte{':'})
	}
	key, mods, text := field(0), field(1), field(2)
	mod, okMod := number(at(mods, 0), 1)
	event, okEvent := number(at(mods, 1), 1)
	if !okMod || !okEvent || mod < 1 || mod > 256 || event < 1 || event > 3 {
		return n, seq, true
	}
	if event == kRelease {
		return n, nil, true
	}
	bits := mod - 1
	if bits&(kAlt|kCtrl|kSuper|kHyper|kMeta) != 0 {
		return n, seq, true
	}
	code, okCode := number(at(key, 0), 1)
	if !okCode || len(key) > 3 {
		return n, seq, true
	}
	switch f {
	case 'C', 'D':
		if code == 1 && bits&kShift == 0 && len(text) == 0 {
			return n, []byte{esc, '[', f}, true
		}
	case 'u':
		if code == 127 && bits&kShift == 0 && len(text) == 0 {
			return n, []byte{0x7f}, true
		}
		if t, ok := typedText(code, at(key, 1), bits, text); ok {
			return n, t, true
		}
	}
	return n, seq, true
}

// typedText is the text a key event of the 'u' form types, in UTF-8, if
// its codes say it: the text field, or else the key's character with no
// Shift, or its shifted character with Shift. Caps Lock changes the
// case of a letter in a way the codes do not say, so with it only the
// text field counts.
func typedText(code int, shifted []byte, bits int, text [][]byte) ([]byte, bool) {
	if len(text) > 0 {
		var out []byte
		for _, cp := range text {
			r, ok := number(cp, -1)
			if !ok || !printable(r) {
				return nil, false
			}
			out = utf8.AppendRune(out, rune(r))
		}
		return out, true
	}
	if bits&kCapsLock != 0 || !printable(code) || code >= 57344 && code <= 63743 {
		// The protocol's functional keys are in the private-use area
		// ("Functional key definitions").
		return nil, false
	}
	if bits&kShift == 0 {
		return utf8.AppendRune(nil, rune(code)), true
	}
	if s, ok := number(shifted, -1); ok && printable(s) {
		return utf8.AppendRune(nil, rune(s)), true
	}
	if len(shifted) == 0 {
		// Without the shifted key (ReportAlternates), Shift with a
		// letter is taken to type its upper case, as on nearly every
		// layout. A wrong guess costs one prediction, which the
		// server's screen corrects (prediction.md §7).
		if up := unicode.ToUpper(rune(code)); up != rune(code) && unicode.ToLower(up) == rune(code) {
			return utf8.AppendRune(nil, up), true
		}
	}
	return nil, false
}

// printable is a code point that types itself: not a control code, not
// a surrogate, and in Unicode's range.
func printable(r int) bool {
	return r >= 0x20 && !(r >= 0x7f && r <= 0x9f) && r <= utf8.MaxRune && utf8.ValidRune(rune(r))
}

// at is the i-th part of a field, or nil.
func at(parts [][]byte, i int) []byte {
	if i >= len(parts) {
		return nil
	}
	return parts[i]
}

// number reads 1 to 7 decimal digits, or gives def for none. A def of
// -1 makes none not ok.
func number(b []byte, def int) (int, bool) {
	if len(b) == 0 {
		return def, def >= 0
	}
	if len(b) > 7 {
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
