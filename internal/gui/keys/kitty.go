package keys

import (
	"strconv"
	"unicode"
	"unicode/utf8"
)

// KittyFlags are the kitty keyboard protocol's progressive-enhancement
// flags, as the program sets them with CSI = flags u (kitty's
// keyboard-protocol document, "Progressive enhancement"). The screen state
// carries them as Modes.KittyKeyboard.
type KittyFlags uint8

const (
	// Disambiguate sends Esc, and keys with Ctrl, Alt or Super, as
	// CSI u. Unmodified Enter, Tab and Backspace stay as they are.
	Disambiguate KittyFlags = 1 << iota
	// ReportEvents adds repeat and release events.
	ReportEvents
	// ReportAlternates adds the shifted key and the base layout key.
	ReportAlternates
	// ReportAllKeys sends every key as an escape code, also text keys
	// and the modifier keys.
	ReportAllKeys
	// ReportText adds the text a key types. It has a meaning only with
	// ReportAllKeys.
	ReportText

	allKittyFlags = ReportText<<1 - 1
)

// Event is the type of a key event. The zero value is a press. Only the
// kitty encoder tells the types apart: xterm sends a repeat as a press,
// and sends nothing for a release.
type Event uint8

const (
	Press Event = iota
	Repeat
	Release
)

// CharKey is a character key, as the kitty protocol names it.
type CharKey struct {
	// Code is the key's character with no Shift: 'a' for the A key, and
	// '1' for the 1 key. The protocol never uses the shifted character
	// here ("Key codes").
	Code rune
	// Shifted is the character the key gives with Shift, or 0 when the
	// window does not know it. It is what xterm sends with Shift, and
	// the text that the key types with Shift.
	Shifted rune
	// Base is the key's character in the PC-101 US layout, or 0 when
	// the window does not know it or it is Code. It lets Ctrl+С on a
	// Cyrillic layout match a Ctrl+C shortcut.
	Base rune
}

// The modifier keys. Named gives nothing for them. The kitty encoder
// sends them only with ReportAllKeys.
const (
	ShiftKey Key = F12 + 1 + iota
	CtrlKey
	AltKey
	SuperKey
)

// The keypad keys. With Num Lock on, the window gives the digit keys and
// the decimal key; with it off, it gives the keys they stand for, such as
// KPEnd for the 1 key. The kitty encoder gives each a number of its own
// under any flag ("Disambiguate escape codes": "all keypad keys will be
// reported as separate keys with CSI u encoding"). xterm's encoding does
// not tell them from the other keys: a digit or an operator types its
// character, and KPEnd is End.
const (
	KP0 Key = SuperKey + 1 + iota
	KP1
	KP2
	KP3
	KP4
	KP5
	KP6
	KP7
	KP8
	KP9
	KPDecimal
	KPDivide
	KPMultiply
	KPSubtract
	KPAdd
	KPEnter
	KPEqual
	KPLeft
	KPRight
	KPUp
	KPDown
	KPPageUp
	KPPageDown
	KPHome
	KPEnd
	KPInsert
	KPDelete
)

// keypadText is the character that a keypad key types.
var keypadText = map[Key]rune{
	KP0: '0', KP1: '1', KP2: '2', KP3: '3', KP4: '4', KP5: '5', KP6: '6',
	KP7: '7', KP8: '8', KP9: '9', KPDecimal: '.', KPDivide: '/',
	KPMultiply: '*', KPSubtract: '-', KPAdd: '+', KPEqual: '=',
}

// keypadLegacy is the key that a keypad key that types no text sends in
// xterm's encoding.
var keypadLegacy = map[Key]Key{
	KPEnter: Enter, KPLeft: Left, KPRight: Right, KPUp: Up, KPDown: Down,
	KPPageUp: PageUp, KPPageDown: PageDown, KPHome: Home, KPEnd: End,
	KPInsert: Insert, KPDelete: Delete,
}

// isKeypad is true for a keypad key.
func isKeypad(k Key) bool { return k >= KP0 && k <= KPDelete }

