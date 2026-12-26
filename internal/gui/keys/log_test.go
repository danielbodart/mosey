package keys_test

import (
	"testing"

	"github.com/danielbodart/mosey/internal/gui/keys"
)

// While a surface has the focus, a key's line is its type only: no name,
// so no character of a password reaches the key log.
func TestTheKeyLogHasNoKeyNameWhileASurfaceHasTheFocus(t *testing.T) {
	for _, name := range []string{"S", "3", "é", "⏎", "Tab"} {
		got := keys.KeyLine(keys.Logged{Name: name, Named: name == "⏎" || name == "Tab", Modifiers: "Shift", State: "Press", Surface: true})
		if got != "key.Event" {
			t.Errorf("key %q with a surface in the focus: %q, not key.Event", name, got)
		}
	}
}

// While the terminal has the focus, a character key's name is hidden,
// and a named key's name stays.
func TestTheKeyLogHidesTheTerminalsCharacterKeys(t *testing.T) {
	for _, name := range []string{"S", "s", "3", "-", "é", "€"} {
		got := keys.KeyLine(keys.Logged{Name: name, Modifiers: "Ctrl", State: "Press"})
		if want := "key.Event {Name:[char] Modifiers:Ctrl State:Press}"; got != want {
			t.Errorf("character key %q: %q, not %q", name, got, want)
		}
	}
	for _, name := range []string{"⏎", "⎋", "←", "F1", "Ctrl"} {
		got := keys.KeyLine(keys.Logged{Name: name, Named: true, Modifiers: "", State: "Release"})
		if want := "key.Event {Name:" + name + " Modifiers: State:Release}"; got != want {
			t.Errorf("named key %q: %q, not %q", name, got, want)
		}
	}
}

// Text from the input method is never in the key log.
func TestTheKeyLogHasNoTypedText(t *testing.T) {
	if got := keys.TextLine(); got != "key.EditEvent" {
		t.Errorf("text line: %q", got)
	}
}
