package keys

import (
	"bytes"
	"testing"
	"unicode"
)

// oldChar is what the window sent for a character key before the kitty
// encoder: the toolkit's name, in lower case without Shift, through Char.
func oldChar(name rune, m Mod) []byte {
	if m&Shift == 0 {
		name = unicode.ToLower(name)
	}
	return Char(name, m)
}

func TestWithNoKittyFlagsTheTrackerSendsExactlyTheXtermBytes(t *testing.T) {
	for name := rune(0x21); name < 0x7f; name++ {
		if name >= 'a' && name <= 'z' {
			continue // the toolkit names a letter by its capital
		}
		for _, m := range allMods() {
			var tr Tracker
			want := oldChar(name, m)
			if got := tr.Char(name, m, true, Modes{}); !bytes.Equal(got, want) {
				t.Errorf("%q mod %d press: %q, want %q", name, m, got, want)
			}
			if got := tr.Char(name, m, true, Modes{}); !bytes.Equal(got, want) {
				t.Errorf("%q mod %d repeat: %q, want %q", name, m, got, want)
			}
			if got := tr.Char(name, m, false, Modes{}); got != nil {
				t.Errorf("%q mod %d release: %q, want nothing", name, m, got)
			}
		}
	}
	for k := Enter; k <= SuperKey; k++ {
		for _, m := range allMods() {
			for _, app := range []bool{false, true} {
				var tr Tracker
				modes := Modes{AppCursor: app}
				// A modifier key's own bit is set on its press, and
				// Named ignores it: it sends nothing for those keys.
				want := Named(k, m, modes)
				if got := tr.Named(k, m, true, modes); !bytes.Equal(got, want) {
					t.Errorf("key %d mod %d press: %q, want %q", k, m, got, want)
				}
				if got := tr.Named(k, m, false, modes); got != nil {
					t.Errorf("key %d mod %d release: %q, want nothing", k, m, got)
				}
			}
		}
	}
}

func TestWithNoKittyFlagsInputMethodTextIsSentAsItIs(t *testing.T) {
	var tr Tracker
	tr.Char('A', 0, true, Modes{})
	if got := tr.Text("a", Modes{}); string(got) != "a" {
		t.Errorf("text after a key: %q, want %q", got, "a")
	}
}

func TestAPressOfAKeyThatIsDownIsARepeat(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: Disambiguate | ReportEvents}
	want := []string{"\x1b[A", "\x1b[1;1:2A", "\x1b[1;1:2A", "\x1b[1;1:3A", "\x1b[A"}
	got := []string{
		string(tr.Named(Up, 0, true, modes)),
		string(tr.Named(Up, 0, true, modes)),
		string(tr.Named(Up, 0, true, modes)),
		string(tr.Named(Up, 0, false, modes)),
		string(tr.Named(Up, 0, true, modes)),
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d: %q, want %q", i, got[i], want[i])
		}
	}
}

func TestShiftDoesNotMakeACharacterKeyADifferentKey(t *testing.T) {
	// 1 goes down, then Shift, and the key repeats as "!": it is the same
	// key, so the event is a repeat of key 49.
	var tr Tracker
	modes := Modes{Kitty: Disambiguate | ReportEvents}
	tr.Char('1', Ctrl, true, modes)
	if got, want := string(tr.Char('!', Ctrl|Shift, true, modes)), "\x1b[49;6:2u"; got != want {
		t.Errorf("Ctrl+Shift+1 repeat: %q, want %q", got, want)
	}
}

func TestResetForgetsTheKeysThatAreDown(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: Disambiguate | ReportEvents}
	tr.Named(Up, 0, true, modes)
	tr.Reset()
	if got, want := string(tr.Named(Up, 0, true, modes)), "\x1b[A"; got != want {
		t.Errorf("Up after Reset: %q, want the press %q", got, want)
	}
}

func TestAModifierKeyCarriesTheStateAfterItsEvent(t *testing.T) {
	// The toolkit gives Shift clear on its press and set on its release.
	var tr Tracker
	modes := Modes{Kitty: ReportAllKeys | ReportEvents}
	if got, want := string(tr.Named(ShiftKey, 0, true, modes)), "\x1b[57441;2u"; got != want {
		t.Errorf("Shift down: %q, want %q", got, want)
	}
	if got, want := string(tr.Named(ShiftKey, Shift, false, modes)), "\x1b[57441;1:3u"; got != want {
		t.Errorf("Shift up: %q, want %q", got, want)
	}
	if got, want := string(tr.Named(CtrlKey, Shift, true, modes)), "\x1b[57442;6u"; got != want {
		t.Errorf("Ctrl down with Shift held: %q, want %q", got, want)
	}
}