// kittyNamed is the kitty number and final byte for a named key, from the
// protocol's "Functional key definitions" table. A letter final has the
// number 1, which the sequence leaves out when it has no other
// parameters. F3 is 13 ~: CSI 1;m R would look like a cursor position
// report. Gio does not tell left and right modifier keys apart, so the
// modifier keys are the left ones.
var kittyNamed = map[Key]struct {
	n     int
	final byte
}{
	Enter: {13, 'u'}, Tab: {9, 'u'}, Backspace: {127, 'u'}, Escape: {27, 'u'},
	Space: {32, 'u'}, Up: {1, 'A'}, Down: {1, 'B'}, Right: {1, 'C'}, Left: {1, 'D'},
	Home: {1, 'H'}, End: {1, 'F'},
	Insert: {2, '~'}, Delete: {3, '~'}, PageUp: {5, '~'}, PageDown: {6, '~'},
	F1: {1, 'P'}, F2: {1, 'Q'}, F3: {13, '~'}, F4: {1, 'S'},
	F5: {15, '~'}, F6: {17, '~'}, F7: {18, '~'}, F8: {19, '~'},
	F9: {20, '~'}, F10: {21, '~'}, F11: {23, '~'}, F12: {24, '~'},
	ShiftKey: {57441, 'u'}, CtrlKey: {57442, 'u'}, AltKey: {57443, 'u'},
	SuperKey: {57444, 'u'},
	// The keypad, from KP_0 (57399) to KP_DELETE (57426) in the
	// table's order; KP_SEPARATOR (57416) comes between KP_EQUAL and
	// KP_LEFT, and the window gives no key for it.
	KP0: {57399, 'u'}, KP1: {57400, 'u'}, KP2: {57401, 'u'}, KP3: {57402, 'u'},
	KP4: {57403, 'u'}, KP5: {57404, 'u'}, KP6: {57405, 'u'}, KP7: {57406, 'u'},
	KP8: {57407, 'u'}, KP9: {57408, 'u'}, KPDecimal: {57409, 'u'},
	KPDivide: {57410, 'u'}, KPMultiply: {57411, 'u'}, KPSubtract: {57412, 'u'},
	KPAdd: {57413, 'u'}, KPEnter: {57414, 'u'}, KPEqual: {57415, 'u'},
	KPLeft: {57417, 'u'}, KPRight: {57418, 'u'}, KPUp: {57419, 'u'},
	KPDown: {57420, 'u'}, KPPageUp: {57421, 'u'}, KPPageDown: {57422, 'u'},
	KPHome: {57423, 'u'}, KPEnd: {57424, 'u'}, KPInsert: {57425, 'u'},
	KPDelete: {57426, 'u'},
}

// kittyKey is one key event's facts, for the kitty encoder.
type kittyKey struct {
	n       int
	final   byte
	shifted rune // the shifted key, for ReportAlternates; 0 if none
	base    rune // the base layout key, for ReportAlternates; 0 if none
	text    rune // the text the event types, for ReportText; 0 if none
	// typesText is true when the key types text: a character key or
	// Space with no Ctrl, Alt or Super. The input method sends that text.
	typesText bool
	// editKey is Enter, Tab or Backspace. Unmodified, they keep their
	// legacy bytes, so that the user can type "reset" after a program
	// ends and leaves the flags set ("Disambiguate escape codes").
	editKey  bool
	modifier bool
	// keypad is a keypad key: any flag but ReportEvents alone sends it
	// as CSI u, also when it types text.
	keypad bool
}

// KittyNamed is the bytes for a named key's event under modes.Kitty, or
// nil for an event the program did not ask for. With no flags it is
// Named, and a release sends nothing.
//
// For a modifier key, m includes the effect of this event: Shift is set
// when ShiftKey goes down and clear when it goes up ("Modifiers").
func KittyNamed(k Key, m Mod, e Event, modes Modes) []byte {
	if modes.Kitty&allKittyFlags == 0 {
		if e == Release {
			return nil
		}
		return Named(k, m, modes)
	}
	kn, ok := kittyNamed[k]
	if !ok {
		return nil
	}
	key := kittyKey{
		n:        kn.n,
		final:    kn.final,
		editKey:  k == Enter || k == Tab || k == Backspace,
		modifier: k >= ShiftKey && k <= SuperKey,
		keypad:   isKeypad(k),
	}
	if k == Space && m&(Ctrl|Alt|Super) == 0 {
		key.typesText = true
		key.text = ' '
	}
	if r := keypadText[k]; r != 0 && m&(Ctrl|Alt|Super) == 0 {
		key.typesText = true
		key.text = r
	}
	return kitty(key, m, e, modes.Kitty, func() []byte { return Named(k, m, modes) })
}

// KittyChar is the bytes for a character key's event under modes.Kitty,
// or nil for an event the program did not ask for, or for text that the
// input method sends. With no flags it is Char, given the character with
// the Shift state applied, and a release sends nothing.
func KittyChar(c CharKey, m Mod, e Event, modes Modes) []byte {
	shifted := validRune(c.Shifted)
	legacy := c.typed(m)
	if modes.Kitty&allKittyFlags == 0 {
		if e == Release {
			return nil
		}
		return Char(legacy, m)
	}
	if validRune(c.Code) == 0 {
		return nil
	}
	key := kittyKey{
		n:         int(c.Code),
		final:     'u',
		typesText: m&(Ctrl|Alt|Super) == 0,
	}
	if m&Shift != 0 && shifted != c.Code {
		key.shifted = shifted
	}
	if b := validRune(c.Base); b != c.Code {
		key.base = b
	}
	if key.typesText {
		// The text is what xterm sends: the shifted character with
		// Shift, or with Caps Lock on a letter. If the window does not
		// know it, there is no text.
		if !c.shiftApplies(m) || shifted != 0 {
			key.text = legacy
		}
		if isControl(key.text) {
			key.text = 0
		}
	}
	return kitty(key, m, e, modes.Kitty, func() []byte { return Char(legacy, m) })
}

