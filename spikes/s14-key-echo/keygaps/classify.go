package keygaps

// Counts are the classes of the bytes of one read. Each count is a number
// of keys or events, and each event has at least one byte in the read that
// counts it. So the sum of the counts is never more than the read's byte
// count, and PasteBytes is never more than it either.
type Counts struct {
	// Printable is the number of UTF-8 runes at 0x20 or above, other than
	// DEL. A rune is counted in the read that holds its first byte.
	Printable int
	// Enter is the number of CR and LF bytes.
	Enter int
	// Backspace is the number of DEL (0x7f) and BS (0x08) bytes.
	Backspace int
	// Escape is the number of escape sequences (arrow keys, function keys,
	// Alt+key, a lone Esc). Each sequence is one key. A sequence is
	// counted in the read that holds its ESC.
	Escape int
	// Paste is the number of bracketed pastes that start in this read.
	Paste int
	// PasteBytes is the number of bytes of this read that are part of a
	// bracketed paste, its markers included.
	PasteBytes int
	// Other is the number of other control bytes and of bytes that are
	// not valid UTF-8.
	Other int
}

// Sum is the number of keys and events in the read.
func (c Counts) Sum() int {
	return c.Printable + c.Enter + c.Backspace + c.Escape + c.Paste + c.Other
}

// The states of the classifier between bytes.
type state int

const (
	ground  state = iota
	rune1         // inside a UTF-8 rune, after its first byte
	esc           // after ESC
	escRune       // after ESC and the first byte of a multi-byte rune (Alt+rune)
	csi           // after ESC [
	ss3           // after ESC O
	str           // inside an OSC, DCS, APC, PM or SOS string
	strEsc        // after ESC inside such a string
	paste         // inside a bracketed paste
)

// pasteStart and pasteEnd mark a bracketed paste. This is xterm's
// bracketed paste mode, and every mainstream terminal sends it.
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// maxParams bounds the parameter bytes of a CSI sequence that the
// classifier keeps. It only needs to see "200" (the start of a paste), so
// four bytes are enough to tell "200" from a longer parameter [D].
const maxParams = 4

// Classifier sorts the bytes of each read into Counts. Its state carries
// over from one read to the next. The zero value is ready to use.
//
// It is best effort. Keys that a terminal sends are almost always whole in
// one read. When an ESC [ 2 0 0 ~ is split, its first read counts an
// escape and the read that completes it counts a paste, so that one event
// counts twice. This is rare and does not change the gaps.
type Classifier struct {
	st state
	// need is the number of continuation bytes that the current rune still
	// needs, in rune1 and escRune.
	need int
	// params holds up to maxParams parameter bytes of the current CSI
	// sequence, and nparams their full count. These bytes never leave the
	// classifier: they only tell a paste start from another key.
	params  [maxParams]byte
	nparams int
	// matched is the number of bytes of pasteEnd matched so far.
	matched int
	// here is the number of bytes of the current escape sequence that are
	// in the current read. When the sequence turns out to start a paste,
	// these bytes are paste bytes, and if its ESC is in this read too, the
	// escape that the ESC counted becomes the paste.
	here int
}

// runeLen is the number of continuation bytes that follow a UTF-8 first
// byte b, or -1 if b cannot start a rune (RFC 3629 §4).
func runeLen(b byte) int {
	switch {
	case b >= 0xc2 && b <= 0xdf:
		return 1
	case b >= 0xe0 && b <= 0xef:
		return 2
	case b >= 0xf0 && b <= 0xf4:
		return 3
	}
	return -1
}

func continuation(b byte) bool { return b >= 0x80 && b <= 0xbf }

// Classify sorts the bytes of one read and returns their counts.
func (c *Classifier) Classify(p []byte) Counts {
	var n Counts
	c.here = 0
	for _, b := range p {
		c.step(b, &n)
	}
	return n
}

// step takes one byte. A byte that does not fit the current state ends
// that state, and the byte is then taken again from ground.
func (c *Classifier) step(b byte, n *Counts) {
	switch c.st {
	case esc, csi:
		c.here++
	}
	switch c.st {
	case rune1:
		if continuation(b) {
			if c.need--; c.need == 0 {
				c.st = ground
			}
			return
		}
		c.st = ground
	case esc:
		switch {
		case b == '[':
			c.st, c.nparams = csi, 0
			return
		case b == 'O':
			c.st = ss3
			return
		case b == ']' || b == 'P' || b == '_' || b == '^' || b == 'X':
			c.st = str
			return
		case b == 0x1b:
			// A lone Esc, then the start of the next key.
			c.st = ground
		case b >= 0x20 && b < 0x7f:
			// Alt+key: one escape key in all.
			c.st = ground
			return
		case runeLen(b) > 0:
			c.st, c.need = escRune, runeLen(b)
			return
		default:
			// A lone Esc, then a control byte.
			c.st = ground
		}
	case escRune:
		if continuation(b) {
			if c.need--; c.need == 0 {
				c.st = ground
			}
			return
		}
		c.st = ground
	case csi:
		switch {
		case b >= 0x30 && b <= 0x3f, b >= 0x20 && b <= 0x2f:
			if c.nparams < maxParams {
				c.params[c.nparams] = b
			}
			c.nparams++
			return
		case b >= 0x40 && b <= 0x7e:
			c.st = ground
			if b == '~' && c.nparams == 3 && string(c.params[:3]) == "200" {
				c.st, c.matched = paste, 0
				n.Paste++
				// The marker is part of the paste. Only its bytes in
				// this read count here: the rest are in an earlier read.
				n.PasteBytes += c.here
				if c.here == len(pasteStart) {
					// The ESC is in this read and counted an escape:
					// the paste replaces it.
					n.Escape--
				}
			}
			return
		default:
			// Not a CSI byte: the sequence ends here.
			c.st = ground
		}
	case ss3:
		c.st = ground
		if b >= 0x40 && b <= 0x7e {
			return
		}
	case str:
		switch b {
		case 0x07:
			c.st = ground
		case 0x1b:
			c.st = strEsc
		}
		return
	case strEsc:
		if b == '\\' {
			c.st = ground
			return
		}
		c.st = str
		return
	case paste:
		n.PasteBytes++
		switch {
		case b == pasteEnd[c.matched]:
			if c.matched++; c.matched == len(pasteEnd) {
				c.st = ground
			}
		case b == pasteEnd[0]:
			// ESC appears in pasteEnd only at its start, so a mismatch
			// on ESC restarts the match at one byte.
			c.matched = 1
		default:
			c.matched = 0
		}
		return
	}
	c.ground(b, n)
}

func (c *Classifier) ground(b byte, n *Counts) {
	switch {
	case b == '\r' || b == '\n':
		n.Enter++
	case b == 0x7f || b == 0x08:
		n.Backspace++
	case b == 0x1b:
		n.Escape++
		c.st, c.here = esc, 1
	case b < 0x20:
		n.Other++
	case b < 0x80:
		n.Printable++
	case runeLen(b) > 0:
		n.Printable++
		c.st, c.need = rune1, runeLen(b)
	default:
		// A stray continuation byte or a byte that is never UTF-8.
		n.Other++
	}
}
