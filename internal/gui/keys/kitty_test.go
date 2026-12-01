package keys

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// allMods is every combination of the four modifiers.
func allMods() []Mod {
	var ms []Mod
	for m := Mod(0); m <= Shift|Alt|Ctrl|Super; m++ {
		ms = append(ms, m)
	}
	return ms
}

func TestWithNoKittyFlagsNamedKeysSendExactlyTheXtermBytes(t *testing.T) {
	for k := Key(0); k <= SuperKey+1; k++ {
		for _, m := range allMods() {
			for _, app := range []bool{false, true} {
				modes := Modes{AppCursor: app}
				want := Named(k, m, modes)
				for _, e := range []Event{Press, Repeat} {
					if got := KittyNamed(k, m, e, modes); !bytes.Equal(got, want) {
						t.Errorf("key %d mod %d app %v event %d: %q, want %q", k, m, app, e, got, want)
					}
				}
				if got := KittyNamed(k, m, Release, modes); got != nil {
					t.Errorf("key %d mod %d: release sends %q, want nothing", k, m, got)
				}
			}
		}
	}
}

func TestWithNoKittyFlagsCharacterKeysSendExactlyTheXtermBytes(t *testing.T) {
	keys := []CharKey{
		{Code: 'a', Shifted: 'A'}, {Code: 'z', Shifted: 'Z'}, {Code: '1', Shifted: '!'},
		{Code: '1'}, {Code: '[', Shifted: '{'}, {Code: '2', Shifted: '@'},
		{Code: '8', Shifted: '*'}, {Code: ' '}, {Code: 'é', Shifted: 'É'},
		{Code: 'с', Shifted: 'С', Base: 'c'},
	}
	for _, c := range keys {
		for _, m := range allMods() {
			r := c.Code
			if m&Shift != 0 && c.Shifted != 0 {
				r = c.Shifted
			}
			want := Char(r, m)
			for _, e := range []Event{Press, Repeat} {
				if got := KittyChar(c, m, e, Modes{}); !bytes.Equal(got, want) {
					t.Errorf("%q mod %d event %d: %q, want %q", c.Code, m, e, got, want)
				}
			}
			if got := KittyChar(c, m, Release, Modes{}); got != nil {
				t.Errorf("%q mod %d: release sends %q, want nothing", c.Code, m, got)
			}
		}
	}
}

func TestDisambiguateGivesShiftEnterAndCtrlEnterTheirOwnCodes(t *testing.T) {
	modes := Modes{Kitty: Disambiguate}
	cases := []struct {
		m    Mod
		want string
	}{
		{0, "\r"},
		{Shift, "\x1b[13;2u"},
		{Ctrl, "\x1b[13;5u"},
		{Alt, "\x1b[13;3u"},
		{Ctrl | Shift, "\x1b[13;6u"},
	}
	for _, c := range cases {
		if got := KittyNamed(Enter, c.m, Press, modes); string(got) != c.want {
			t.Errorf("Enter mod %d: %q, want %q", c.m, got, c.want)
		}
	}
}

