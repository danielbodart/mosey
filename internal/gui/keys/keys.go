package keys

import (
	"strconv"
	"unicode/utf8"
)

// Mod is a set of modifiers held with a key.
type Mod uint8

const (
	Shift Mod = 1 << iota
	Alt
	Ctrl
	// Super is the Windows or Command key. xterm's encoding has no
	// place for it, so only the kitty encoder sends it.
	Super
)

// The lock modifiers have the kitty protocol's bits ("Modifiers"). xterm's
// encoding has no place for them, and Named and Char ignore them. The
// kitty encoder reports them, and Caps Lock changes the case of the text
// that a letter key types.
const (
	CapsLock Mod = 64
	NumLock  Mod = 128
)

// param is xterm's modifier parameter: 1 plus the modifier bits, which
// are xterm's own order (Shift 1, Alt 2, Ctrl 4).
func (m Mod) param() int { return 1 + int(m&(Shift|Alt|Ctrl)) }

// Key is a named key: one that is not a character.
type Key uint8

const (
	Enter Key = iota + 1
	Tab
	Backspace
	Escape
	Space
	Up
	Down
	Right
	Left
	Home
	End
	Insert
	Delete
	PageUp
	PageDown
	F1
	F2
	F3
	F4
	F5
	F6
	F7
	F8
	F9
	F10
	F11
	F12
)

// Modes is what the program set that changes the encoding.
type Modes struct {
	// AppCursor is DECCKM: the cursor keys and Home and End send SS3 in
	// place of CSI when no modifier is held.
	AppCursor bool
	// Kitty is the kitty keyboard protocol's flags, from the screen
	// state's Modes.KittyKeyboard. With none set, the encoding is
	// xterm's.
	Kitty KittyFlags
}

// final is the last byte of the sequence for a cursor key, Home, End and
// F1–F4, which xterm sends as SS3 x, or CSI 1;m x with a modifier.
var final = map[Key]byte{
	Up: 'A', Down: 'B', Right: 'C', Left: 'D', Home: 'H', End: 'F',
	F1: 'P', F2: 'Q', F3: 'R', F4: 'S',
}

// tilde is the number for a key that xterm sends as CSI n ~, or CSI n;m ~
// with a modifier.
var tilde = map[Key]int{
	Insert: 2, Delete: 3, PageUp: 5, PageDown: 6,
	F5: 15, F6: 17, F7: 18, F8: 19, F9: 20, F10: 21, F11: 23, F12: 24,
}

// Named is the bytes for a named key, or nil for a combination xterm
// sends nothing for.
func Named(k Key, m Mod, modes Modes) []byte {
	if r, ok := keypadText[k]; ok {
		// xterm's encoding does not tell the keypad from the other keys.
		return Char(r, m)
	}
	if base, ok := keypadLegacy[k]; ok {
		k = base
	}
	if f, ok := final[k]; ok {
		switch {
		case m&(Shift|Alt|Ctrl) != 0:
			return csi("1;"+strconv.Itoa(m.param()), f)
		case k >= F1 && k <= F4:
			// F1–F4 are SS3 in either mode.
			return []byte{0x1b, 'O', f}
		case modes.AppCursor:
			return []byte{0x1b, 'O', f}
		default:
			return csi("", f)
		}
	}
	if n, ok := tilde[k]; ok {
		p := strconv.Itoa(n)
		if m&(Shift|Alt|Ctrl) != 0 {
			p += ";" + strconv.Itoa(m.param())
		}
		return csi(p, '~')
	}
	var b byte
	switch k {
	case Enter:
		b = '\r'
	case Tab:
		if m&Shift != 0 {
			return csi("", 'Z')
		}
		b = '\t'
	case Backspace:
		// DEL, as VTE and xterm send by default; Ctrl+Backspace is BS,
		// so that a program can tell the two apart (VTE does the same).
		b = 0x7f
		if m&Ctrl != 0 {
			b = 0x08
		}
	case Escape:
		b = 0x1b
	case Space:
		switch {
		case m&Ctrl != 0:
			b = 0
		case m&Alt != 0:
			b = ' '
		default:
			// Plain space comes as text from the input method.
			return nil
		}
	default:
		return nil
	}
	return withAlt([]byte{b}, m)
}

// Char is the bytes for a character key held with Ctrl or Alt, or nil if
// neither is held: then the character comes as text from the input
// method. r is the character the key gives with the Shift state already
// applied.
func Char(r rune, m Mod) []byte {
	if m&(Ctrl|Alt) == 0 {
		return nil
	}
	if m&Ctrl == 0 {
		return withAlt(utf8.AppendRune(nil, r), m)
	}
	c, ok := control(r)
	if !ok {
		return nil
	}
	return withAlt([]byte{c}, m)
}

// control is the C0 control code that Ctrl+r gives, as xterm and VTE make
// it: Ctrl with @, a letter, or [ \ ] ^ _ clears the top three bits, and
// Ctrl with 2 to 8 and ? are the codes those keys stand for on a US
// keyboard.
func control(r rune) (byte, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return byte(r - 'a' + 1), true
	case r >= '@' && r <= '_':
		return byte(r - '@'), true
	case r == ' ' || r == '2':
		return 0, true
	case r >= '3' && r <= '7':
		return byte(r - '3' + 0x1b), true
	case r == '8' || r == '?':
		return 0x7f, true
	}
	return 0, false
}

// withAlt puts ESC before b when Alt is held: xterm's "meta sends escape",
// which VTE and most terminals do by default.
func withAlt(b []byte, m Mod) []byte {
	if m&Alt != 0 {
		return append([]byte{0x1b}, b...)
	}
	return b
}

func csi(params string, final byte) []byte {
	return append(append([]byte("\x1b["), params...), final)
}
