package keys

import (
	"bytes"
	"testing"
)

func TestNamedKeysSendXtermSequences(t *testing.T) {
	cases := []struct {
		name  string
		k     Key
		m     Mod
		modes Modes
		want  string
	}{
		{"Enter", Enter, 0, Modes{}, "\r"},
		{"Alt+Enter", Enter, Alt, Modes{}, "\x1b\r"},
		{"Tab", Tab, 0, Modes{}, "\t"},
		{"Shift+Tab", Tab, Shift, Modes{}, "\x1b[Z"},
		{"Backspace", Backspace, 0, Modes{}, "\x7f"},
		{"Ctrl+Backspace", Backspace, Ctrl, Modes{}, "\x08"},
		{"Alt+Backspace", Backspace, Alt, Modes{}, "\x1b\x7f"},
		{"Escape", Escape, 0, Modes{}, "\x1b"},
		{"Ctrl+Space", Space, Ctrl, Modes{}, "\x00"},
		{"Alt+Space", Space, Alt, Modes{}, "\x1b "},
		{"Up", Up, 0, Modes{}, "\x1b[A"},
		{"Up in application mode", Up, 0, Modes{AppCursor: true}, "\x1bOA"},
		{"Ctrl+Left", Left, Ctrl, Modes{}, "\x1b[1;5D"},
		{"Ctrl+Left in application mode", Left, Ctrl, Modes{AppCursor: true}, "\x1b[1;5D"},
		{"Shift+Right", Right, Shift, Modes{}, "\x1b[1;2C"},
		{"Ctrl+Alt+Shift+Down", Down, Ctrl | Alt | Shift, Modes{}, "\x1b[1;8B"},
		{"Home", Home, 0, Modes{}, "\x1b[H"},
		{"End in application mode", End, 0, Modes{AppCursor: true}, "\x1bOF"},
		{"Insert", Insert, 0, Modes{}, "\x1b[2~"},
		{"Delete", Delete, 0, Modes{}, "\x1b[3~"},
		{"Shift+Delete", Delete, Shift, Modes{}, "\x1b[3;2~"},
		{"PageUp", PageUp, 0, Modes{}, "\x1b[5~"},
		{"Ctrl+PageDown", PageDown, Ctrl, Modes{}, "\x1b[6;5~"},
		{"F1", F1, 0, Modes{}, "\x1bOP"},
		{"F4", F4, 0, Modes{}, "\x1bOS"},
		{"Shift+F1", F1, Shift, Modes{}, "\x1b[1;2P"},
		{"F5", F5, 0, Modes{}, "\x1b[15~"},
		{"F10", F10, 0, Modes{}, "\x1b[21~"},
		{"F11", F11, 0, Modes{}, "\x1b[23~"},
		{"Ctrl+F12", F12, Ctrl, Modes{}, "\x1b[24;5~"},
	}
	for _, c := range cases {
		if got := Named(c.k, c.m, c.modes); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlainSpaceIsLeftToTheInputMethod(t *testing.T) {
	if got := Named(Space, 0, Modes{}); got != nil {
		t.Errorf("plain space sends %q, want nothing", got)
	}
}

func TestCharacterKeysWithCtrlOrAltSendControlCodes(t *testing.T) {
	cases := []struct {
		name string
		r    rune
		m    Mod
		want string
	}{
		{"Ctrl+a", 'a', Ctrl, "\x01"},
		{"Ctrl+z", 'z', Ctrl, "\x1a"},
		{"Ctrl+Shift+A", 'A', Ctrl | Shift, "\x01"},
		{"Ctrl+@", '@', Ctrl, "\x00"},
		{"Ctrl+[", '[', Ctrl, "\x1b"},
		{"Ctrl+\\", '\\', Ctrl, "\x1c"},
		{"Ctrl+]", ']', Ctrl, "\x1d"},
		{"Ctrl+^", '^', Ctrl, "\x1e"},
		{"Ctrl+_", '_', Ctrl, "\x1f"},
		{"Ctrl+?", '?', Ctrl, "\x7f"},
		{"Ctrl+2", '2', Ctrl, "\x00"},
		{"Ctrl+3", '3', Ctrl, "\x1b"},
		{"Ctrl+7", '7', Ctrl, "\x1f"},
		{"Ctrl+8", '8', Ctrl, "\x7f"},
		{"Alt+x", 'x', Alt, "\x1bx"},
		{"Alt+X", 'X', Alt | Shift, "\x1bX"},
		{"Alt+é", 'é', Alt, "\x1bé"},
		{"Ctrl+Alt+c", 'c', Ctrl | Alt, "\x1b\x03"},
	}
	for _, c := range cases {
		if got := Char(c.r, c.m); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCharactersWithNoControlCodeSendNothingWithCtrl(t *testing.T) {
	for _, r := range []rune{'1', '9', ',', '.', 'é'} {
		if got := Char(r, Ctrl); got != nil {
			t.Errorf("Ctrl+%c sends %q, want nothing", r, got)
		}
	}
}

func TestCharactersWithoutCtrlOrAltAreLeftToTheInputMethod(t *testing.T) {
	if got := Char('a', Shift); got != nil {
		t.Errorf("Shift+a sends %q, want nothing", got)
	}
}