// shiftApplies is true when the key types its shifted character. Shift
// does that. Caps Lock does it for a letter, and Shift with Caps Lock
// cancels it, as on a PC keyboard. A key is a letter for Caps Lock when
// its shifted character is the upper case of its code. With an unknown
// Shifted, Caps Lock has no effect here.
func (c CharKey) shiftApplies(m Mod) bool {
	shift := m&Shift != 0
	if m&CapsLock != 0 && c.Code != c.Shifted && unicode.ToUpper(c.Code) == c.Shifted {
		shift = !shift
	}
	return shift
}

// typed is the character the key gives under m's Shift and Caps Lock
// state: what xterm sends, and the key's text.
func (c CharKey) typed(m Mod) rune {
	if s := validRune(c.Shifted); s != 0 && c.shiftApplies(m) {
		return s
	}
	return c.Code
}

// KittyText is the bytes for text from the input method that no key event
// gives, such as composed or IME text. With ReportAllKeys and ReportText
// it is one CSI u with key number 0 and the text as code points ("Text
// as code points"), without control codes, which the protocol forbids
// there. Otherwise it is the text as it is.
func KittyText(s string, modes Modes) []byte {
	if modes.Kitty&(ReportAllKeys|ReportText) != ReportAllKeys|ReportText {
		if s == "" {
			return nil
		}
		return []byte(s)
	}
	var cps []byte
	for _, r := range s {
		if isControl(r) {
			continue
		}
		if cps != nil {
			cps = append(cps, ':')
		}
		cps = strconv.AppendInt(cps, int64(r), 10)
	}
	if cps == nil {
		return nil
	}
	return csi("0;;"+string(cps), 'u')
}

// kitty is the shared rule for both kinds of key. legacy gives the xterm
// bytes, which the protocol keeps for what the flags do not change.
func kitty(k kittyKey, m Mod, e Event, f KittyFlags, legacy func() []byte) []byte {
	if f&ReportEvents == 0 {
		if e == Release {
			return nil
		}
		e = Press
	}
	if f&ReportAllKeys == 0 {
		// ReportAllKeys implies Disambiguate, and it alone reports text
		// keys and modifier keys.
		switch {
		case k.keypad && f&Disambiguate != 0:
			// "All keypad keys will be reported as separate keys
			// with CSI u encoding."
		case k.typesText || k.modifier:
			return nil
		case k.editKey:
			if e == Release {
				// "Report event types": no release for these keys
				// without ReportAllKeys.
				return nil
			}
			if f&Disambiguate == 0 || m&(Shift|Alt|Ctrl|Super) == 0 {
				return legacy()
			}
		case e == Press && f&Disambiguate == 0:
			// A press keeps its legacy bytes. A repeat or release that
			// the program asked for (ReportEvents) needs the CSI form
			// to carry its type.
			return legacy()
		}
	}
	return k.csi(m, e, f)
}

// csi is the CSI form of a key event:
// CSI number:shifted:base ; modifiers:event ; text final.
func (k kittyKey) csi(m Mod, e Event, f KittyFlags) []byte {
	var p []byte
	if k.final == 'u' || k.final == '~' {
		p = strconv.AppendInt(p, int64(k.n), 10)
		if f&ReportAlternates != 0 && k.final == 'u' && (k.shifted != 0 || k.base != 0) {
			p = append(p, ':')
			if k.shifted != 0 {
				p = strconv.AppendInt(p, int64(k.shifted), 10)
			}
			if k.base != 0 {
				p = append(p, ':')
				p = strconv.AppendInt(p, int64(k.base), 10)
			}
		}
	}
	var mods []byte
	if v := 1 + int(m&(Shift|Alt|Ctrl|Super|CapsLock|NumLock)); v != 1 || e != Press {
		mods = strconv.AppendInt(mods, int64(v), 10)
		if e != Press {
			mods = append(mods, ':')
			mods = strconv.AppendInt(mods, int64(e)+1, 10)
		}
	}
	var text []byte
	if f&(ReportAllKeys|ReportText) == ReportAllKeys|ReportText && e != Release && k.typesText && k.text != 0 {
		text = strconv.AppendInt(text, int64(k.text), 10)
	}
	if (mods != nil || text != nil) && p == nil {
		// A letter final's number 1 is left out only with no other
		// parameters.
		p = append(p, '1')
	}
	switch {
	case text != nil:
		p = append(append(append(append(p, ';'), mods...), ';'), text...)
	case mods != nil:
		p = append(append(p, ';'), mods...)
	}
	return csi(string(p), k.final)
}

// validRune is r if it is a character a key can give, or 0.
func validRune(r rune) rune {
	if r <= 0 || !utf8.ValidRune(r) {
		return 0
	}
	return r
}

// isControl is true for the C0 and C1 control codes and DEL, which the
// protocol forbids in a key's text.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}
