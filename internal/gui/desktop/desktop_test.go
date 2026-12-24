package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/gui/titlebar"
)

func TestTheDefaultsAreGNOMEs(t *testing.T) {
	s := Default()
	if len(s.Buttons.Left) != 0 || !slices.Equal(s.Buttons.Right, []titlebar.Button{titlebar.Close}) {
		t.Errorf("buttons %v", s.Buttons)
	}
	if !s.Blink.Blink || s.Blink.Cycle != 1200*time.Millisecond || s.Blink.Timeout != 10*time.Second {
		t.Errorf("blink %+v", s.Blink)
	}
}

func TestEachKeyTakesItsValue(t *testing.T) {
	s := Default()
	for _, c := range []struct {
		ns, key string
		v       any
	}{
		{"org.gnome.desktop.wm.preferences", "button-layout", "close:minimize"},
		{"org.gnome.desktop.interface", "cursor-blink", false},
		{"org.gnome.desktop.interface", "cursor-blink-time", int32(800)},
		{"org.gnome.desktop.interface", "cursor-blink-timeout", int32(3)},
	} {
		if !s.Set(c.ns, c.key, c.v) {
			t.Errorf("%s %s refused %v", c.ns, c.key, c.v)
		}
	}
	if s.Buttons.String() != "close:minimize" {
		t.Errorf("buttons %v", s.Buttons)
	}
	if s.Blink.Blink || s.Blink.Cycle != 800*time.Millisecond || s.Blink.Timeout != 3*time.Second {
		t.Errorf("blink %+v", s.Blink)
	}
	for _, k := range Keys {
		if !(&Settings{}).Set(k.Namespace, k.Name, map[string]any{
			"button-layout": "", "cursor-blink": true,
			"cursor-blink-time": int32(1), "cursor-blink-timeout": int32(1),
		}[k.Name]) {
			t.Errorf("Keys has %v, which Set does not take", k)
		}
	}
}

func TestAValueOfTheWrongTypeOrAnotherKeyChangesNothing(t *testing.T) {
	s := Default()
	for _, c := range []struct {
		ns, key string
		v       any
	}{
		{"org.gnome.desktop.wm.preferences", "button-layout", int32(1)},
		{"org.gnome.desktop.interface", "cursor-blink", "false"},
		{"org.gnome.desktop.interface", "cursor-blink-time", 1.5},
		{"org.gnome.desktop.interface", "cursor-blink-timeout", true},
		{"org.gnome.desktop.interface", "color-scheme", "prefer-dark"},
		{"org.gnome.desktop.wm.preferences", "cursor-blink", false},
	} {
		if s.Set(c.ns, c.key, c.v) {
			t.Errorf("%s %s took %#v", c.ns, c.key, c.v)
		}
	}
	if d := Default(); s.Buttons.String() != d.Buttons.String() || s.Blink != d.Blink {
		t.Errorf("settings changed to %+v", s)
	}
}

// Windows's caret settings become GNOME's: a cycle is two changes of the
// caret, and a timeout in milliseconds rounds up to whole seconds.
func TestWindowsCaretSettingsBecomeTheBlinkSettings(t *testing.T) {
	s := Default()
	for _, v := range FromWindows("530", 5000, true) {
		if !s.Set(v.Namespace, v.Name, v.V) {
			t.Errorf("Set refused %+v", v)
		}
	}
	if !s.Blink.Blink || s.Blink.Cycle != 1060*time.Millisecond || s.Blink.Timeout != 5*time.Second {
		t.Errorf("blink = %+v", s.Blink)
	}
	for _, v := range FromWindows("-1", 1500, true) {
		s.Set(v.Namespace, v.Name, v.V)
	}
	if s.Blink.Blink || s.Blink.Timeout != 2*time.Second {
		t.Errorf("blink after -1 = %+v", s.Blink)
	}
}

// Any program of the user can write the registry, so a value that does
// not parse, or is out of range, changes nothing.
func TestAWindowsBlinkRateThatDoesNotParseChangesNothing(t *testing.T) {
	for _, rate := range []string{"", "fast", "99999999999", "0", "-2"} {
		if got := FromWindows(rate, 0, false); len(got) != 0 {
			t.Errorf("FromWindows(%q) = %+v", rate, got)
		}
	}
}

func TestTheWindowsButtonsAreMinimiseMaximiseAndClose(t *testing.T) {
	s := Default()
	if !s.Set(ButtonsKey.Namespace, ButtonsKey.Name, WindowsButtons) {
		t.Fatal("Set refused the Windows buttons")
	}
	if got := s.Buttons.String(); got != WindowsButtons {
		t.Errorf("buttons = %q, want %q", got, WindowsButtons)
	}
}