func TestShiftedCharactersCarryTheirUnshiftedKeyCode(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: Disambiguate | ReportAlternates}
	cases := []struct {
		name rune
		m    Mod
		want string
	}{
		{'!', Ctrl | Shift, "\x1b[49:33;6u"},
		{'1', Ctrl, "\x1b[49;5u"},
		{'A', Ctrl | Shift, "\x1b[97:65;6u"},
		{'A', Ctrl, "\x1b[97;5u"},
		{'{', Alt | Shift, "\x1b[91:123;4u"},
	}
	for _, c := range cases {
		if got := string(tr.Char(c.name, c.m, true, modes)); got != c.want {
			t.Errorf("%q mod %d: %q, want %q", c.name, c.m, got, c.want)
		}
		tr.Char(c.name, c.m, false, modes)
	}
}

func TestWithReportAllKeysTheInputMethodDoesNotSendTheKeysTextTwice(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: ReportAllKeys}
	if got, want := string(tr.Char('A', 0, true, modes)), "\x1b[97u"; got != want {
		t.Errorf("a: %q, want %q", got, want)
	}
	if got := tr.Text("a", modes); got != nil {
		t.Errorf("the input method's a: %q, want nothing", got)
	}
	// Caps Lock is not known, so the key's text may differ in case.
	tr.Char('A', 0, false, modes)
	tr.Char('A', 0, true, modes)
	if got := tr.Text("A", modes); got != nil {
		t.Errorf("the input method's A after the a key: %q, want nothing", got)
	}
	tr.Named(Space, 0, true, modes)
	if got := tr.Text(" ", modes); got != nil {
		t.Errorf("the input method's space: %q, want nothing", got)
	}
}

func TestComposedTextIsSentEvenAfterAKeyEvent(t *testing.T) {
	// The last key of a compose sequence gives its own key event and
	// the composed text, which differs from it.
	var tr Tracker
	modes := Modes{Kitty: ReportAllKeys | ReportText}
	tr.Char('E', 0, true, modes)
	if got, want := string(tr.Text("é", modes)), "\x1b[0;;233u"; got != want {
		t.Errorf("é: %q, want %q", got, want)
	}
	// Text with no key event before it is sent too.
	if got, want := string(tr.Text("e", modes)), "\x1b[0;;101u"; got != want {
		t.Errorf("e alone: %q, want %q", got, want)
	}
}

func TestWithoutReportAllKeysTextKeysAreLeftToTheInputMethod(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: Disambiguate | ReportEvents}
	if got := tr.Char('A', 0, true, modes); got != nil {
		t.Errorf("a: %q, want nothing", got)
	}
	if got := tr.Text("a", modes); string(got) != "a" {
		t.Errorf("the input method's a: %q, want %q", got, "a")
	}
}

func TestCharFromNameKeepsTheCharacterTheWindowTyped(t *testing.T) {
	for name := rune(0x21); name < 0x7f; name++ {
		if name >= 'a' && name <= 'z' {
			continue // the toolkit names a letter by its capital
		}
		for _, shift := range []bool{false, true} {
			m := Mod(0)
			if shift {
				m = Shift
			}
			want := name
			if !shift {
				want = unicode.ToLower(name)
			}
			if got := CharFromName(name, shift).typed(m); got != want {
				t.Errorf("%q shift %v: types %q, want %q", name, shift, got, want)
			}
		}
	}
}

func TestCharFromKeyTakesTheLayoutsUnshiftedCharacter(t *testing.T) {
	// On a UK layout, Shift+3 is £ and Shift+2 is ": the US table would
	// give neither key's code.
	modes := Modes{Kitty: Disambiguate | ReportAlternates}
	cases := []struct {
		name, unshifted rune
		m               Mod
		want            string
	}{
		{'£', '3', Ctrl | Shift, "\x1b[51:163;6u"},
		{'"', '2', Ctrl | Shift, "\x1b[50:34;6u"},
		{'@', '\'', Alt | Shift, "\x1b[39:64;4u"},
		{'3', '3', Ctrl, "\x1b[51;5u"},
		{'A', 'a', Ctrl, "\x1b[97;5u"},
		{'A', 'a', Ctrl | Shift, "\x1b[97:65;6u"},
	}
	for _, c := range cases {
		var tr Tracker
		k := CharFromKey(c.name, c.unshifted, c.m&Shift != 0)
		if got := string(tr.Key(k, c.m, true, modes)); got != c.want {
			t.Errorf("%q (unshifted %q) mod %d: %q, want %q", c.name, c.unshifted, c.m, got, c.want)
		}
	}
}