func TestDisambiguateEncodesNamedKeysAsTheProtocolDocumentSays(t *testing.T) {
	cases := []struct {
		name  string
		k     Key
		m     Mod
		modes Modes
		want  string
	}{
		{"Escape", Escape, 0, Modes{}, "\x1b[27u"},
		{"Alt+Escape", Escape, Alt, Modes{}, "\x1b[27;3u"},
		{"Tab", Tab, 0, Modes{}, "\t"},
		{"Shift+Tab", Tab, Shift, Modes{}, "\x1b[9;2u"},
		{"Ctrl+Shift+Tab", Tab, Ctrl | Shift, Modes{}, "\x1b[9;6u"},
		{"Backspace", Backspace, 0, Modes{}, "\x7f"},
		{"Ctrl+Backspace", Backspace, Ctrl, Modes{}, "\x1b[127;5u"},
		{"Ctrl+Space", Space, Ctrl, Modes{}, "\x1b[32;5u"},
		{"Up", Up, 0, Modes{}, "\x1b[A"},
		{"Up in application mode is still CSI", Up, 0, Modes{AppCursor: true}, "\x1b[A"},
		{"Ctrl+Left", Left, Ctrl, Modes{}, "\x1b[1;5D"},
		{"Super+Right", Right, Super, Modes{}, "\x1b[1;9C"},
		{"Home", Home, 0, Modes{}, "\x1b[H"},
		{"F1", F1, 0, Modes{}, "\x1b[P"},
		{"Shift+F2", F2, Shift, Modes{}, "\x1b[1;2Q"},
		{"F3 is 13 ~, not a cursor report", F3, 0, Modes{}, "\x1b[13~"},
		{"Ctrl+F3", F3, Ctrl, Modes{}, "\x1b[13;5~"},
		{"F4", F4, 0, Modes{}, "\x1b[S"},
		{"Delete", Delete, 0, Modes{}, "\x1b[3~"},
		{"Ctrl+F12", F12, Ctrl, Modes{}, "\x1b[24;5~"},
	}
	for _, c := range cases {
		c.modes.Kitty = Disambiguate
		if got := KittyNamed(c.k, c.m, Press, c.modes); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDisambiguateEncodesModifiedCharacterKeysAsCSIu(t *testing.T) {
	a := CharKey{Code: 'a', Shifted: 'A'}
	cases := []struct {
		name string
		c    CharKey
		m    Mod
		want string
	}{
		{"Ctrl+c", CharKey{Code: 'c', Shifted: 'C'}, Ctrl, "\x1b[99;5u"},
		{"Alt+a", a, Alt, "\x1b[97;3u"},
		{"Ctrl+Shift+a uses the unshifted code", a, Ctrl | Shift, "\x1b[97;6u"},
		{"Ctrl+Alt+a", a, Ctrl | Alt, "\x1b[97;7u"},
		{"Alt+Shift+a", a, Alt | Shift, "\x1b[97;4u"},
		{"Super+a", a, Super, "\x1b[97;9u"},
		{"Ctrl+1, which xterm cannot send", CharKey{Code: '1'}, Ctrl, "\x1b[49;5u"},
	}
	for _, c := range cases {
		if got := KittyChar(c.c, c.m, Press, Modes{Kitty: Disambiguate}); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDisambiguateLeavesTextToTheInputMethod(t *testing.T) {
	modes := Modes{Kitty: Disambiguate | ReportEvents | ReportAlternates}
	a := CharKey{Code: 'a', Shifted: 'A'}
	for _, m := range []Mod{0, Shift} {
		for _, e := range []Event{Press, Repeat, Release} {
			if got := KittyChar(a, m, e, modes); got != nil {
				t.Errorf("a mod %d event %d: %q, want nothing", m, e, got)
			}
			if got := KittyNamed(Space, m, e, modes); got != nil {
				t.Errorf("Space mod %d event %d: %q, want nothing", m, e, got)
			}
		}
	}
}

func TestReportEventsCarriesRepeatAndRelease(t *testing.T) {
	cases := []struct {
		name  string
		flags KittyFlags
		k     Key
		m     Mod
		e     Event
		want  string
	}{
		{"Up repeat", Disambiguate | ReportEvents, Up, 0, Repeat, "\x1b[1;1:2A"},
		{"Up release", Disambiguate | ReportEvents, Up, 0, Release, "\x1b[1;1:3A"},
		{"Up press has no event type", Disambiguate | ReportEvents, Up, 0, Press, "\x1b[A"},
		{"Ctrl+Up release", Disambiguate | ReportEvents, Up, Ctrl, Release, "\x1b[1;5:3A"},
		{"Escape release", Disambiguate | ReportEvents, Escape, 0, Release, "\x1b[27;1:3u"},
		{"F5 repeat", Disambiguate | ReportEvents, F5, 0, Repeat, "\x1b[15;1:2~"},
		{"Up press keeps xterm bytes without Disambiguate", ReportEvents, Up, 0, Press, "\x1b[A"},
		{"Up release without Disambiguate", ReportEvents, Up, 0, Release, "\x1b[1;1:3A"},
		{"Escape press without Disambiguate", ReportEvents, Escape, 0, Press, "\x1b"},
		{"Escape release without Disambiguate", ReportEvents, Escape, 0, Release, "\x1b[27;1:3u"},
		{"Up release is not sent without ReportEvents", Disambiguate, Up, 0, Release, ""},
		{"Up repeat is a press without ReportEvents", Disambiguate, Up, 0, Repeat, "\x1b[A"},
	}
	for _, c := range cases {
		got := KittyNamed(c.k, c.m, c.e, Modes{Kitty: c.flags})
		if string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	ctrlC := CharKey{Code: 'c', Shifted: 'C'}
	if got := KittyChar(ctrlC, Ctrl, Release, Modes{Kitty: Disambiguate | ReportEvents}); string(got) != "\x1b[99;5:3u" {
		t.Errorf("Ctrl+c release: %q", got)
	}
}

func TestEnterTabAndBackspaceHaveNoReleaseWithoutReportAllKeys(t *testing.T) {
	modes := Modes{Kitty: Disambiguate | ReportEvents}
	for _, k := range []Key{Enter, Tab, Backspace} {
		for _, m := range []Mod{0, Shift, Ctrl} {
			if got := KittyNamed(k, m, Release, modes); got != nil {
				t.Errorf("key %d mod %d: release sends %q", k, m, got)
			}
		}
		// A held Enter must still run commands in a shell.
		if got, want := KittyNamed(k, 0, Repeat, modes), Named(k, 0, Modes{}); !bytes.Equal(got, want) {
			t.Errorf("key %d repeat: %q, want %q", k, got, want)
		}
	}
}

func TestReportAlternatesAddsTheShiftedAndBaseLayoutKeys(t *testing.T) {
	modes := Modes{Kitty: Disambiguate | ReportAlternates}
	cases := []struct {
		name string
		c    CharKey
		m    Mod
		want string
	}{
		{"Ctrl+Shift+a", CharKey{Code: 'a', Shifted: 'A'}, Ctrl | Shift, "\x1b[97:65;6u"},
		{"Ctrl+a has no shifted key without Shift", CharKey{Code: 'a', Shifted: 'A'}, Ctrl, "\x1b[97;5u"},
		{"Ctrl+Shift+= gives +", CharKey{Code: '=', Shifted: '+'}, Ctrl | Shift, "\x1b[61:43;6u"},
		{"Ctrl+С on a Cyrillic layout", CharKey{Code: 'с', Shifted: 'С', Base: 'c'}, Ctrl, "\x1b[1089::99;5u"},
		{"Ctrl+Shift+С on a Cyrillic layout", CharKey{Code: 'с', Shifted: 'С', Base: 'c'}, Ctrl | Shift, "\x1b[1089:1057:99;6u"},
		{"a base equal to the code is left out", CharKey{Code: 'a', Base: 'a'}, Ctrl, "\x1b[97;5u"},
		{"an unknown shifted key is left out", CharKey{Code: '1'}, Ctrl | Shift, "\x1b[49;6u"},
	}
	for _, c := range cases {
		if got := KittyChar(c.c, c.m, Press, modes); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestReportAllKeysSendsEveryKeyAsAnEscapeCode(t *testing.T) {
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"a", KittyChar(CharKey{Code: 'a', Shifted: 'A'}, 0, Press, Modes{Kitty: ReportAllKeys}), "\x1b[97u"},
		{"Shift+a", KittyChar(CharKey{Code: 'a', Shifted: 'A'}, Shift, Press, Modes{Kitty: ReportAllKeys}), "\x1b[97;2u"},
		{"Enter", KittyNamed(Enter, 0, Press, Modes{Kitty: ReportAllKeys}), "\x1b[13u"},
		{"Tab", KittyNamed(Tab, 0, Press, Modes{Kitty: ReportAllKeys}), "\x1b[9u"},
		{"Backspace", KittyNamed(Backspace, 0, Press, Modes{Kitty: ReportAllKeys}), "\x1b[127u"},
		{"Space", KittyNamed(Space, 0, Press, Modes{Kitty: ReportAllKeys}), "\x1b[32u"},
		{"Enter release", KittyNamed(Enter, 0, Release, Modes{Kitty: ReportAllKeys | ReportEvents}), "\x1b[13;1:3u"},
		{"a release", KittyChar(CharKey{Code: 'a'}, 0, Release, Modes{Kitty: ReportAllKeys | ReportEvents}), "\x1b[97;1:3u"},
		{"Shift down", KittyNamed(ShiftKey, Shift, Press, Modes{Kitty: ReportAllKeys}), "\x1b[57441;2u"},
		{"Shift up", KittyNamed(ShiftKey, 0, Release, Modes{Kitty: ReportAllKeys | ReportEvents}), "\x1b[57441;1:3u"},
		{"Ctrl down", KittyNamed(CtrlKey, Ctrl, Press, Modes{Kitty: ReportAllKeys}), "\x1b[57442;5u"},
		{"Super down", KittyNamed(SuperKey, Super, Press, Modes{Kitty: ReportAllKeys}), "\x1b[57444;9u"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestModifierKeysAreSentOnlyWithReportAllKeys(t *testing.T) {
	modes := Modes{Kitty: Disambiguate | ReportEvents | ReportAlternates}
	for _, k := range []Key{ShiftKey, CtrlKey, AltKey, SuperKey} {
		for _, e := range []Event{Press, Repeat, Release} {
			if got := KittyNamed(k, Ctrl, e, modes); got != nil {
				t.Errorf("key %d event %d: %q, want nothing", k, e, got)
			}
		}
	}
}

func TestReportTextAddsTheTextAKeyTypes(t *testing.T) {
	modes := Modes{Kitty: ReportAllKeys | ReportText}
	a := CharKey{Code: 'a', Shifted: 'A'}
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"a", KittyChar(a, 0, Press, modes), "\x1b[97;;97u"},
		{"Shift+a", KittyChar(a, Shift, Press, modes), "\x1b[97;2;65u"},
		{"Ctrl+a types no text", KittyChar(a, Ctrl, Press, modes), "\x1b[97;5u"},
		{"Alt+a types no text", KittyChar(a, Alt, Press, modes), "\x1b[97;3u"},
		{"Space", KittyNamed(Space, 0, Press, modes), "\x1b[32;;32u"},
		{"Enter's text is a control code", KittyNamed(Enter, 0, Press, modes), "\x1b[13u"},
		{"Shift+1 with an unknown shifted key", KittyChar(CharKey{Code: '1'}, Shift, Press, modes), "\x1b[49;2u"},
		{"Shift+1 with a known shifted key", KittyChar(CharKey{Code: '1', Shifted: '!'}, Shift, Press, modes), "\x1b[49;2;33u"},
		{"Up has no text", KittyNamed(Up, 0, Press, modes), "\x1b[A"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
	modes.Kitty |= ReportEvents
	if got := KittyChar(a, 0, Repeat, modes); string(got) != "\x1b[97;1:2;97u" {
		t.Errorf("a repeat: %q", got)
	}
	if got := KittyChar(a, 0, Release, modes); string(got) != "\x1b[97;1:3u" {
		t.Errorf("a release carries no text: %q", got)
	}
}

func TestReportTextWithoutReportAllKeysChangesNothing(t *testing.T) {
	a := CharKey{Code: 'a', Shifted: 'A'}
	if got := KittyChar(a, 0, Press, Modes{Kitty: ReportText}); got != nil {
		t.Errorf("a: %q, want nothing", got)
	}
	if got := KittyChar(a, Ctrl, Press, Modes{Kitty: Disambiguate | ReportText}); string(got) != "\x1b[97;5u" {
		t.Errorf("Ctrl+a: %q", got)
	}
}

func TestComposedTextIsKeyNumberZeroWithReportText(t *testing.T) {
	cases := []struct {
		name  string
		s     string
		flags KittyFlags
		want  string
	}{
		{"no flags", "日本", 0, "日本"},
		{"all keys only", "日本", ReportAllKeys, "日本"},
		{"all keys and text", "日本", ReportAllKeys | ReportText, "\x1b[0;;26085:26412u"},
		{"control codes are left out", "a\x1b\rb\u0085", ReportAllKeys | ReportText, "\x1b[0;;97:98u"},
		{"only control codes", "\x1b", ReportAllKeys | ReportText, ""},
		{"empty", "", 0, ""},
	}
	for _, c := range cases {
		if got := KittyText(c.s, Modes{Kitty: c.flags}); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAnInvalidCharacterSendsNothingUnderKittyFlags(t *testing.T) {
	for _, r := range []rune{0, -1, 0xd800, utf8.MaxRune + 1} {
		if got := KittyChar(CharKey{Code: r}, Ctrl, Press, Modes{Kitty: Disambiguate}); got != nil {
			t.Errorf("code %d: %q, want nothing", r, got)
		}
	}
}

// csiEvent is a CSI sequence that the kitty encoder made, read back.
type csiEvent struct {
	number, shifted, base int
	mods, event           int
	text                  []int
	final                 byte
}

// parseCSI reads a CSI form back by the protocol's grammar:
// CSI number:shifted:base ; mods:event ; text final. It is the reference
// that the fuzz target checks the encoder against.
func parseCSI(b []byte) (csiEvent, bool) {
	ev := csiEvent{number: 1, mods: 1, event: 1}
	if len(b) < 3 || b[0] != 0x1b || b[1] != '[' {
		return ev, false
	}
	ev.final = b[len(b)-1]
	fields := strings.Split(string(b[2:len(b)-1]), ";")
	if len(fields) > 3 {
		return ev, false
	}
	num := func(s string, dflt int) (int, bool) {
		if s == "" {
			return dflt, true
		}
		n, err := strconv.Atoi(s)
		return n, err == nil && n >= 0
	}
	sub := strings.Split(fields[0], ":")
	if len(sub) > 3 {
		return ev, false
	}
	var ok bool
	if ev.number, ok = num(sub[0], 1); !ok {
		return ev, false
	}
	if len(sub) > 1 {
		if ev.shifted, ok = num(sub[1], 0); !ok {
			return ev, false
		}
	}
	if len(sub) > 2 {
		if ev.base, ok = num(sub[2], 0); !ok {
			return ev, false
		}
	}
	if len(fields) > 1 {
		sub = strings.Split(fields[1], ":")
		if len(sub) > 2 {
			return ev, false
		}
		if ev.mods, ok = num(sub[0], 1); !ok {
			return ev, false
		}
		if len(sub) > 1 {
			if ev.event, ok = num(sub[1], 1); !ok {
				return ev, false
			}
		}
	}
	if len(fields) > 2 {
		for _, s := range strings.Split(fields[2], ":") {
			n, ok := num(s, -1)
			if !ok || n < 0 {
				return ev, false
			}
			ev.text = append(ev.text, n)
		}
	}
	return ev, true
}

// FuzzKittyKeysAgreeWithTheProtocol checks every key event against the
// xterm encoder and against parseCSI. With no flags, the bytes are the
// xterm bytes. With flags, a sequence that differs from them reads back
// to the key, the modifiers and the event type that went in.
func FuzzKittyKeysAgreeWithTheProtocol(f *testing.F) {
	f.Add(uint8(Enter), int32(0), int32(0), int32(0), uint8(Shift), uint8(Press), uint8(Disambiguate), false)
	f.Add(uint8(0), int32('a'), int32('A'), int32(0), uint8(Ctrl|Shift), uint8(Release), uint8(31), false)
	f.Add(uint8(0), int32('с'), int32('С'), int32('c'), uint8(Ctrl), uint8(Repeat), uint8(Disambiguate|ReportAlternates|ReportEvents), true)
	f.Add(uint8(Up), int32(0), int32(0), int32(0), uint8(0), uint8(Release), uint8(ReportEvents), true)
	f.Add(uint8(Escape), int32('a'), int32('A'), int32(0), uint8(CapsLock|NumLock), uint8(Press), uint8(ReportAllKeys|ReportText), false)
	f.Add(uint8(KP1), int32('£'), int32('3'), int32(0), uint8(NumLock|Alt), uint8(Press), uint8(Disambiguate|ReportText), false)
	f.Fuzz(func(t *testing.T, k uint8, code, shifted, base int32, m, e, flags uint8, app bool) {
		mod := Mod(m) & (Shift | Alt | Ctrl | Super | CapsLock | NumLock)
		ev := Event(e % 3)
		modes := Modes{AppCursor: app, Kitty: KittyFlags(flags) & allKittyFlags}
		c := CharKey{Code: code, Shifted: shifted, Base: base}

		named := KittyNamed(Key(k), mod, ev, modes)
		char := KittyChar(c, mod, ev, modes)
		// Caps Lock acts as Shift on a key whose shifted character is
		// the upper case of its code, and Shift cancels it.
		shiftOn := mod&Shift != 0
		if mod&CapsLock != 0 && c.Shifted != c.Code && unicode.ToUpper(c.Code) == c.Shifted {
			shiftOn = !shiftOn
		}
		legacyRune := c.Code
		if shiftOn && validRune(c.Shifted) != 0 {
			legacyRune = c.Shifted
		}
		legacyNamed := Named(Key(k), mod, Modes{AppCursor: app})
		legacyChar := Char(legacyRune, mod)

		if ev == Release && modes.Kitty&ReportEvents == 0 && (named != nil || char != nil) {
			t.Fatalf("a release without ReportEvents sent %q %q", named, char)
		}
		if modes.Kitty == 0 {
			if ev != Release && (!bytes.Equal(named, legacyNamed) || !bytes.Equal(char, legacyChar)) {
				t.Fatalf("with no flags: %q %q, want the xterm bytes %q %q", named, char, legacyNamed, legacyChar)
			}
			return
		}
		wantEvent := int(ev) + 1
		if modes.Kitty&ReportEvents == 0 {
			wantEvent = 1
		}
		wantMods := 1 + int(mod)
		if char != nil && !bytes.Equal(char, legacyChar) {
			got, ok := parseCSI(char)
			if !ok || got.final != 'u' || got.number != int(c.Code) || got.mods != wantMods || got.event != wantEvent {
				t.Fatalf("%+v mod %d event %d flags %d: %q reads back as %+v", c, mod, ev, flags, char, got)
			}
			if got.shifted != 0 && (modes.Kitty&ReportAlternates == 0 || mod&Shift == 0 || got.shifted != int(c.Shifted)) {
				t.Fatalf("%q has a shifted key that it should not have", char)
			}
			if got.base != 0 && (modes.Kitty&ReportAlternates == 0 || got.base != int(c.Base)) {
				t.Fatalf("%q has a base key that it should not have", char)
			}
			for _, r := range got.text {
				if isControl(rune(r)) || r != int(legacyRune) {
					t.Fatalf("%q has text %v, want %q", char, got.text, legacyRune)
				}
			}
		}
		if named != nil && !bytes.Equal(named, legacyNamed) {
			got, ok := parseCSI(named)
			kn := kittyNamed[Key(k)]
			if !ok || got.final != kn.final || got.number != kn.n || got.mods != wantMods || got.event != wantEvent {
				t.Fatalf("key %d mod %d event %d flags %d: %q reads back as %+v", k, mod, ev, flags, named, got)
			}
		}
	})
}

func TestReportAllKeysCarriesCapsLockAndTheTextItTypes(t *testing.T) {
	a := CharKey{Code: 'a', Shifted: 'A'}
	cases := []struct {
		name  string
		c     CharKey
		m     Mod
		flags KittyFlags
		want  string
	}{
		{"Caps Lock+a", a, CapsLock, ReportAllKeys, "\x1b[97;65u"},
		{"Num Lock+a", a, NumLock, ReportAllKeys, "\x1b[97;129u"},
		{"Caps Lock+a with text", a, CapsLock, ReportAllKeys | ReportText, "\x1b[97;65;65u"},
		{"Caps Lock+Shift+a types a", a, CapsLock | Shift, ReportAllKeys | ReportText, "\x1b[97;66;97u"},
		{"Caps Lock does not shift a digit", CharKey{Code: '1', Shifted: '!'}, CapsLock, ReportAllKeys | ReportText, "\x1b[49;65;49u"},
	}
	for _, c := range cases {
		if got := KittyChar(c.c, c.m, Press, Modes{Kitty: c.flags}); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLockModifiersDoNotTurnLegacyKeysIntoEscapeCodes(t *testing.T) {
	a := CharKey{Code: 'a', Shifted: 'A'}
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"Caps Lock+a is text under Disambiguate", KittyChar(a, CapsLock, Press, Modes{Kitty: Disambiguate}), ""},
		{"Num Lock+Enter is CR under Disambiguate", KittyNamed(Enter, NumLock, Press, Modes{Kitty: Disambiguate}), "\r"},
		{"Num Lock+Up is xterm's with no flags", KittyNamed(Up, NumLock, Press, Modes{}), "\x1b[A"},
		{"Caps Lock+Alt+a is ESC A with no flags", KittyChar(a, CapsLock|Alt, Press, Modes{}), "\x1bA"},
		{"Num Lock+Ctrl+a reports the lock", KittyChar(a, NumLock|Ctrl, Press, Modes{Kitty: Disambiguate}), "\x1b[97;133u"},
		{"Num Lock+Escape reports the lock", KittyNamed(Escape, NumLock, Press, Modes{Kitty: Disambiguate}), "\x1b[27;129u"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}
