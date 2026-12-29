package keys

import (
	"strings"
	"unicode"
)

// Tracker gives the window's key events to the encoder. It keeps what
// the encoder needs from one event to the next, and that a GUI toolkit
// such as Gio does not give (terminal.md §5):
//
//   - The event type. Gio gives a repeat as one more press, so a press of
//     a key that is still down is a repeat.
//   - The modifiers of a modifier key's own event. Gio gives the
//     modifiers as they were before the event: Shift is clear when Shift
//     goes down, and set when it goes up. The protocol wants the state
//     after the event ("Modifiers").
//   - The key's unshifted character, when the toolkit does not give it.
//     Gio names a key by the character it gives with the Shift state
//     applied, so Shift+1 is "!". The protocol wants "1". The Gio fork
//     gives it on Linux (Key); elsewhere Char guesses it from the US
//     layout.
//   - Whether a key event already sent the text that the input method then
//     also gives. With ReportAllKeys, the key event carries the text key,
//     and the input method's text must not go too.
//
// The window calls Named, Key or Char for each key event, Text for each text
// from the input method, and Reset when it loses the keyboard focus.
// With no kitty flags, Named and Char give exactly the xterm encoder's
// bytes, and a release gives nothing. A Tracker is not safe for
// concurrent use: the window's event loop owns it.
type Tracker struct {
	// down is the keys that are pressed now. A named key is its negative
	// number, a character key its code. Its size is at most the number
	// of keys on the keyboard.
	down map[rune]bool
	// sent is the text that the last key event sent as a key code, or
	// 0. The input method's text for the same key is then dropped.
	sent rune
}

// event is the type of a press or release of the key id, and records it.
func (t *Tracker) event(id rune, pressed bool) Event {
	if t.down == nil {
		t.down = map[rune]bool{}
	}
	if !pressed {
		delete(t.down, id)
		return Release
	}
	if t.down[id] {
		return Repeat
	}
	t.down[id] = true
	return Press
}

// Reset forgets the keys that are down. The window calls it when it loses
// the keyboard focus: it gets no release for a key that goes up while
// another window has the focus.
func (t *Tracker) Reset() {
	t.down = nil
	t.sent = 0
}

// modifierBit is the modifier that a modifier key holds, or 0.
var modifierBit = map[Key]Mod{ShiftKey: Shift, CtrlKey: Ctrl, AltKey: Alt, SuperKey: Super}

// Named is the bytes for a press (pressed) or release of a named key, with
// m the modifiers that the toolkit gives with it.
func (t *Tracker) Named(k Key, m Mod, pressed bool, modes Modes) []byte {
	t.sent = 0
	e := t.event(-rune(k), pressed)
	if bit := modifierBit[k]; bit != 0 {
		if pressed {
			m |= bit
		} else {
			m &^= bit
		}
	}
	b := KittyNamed(k, m, e, modes)
	if k == Space && b != nil && e != Release && m&(Ctrl|Alt|Super) == 0 && modes.Kitty&ReportAllKeys != 0 {
		t.sent = ' '
	}
	// A keypad key that types text sends a key code under any flag, so
	// the input method's text for it must not go too.
	if r := keypadText[k]; r != 0 && b != nil && e != Release && m&(Ctrl|Alt|Super) == 0 && modes.Kitty&allKittyFlags != 0 {
		t.sent = r
	}
	return b
}

// Char is the bytes for a press (pressed) or release of a character key.
// name is the character the toolkit names the key by: with the Shift
// state applied, and in either case for a letter. m is the modifiers that
// the toolkit gives with it.
func (t *Tracker) Char(name rune, m Mod, pressed bool, modes Modes) []byte {
	return t.Key(CharFromName(name, m&Shift != 0), m, pressed, modes)
}

// Key is Char for a key whose unshifted character the toolkit gives
// (CharFromKey).
func (t *Tracker) Key(c CharKey, m Mod, pressed bool, modes Modes) []byte {
	t.sent = 0
	e := t.event(c.Code, pressed)
	b := KittyChar(c, m, e, modes)
	if b != nil && e != Release && m&(Ctrl|Alt|Super) == 0 && modes.Kitty&ReportAllKeys != 0 {
		t.sent = c.typed(m)
	}
	return b
}

// Text is the bytes for text from the input method. It is nil when the
// key event just before it already sent that text as a key code. The
// case is not compared: a toolkit that does not give Caps Lock leaves
// the key event unsure of the case of the text.
func (t *Tracker) Text(s string, modes Modes) []byte {
	sent := t.sent
	t.sent = 0
	if sent != 0 && strings.EqualFold(s, string(sent)) {
		return nil
	}
	return KittyText(s, modes)
}

// usShift is each character key's pair, unshifted and shifted, in the
// PC-101 US layout. The letters are not here: their shifted character is
// their upper case.
var usShift = [...][2]rune{
	{'`', '~'}, {'1', '!'}, {'2', '@'}, {'3', '#'}, {'4', '$'}, {'5', '%'},
	{'6', '^'}, {'7', '&'}, {'8', '*'}, {'9', '('}, {'0', ')'}, {'-', '_'},
	{'=', '+'}, {'[', '{'}, {']', '}'}, {'\\', '|'}, {';', ':'}, {'\'', '"'},
	{',', '<'}, {'.', '>'}, {'/', '?'},
}

// CharFromKey is the character key that a toolkit names name, with its
// unshifted character, the key's first level in the current layout, and
// Shift held (shift) or not. It is CharFromName when unshifted is 0. The
// toolkit names a letter by its capital, as CharFromName says, and
// another key by its character with the Shift state applied. So the
// shifted character is the name with Shift, a letter's upper case, or
// unknown (0): only Caps Lock on a letter needs it without Shift.
func CharFromKey(name, unshifted rune, shift bool) CharKey {
	if unshifted <= 0 {
		return CharFromName(name, shift)
	}
	c := CharKey{Code: unshifted}
	switch {
	case shift:
		c.Shifted = name
	case unicode.ToUpper(unshifted) != unshifted:
		c.Shifted = unicode.ToUpper(unshifted)
	}
	return c
}

// CharFromName is the character key that a toolkit names name, with Shift
// held (shift) or not. A letter's code is its lower case, and its shifted
// character its upper case. For another key, the toolkit's name is the
// shifted character when Shift is held. The unshifted character then
// comes from the US layout, because the toolkit does not give the key's
// own layout (terminal.md §5). A character that the US layout does not know
// is its own code.
//
// Its typed character (the xterm encoder's input) is always the one
// that the window used before the kitty encoder: name, in lower case for
// a letter without Shift.
func CharFromName(name rune, shift bool) CharKey {
	if lower, upper := unicode.ToLower(name), unicode.ToUpper(name); lower != upper {
		return CharKey{Code: lower, Shifted: upper}
	}
	for _, p := range usShift {
		switch {
		case shift && name == p[1]:
			return CharKey{Code: p[0], Shifted: p[1]}
		case !shift && name == p[0]:
			return CharKey{Code: p[0], Shifted: p[1]}
		}
	}
	if shift {
		// The shifted character is the name, and the code is unknown.
		return CharKey{Code: name, Shifted: name}
	}
	return CharKey{Code: name}
}