func TestCharFromKeyTypesWhatTheKeyTypes(t *testing.T) {
	modes := Modes{Kitty: ReportAllKeys | ReportText}
	cases := []struct {
		name, unshifted rune
		m               Mod
		want            string
	}{
		{'£', '3', Shift, "\x1b[51;2;163u"},
		{'A', 'a', CapsLock, "\x1b[97;65;65u"},
		{'A', 'a', CapsLock | Shift, "\x1b[97;66;97u"},
		{'3', '3', CapsLock, "\x1b[51;65;51u"},
	}
	for _, c := range cases {
		var tr Tracker
		k := CharFromKey(c.name, c.unshifted, c.m&Shift != 0)
		if got := string(tr.Key(k, c.m, true, modes)); got != c.want {
			t.Errorf("%q (unshifted %q) mod %d: %q, want %q", c.name, c.unshifted, c.m, got, c.want)
		}
	}
	// With no flags, Shift+3 is text from the input method.
	var tr Tracker
	if got := tr.Key(CharFromKey('£', '3', true), Shift, true, Modes{}); got != nil {
		t.Errorf("Shift+3 with no flags: %q, want nothing", got)
	}
}

func TestCharFromKeyWithoutAnUnshiftedCharacterIsCharFromName(t *testing.T) {
	for name := rune(0x21); name < 0x7f; name++ {
		for _, shift := range []bool{false, true} {
			if got, want := CharFromKey(name, 0, shift), CharFromName(name, shift); got != want {
				t.Errorf("%q shift %v: %+v, want %+v", name, shift, got, want)
			}
		}
	}
}

func TestKeypadKeysHaveTheirOwnKittyCodes(t *testing.T) {
	cases := []struct {
		name string
		k    Key
		m    Mod
		f    KittyFlags
		want string
	}{
		{"KP 1 with no flags is text", KP1, 0, 0, ""},
		{"Alt+KP 1 with no flags", KP1, Alt, 0, "\x1b1"},
		{"KP End with no flags is End", KPEnd, 0, 0, "\x1b[F"},
		{"KP Enter with no flags is CR", KPEnter, 0, 0, "\r"},
		{"KP 1", KP1, 0, Disambiguate, "\x1b[57400u"},
		{"KP 1 with Num Lock", KP1, NumLock, Disambiguate, "\x1b[57400;129u"},
		{"KP End", KPEnd, 0, Disambiguate, "\x1b[57424u"},
		{"KP Enter", KPEnter, 0, Disambiguate, "\x1b[57414u"},
		{"KP plus", KPAdd, 0, Disambiguate, "\x1b[57413u"},
		{"KP 0 with its text", KP0, 0, ReportAllKeys | ReportText, "\x1b[57399;;48u"},
	}
	for _, c := range cases {
		if got := KittyNamed(c.k, c.m, Press, Modes{Kitty: c.f}); string(got) != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAKeypadDigitIsNotSentTwice(t *testing.T) {
	var tr Tracker
	modes := Modes{Kitty: Disambiguate}
	if got, want := string(tr.Named(KP1, 0, true, modes)), "\x1b[57400u"; got != want {
		t.Errorf("KP 1: %q, want %q", got, want)
	}
	if got := tr.Text("1", modes); got != nil {
		t.Errorf("the input method's 1 after KP 1: %q, want nothing", got)
	}
	tr.Named(KP1, 0, false, modes)
	// With no flags the digit is the input method's text.
	if got := tr.Named(KP1, 0, true, Modes{}); got != nil {
		t.Errorf("KP 1 with no flags: %q, want nothing", got)
	}
	if got := tr.Text("1", Modes{}); string(got) != "1" {
		t.Errorf("the input method's 1 with no flags: %q, want %q", got, "1")
	}
}
