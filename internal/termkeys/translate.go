package termkeys

import "github.com/danielbodart/mosey/internal/gui/keys"

// MinMax is the smallest max that Translate takes: more than the longest
// encoding of one key event, so each call makes progress [derived: a
// CharKey with every flag is at most CSI, three 7-digit numbers, a
// 3-digit modifier, a 7-digit text and five separators, under 40 bytes].
const MinMax = 64

// Translator turns the xterm bytes of a local terminal without kitty
// support into the codes that the program's kitty flags ask for (G17
// (3)). It keeps one fact from read to read: whether a bracketed paste is
// open. Text in a paste is text, not keys, so it goes through as it came,
// as a kitty terminal sends it. The zero value is ready to use. It is not
// safe for concurrent use.
type Translator struct {
	inPaste bool
	// endMatch is how many bytes of the paste's end marker the last read
	// ended with, for a marker that two reads cut in two.
	endMatch int
	// rawLeft is how many bytes of a raw sequence that did not fit in
	// the last call are still to go as they came.
	rawLeft int
}

// Translate is the bytes to send for the first part of one read b under
// the program's flags f, and how many bytes of b that part is. The result
// is at most limit bytes (limit is at least MinMax), so one read stays
// within the input stream's bound (ssp.md §10.1); the caller gives the
// rest of b again. Each call is one read for the Esc rule (G17): an Esc
// at the end of b is the Esc key. With f 0 the result is the bytes of b
// as they came.
//
// The result is a new slice; b is not changed.
func (t *Translator) Translate(b []byte, f keys.KittyFlags, limit int) (out []byte, n int) {
	limit = max(limit, MinMax)
	for n < len(b) {
		if t.rawLeft > 0 {
			k := min(t.rawLeft, len(b)-n, limit-len(out))
			if k == 0 {
				break
			}
			out = append(out, b[n:n+k]...)
			n += k
			t.rawLeft -= k
			continue
		}
		if t.inPaste {
			c := b[n]
			if len(out)+1 > limit {
				break
			}
			out = append(out, c)
			n++
			t.matchEnd(c)
			continue
		}
		ev := next(b[n:])
		enc := b[n : n+ev.n]
		if f != 0 {
			enc = encode(ev, enc, f)
		}
		if len(out)+len(enc) > limit {
			if len(out) > 0 || ev.kind != raw {
				break
			}
			// A raw sequence longer than the limit, such as a long CSI
			// that no key sends: it goes in parts, and stays raw.
			t.rawLeft = ev.n
			continue
		}
		out = append(out, enc...)
		n += ev.n
		if ev.pasteStart {
			t.inPaste, t.endMatch = true, 0
		}
	}
	return out, n
}

// matchEnd follows the paste's end marker byte by byte. The marker has
// Esc only at its start, so a byte that breaks a match starts a new one
// only if it is Esc.
func (t *Translator) matchEnd(c byte) {
	switch {
	case c == pasteEnd[t.endMatch]:
		t.endMatch++
	case c == esc:
		t.endMatch = 1
	default:
		t.endMatch = 0
	}
	if t.endMatch == len(pasteEnd) {
		t.inPaste, t.endMatch = false, 0
	}
}

// encode is the bytes for ev under flags f. A key whose kitty encoding is
// nil types text that the protocol leaves as text, and raw bytes are
// raw: both go as they came.
func encode(ev event, in []byte, f keys.KittyFlags) []byte {
	var out []byte
	modes := keys.Modes{AppCursor: ev.ss3, Kitty: f}
	switch ev.kind {
	case named:
		out = keys.KittyNamed(ev.key, ev.mod, keys.Press, modes)
	case char:
		out = keys.KittyChar(ev.char, ev.mod, keys.Press, modes)
	}
	if out == nil {
		return in
	}
	return out
}
